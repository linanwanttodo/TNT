// 会话写租约：跨进程的写者互斥，带 pid、过期时间与心跳续租。
// 租约是一个文件，持有者心跳刷新过期时间；崩溃持有者的租约过期后可以被接管。
//
// 来源：core/util/sessionLease.ts
package util

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"
)

// SessionLeaseInfo 是租约文件内容。
type SessionLeaseInfo struct {
	SessionID   string `json:"sessionId"`
	OwnerID     string `json:"ownerId"`
	PID         int    `json:"pid"`
	Surface     string `json:"surface,omitempty"`
	AcquiredAt  int64  `json:"acquiredAt"`
	HeartbeatAt int64  `json:"heartbeatAt"`
	ExpiresAt   int64  `json:"expiresAt"`
}

// LeaseAcquireResult 是获取租约的结果：OK 为 true 时 Lease 有效，否则 HeldBy 是占用者。
type LeaseAcquireResult struct {
	OK     bool
	Lease  *SessionLeaseInfo
	HeldBy *SessionLeaseInfo
}

// SessionLeaseTTLMs 是租约默认过期时长。
const SessionLeaseTTLMs int64 = 30_000

// SessionLeaseHeartbeatMs 是默认心跳间隔。
const SessionLeaseHeartbeatMs int64 = 10_000

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// AssertValidSessionID 拒绝空、非法字符或含 ".." 的会话 ID（避免逃出租约目录）。
func AssertValidSessionID(sessionID string) error {
	if !sessionIDPattern.MatchString(sessionID) || strings.Contains(sessionID, "..") {
		return fmt.Errorf("Invalid session id: %s", sessionID)
	}
	return nil
}

// SessionLeaseOptions 是租约仓库配置；零值使用默认值。
type SessionLeaseOptions struct {
	TTLMs int64
	Now   func() int64
}

// SessionLeaseStore 管理某个目录下的会话租约文件。
type SessionLeaseStore struct {
	dir   string
	ttlMs int64
	now   func() int64
}

// NewSessionLeaseStore 创建租约仓库。
func NewSessionLeaseStore(dir string, opts *SessionLeaseOptions) *SessionLeaseStore {
	store := &SessionLeaseStore{
		dir:   dir,
		ttlMs: SessionLeaseTTLMs,
		now:   func() int64 { return time.Now().UnixMilli() },
	}
	if opts != nil {
		if opts.TTLMs > 0 {
			store.ttlMs = opts.TTLMs
		}
		if opts.Now != nil {
			store.now = opts.Now
		}
	}
	return store
}

func (s *SessionLeaseStore) leasePath(sessionID string) (string, error) {
	if err := AssertValidSessionID(sessionID); err != nil {
		return "", err
	}
	return filepath.Join(s.dir, sessionID+".json"), nil
}

// parseLeaseJSON 校验必需字段后再解析租约。
func parseLeaseJSON(data []byte) (*SessionLeaseInfo, bool) {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return nil, false
	}
	if _, ok := raw["ownerId"].(string); !ok {
		return nil, false
	}
	if _, ok := raw["expiresAt"].(float64); !ok {
		return nil, false
	}
	var lease SessionLeaseInfo
	if err := json.Unmarshal(data, &lease); err != nil {
		return nil, false
	}
	return &lease, true
}

func (s *SessionLeaseStore) read(sessionID string) *SessionLeaseInfo {
	target, err := s.leasePath(sessionID)
	if err != nil {
		return nil
	}
	data, err := os.ReadFile(target)
	if err != nil {
		return nil
	}
	lease, ok := parseLeaseJSON(data)
	if !ok {
		return nil
	}
	return lease
}

// isProcessAlive 用 signal 0 探测进程是否存活；Windows 不支持 signal 0，保守视为存活。
func isProcessAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	err = proc.Signal(syscall.Signal(0))
	if err == nil {
		return true
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return errors.Is(err, syscall.EPERM)
}

func (s *SessionLeaseStore) isLive(lease SessionLeaseInfo) bool {
	if lease.ExpiresAt <= s.now() {
		return false
	}
	return isProcessAlive(lease.PID)
}

// ForeignHolder 返回当前存活的他人持有者；没有或属于自己时返回 nil。
func (s *SessionLeaseStore) ForeignHolder(sessionID, ownerID string) (*SessionLeaseInfo, error) {
	if _, err := s.leasePath(sessionID); err != nil {
		return nil, err
	}
	lease := s.read(sessionID)
	if lease == nil || lease.OwnerID == ownerID || !s.isLive(*lease) {
		return nil, nil
	}
	return lease, nil
}

// Acquire 尝试获取会话租约。
func (s *SessionLeaseStore) Acquire(sessionID, ownerID, surface string) (LeaseAcquireResult, error) {
	lockPath, err := s.leasePath(sessionID)
	if err != nil {
		return LeaseAcquireResult{}, err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return LeaseAcquireResult{}, err
	}
	return WithFileMutexSync(lockPath+".mutex", func() (LeaseAcquireResult, error) {
		return s.acquireLocked(sessionID, ownerID, surface)
	}, &FileMutexOptions{TimeoutMs: 5_000, StaleMs: 10_000})
}

func (s *SessionLeaseStore) acquireLocked(sessionID, ownerID, surface string) (LeaseAcquireResult, error) {
	target, err := s.leasePath(sessionID)
	if err != nil {
		return LeaseAcquireResult{}, err
	}
	for attempt := 0; attempt < 5; attempt++ {
		existing := s.read(sessionID)
		if existing != nil && s.isLive(*existing) {
			if existing.OwnerID != ownerID {
				return LeaseAcquireResult{OK: false, HeldBy: existing}, nil
			}
			// 已经是自己的租约：原地刷新。
			refreshed, refreshErr := s.refreshLocked(sessionID, ownerID, surface)
			if refreshErr != nil {
				return LeaseAcquireResult{}, refreshErr
			}
			if refreshed != nil {
				return LeaseAcquireResult{OK: true, Lease: refreshed}, nil
			}
			continue
		}
		// 过期或损坏的残留：先原子移开再确认。若期间有人刚发布存活租约，必须挂回去。
		moved := s.parkLeaseFile(target, ownerID)
		if moved.state == parkedRetry {
			continue
		}
		if moved.state == parkedLiveForeign {
			return LeaseAcquireResult{OK: false, HeldBy: moved.lease}, nil
		}
		now := s.now()
		lease := SessionLeaseInfo{
			SessionID:   sessionID,
			OwnerID:     ownerID,
			PID:         os.Getpid(),
			Surface:     surface,
			AcquiredAt:  now,
			HeartbeatAt: now,
			ExpiresAt:   now + s.ttlMs,
		}
		data, marshalErr := json.Marshal(lease)
		if marshalErr != nil {
			return LeaseAcquireResult{}, marshalErr
		}
		// 用 link 发布：文件以完整内容原子出现，且只有一个竞争者能创建成功。
		tmp := fmt.Sprintf("%s.tmp-%s", target, uuid.NewString())
		writeErr := os.WriteFile(tmp, data, 0o644)
		if writeErr != nil {
			_ = os.Remove(tmp)
			return LeaseAcquireResult{}, writeErr
		}
		linkErr := os.Link(tmp, target)
		_ = os.Remove(tmp)
		if linkErr != nil {
			if os.IsExist(linkErr) {
				continue
			}
			return LeaseAcquireResult{}, linkErr
		}
		return LeaseAcquireResult{OK: true, Lease: &lease}, nil
	}
	holder := s.read(sessionID)
	if holder != nil && holder.OwnerID != ownerID {
		return LeaseAcquireResult{OK: false, HeldBy: holder}, nil
	}
	return LeaseAcquireResult{}, fmt.Errorf("Could not acquire the lease for session %s", sessionID)
}

type parkedLeaseState int

const (
	parkedCleared parkedLeaseState = iota
	parkedRetry
	parkedLiveForeign
)

type parkedLeaseResult struct {
	state parkedLeaseState
	lease *SessionLeaseInfo
}

// parkLeaseFile 把租约文件移开并检查：他人存活的租约会被链回原处后再删除暂存副本。
func (s *SessionLeaseStore) parkLeaseFile(target, ownerID string) parkedLeaseResult {
	trash := fmt.Sprintf("%s.expired-%s", target, uuid.NewString())
	if err := os.Rename(target, trash); err != nil {
		if os.IsNotExist(err) {
			return parkedLeaseResult{state: parkedCleared}
		}
		return parkedLeaseResult{state: parkedRetry}
	}
	var moved *SessionLeaseInfo
	if data, err := os.ReadFile(trash); err == nil {
		if parsed, ok := parseLeaseJSON(data); ok {
			moved = parsed
		}
	}
	if moved != nil && moved.OwnerID != ownerID && s.isLive(*moved) {
		restored := false
		if err := os.Link(trash, target); err == nil {
			restored = true
		}
		if restored {
			_ = os.Remove(trash)
		}
		return parkedLeaseResult{state: parkedLiveForeign, lease: moved}
	}
	_ = os.Remove(trash)
	return parkedLeaseResult{state: parkedCleared}
}

// Refresh 续租；租约已不属于 owner 时返回 nil。
func (s *SessionLeaseStore) Refresh(sessionID, ownerID, surface string) (*SessionLeaseInfo, error) {
	lockPath, err := s.leasePath(sessionID)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return nil, err
	}
	return WithFileMutexSync(lockPath+".mutex", func() (*SessionLeaseInfo, error) {
		return s.refreshLocked(sessionID, ownerID, surface)
	}, &FileMutexOptions{TimeoutMs: 5_000, StaleMs: 10_000})
}

func (s *SessionLeaseStore) refreshLocked(sessionID, ownerID, surface string) (*SessionLeaseInfo, error) {
	existing := s.read(sessionID)
	if existing == nil || existing.OwnerID != ownerID {
		return nil, nil
	}
	now := s.now()
	updated := *existing
	if surface != "" {
		updated.Surface = surface
	}
	updated.HeartbeatAt = now
	updated.ExpiresAt = now + s.ttlMs
	target, err := s.leasePath(sessionID)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(updated)
	if err != nil {
		return nil, err
	}
	tmp := fmt.Sprintf("%s.tmp-%s", target, uuid.NewString())
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		_ = os.Remove(tmp)
		return nil, err
	}
	renameErr := os.Rename(tmp, target)
	_ = os.Remove(tmp)
	if renameErr != nil {
		return nil, renameErr
	}
	after := s.read(sessionID)
	if after != nil && after.OwnerID == ownerID {
		return &updated, nil
	}
	return nil, nil
}

// Release 仅删除属于 owner 的租约。
func (s *SessionLeaseStore) Release(sessionID, ownerID string) error {
	lockPath, err := s.leasePath(sessionID)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.dir, 0o755); err != nil {
		return err
	}
	_, err = WithFileMutexSync(lockPath+".mutex", func() (struct{}, error) {
		existing := s.read(sessionID)
		if existing == nil || existing.OwnerID != ownerID {
			return struct{}{}, nil
		}
		target, pathErr := s.leasePath(sessionID)
		if pathErr != nil {
			return struct{}{}, pathErr
		}
		// 先移开再核对，避免删除过期后被别人接管的租约。
		trash := fmt.Sprintf("%s.released-%s", target, uuid.NewString())
		if renameErr := os.Rename(target, trash); renameErr != nil {
			return struct{}{}, nil
		}
		if data, readErr := os.ReadFile(trash); readErr == nil {
			if moved, ok := parseLeaseJSON(data); ok && moved.OwnerID != ownerID {
				_ = os.Link(trash, target)
			}
		}
		_ = os.Remove(trash)
		return struct{}{}, nil
	}, &FileMutexOptions{TimeoutMs: 5_000, StaleMs: 10_000})
	return err
}

// ListLive 返回所有存活租约，可排除指定 owner。
func (s *SessionLeaseStore) ListLive(excludeOwnerID string) []SessionLeaseInfo {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return []SessionLeaseInfo{}
	}
	live := make([]SessionLeaseInfo, 0)
	for _, entry := range entries {
		name := entry.Name()
		if !strings.HasSuffix(name, ".json") {
			continue
		}
		sessionID := strings.TrimSuffix(name, ".json")
		lease := s.read(sessionID)
		if lease == nil || !s.isLive(*lease) {
			continue
		}
		if excludeOwnerID != "" && lease.OwnerID == excludeOwnerID {
			continue
		}
		live = append(live, *lease)
	}
	return live
}

func sessionsFolderPath() string {
	dir := filepath.Join(Env.ContinueHome(), "sessions")
	_ = os.MkdirAll(dir, 0o755)
	return dir
}

var (
	defaultLeaseStoreMu sync.Mutex
	defaultLeaseStore   *SessionLeaseStore
)

// DefaultSessionLeaseStore 返回会话文件旁的租约仓库（sessions/.leases/）。
func DefaultSessionLeaseStore() *SessionLeaseStore {
	defaultLeaseStoreMu.Lock()
	defer defaultLeaseStoreMu.Unlock()
	if defaultLeaseStore == nil {
		defaultLeaseStore = NewSessionLeaseStore(filepath.Join(sessionsFolderPath(), ".leases"), nil)
	}
	return defaultLeaseStore
}
