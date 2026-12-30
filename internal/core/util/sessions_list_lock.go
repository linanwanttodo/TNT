// sessions.json 读改写的跨进程锁：O_EXCL 锁文件 + 过期/持有进程存活检查。
//
// 来源：core/util/sessionsListLock.ts
package util

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

const (
	sessionsLockTimeoutMs = 5_000
	sessionsLockStaleMs   = 30_000
)

var errLockRetry = errors.New("lock vanished while checking")

// lockIsStale 判断现有锁是否可被打破；锁在检查期间消失时返回 errLockRetry。
func lockIsStale(lockPath string) (bool, error) {
	info, err := os.Stat(lockPath)
	if err != nil {
		return false, errLockRetry
	}
	if time.Since(info.ModTime()).Milliseconds() <= sessionsLockStaleMs {
		return false, nil
	}
	data, err := os.ReadFile(lockPath)
	if err != nil {
		return false, errLockRetry
	}
	pidPart := strings.SplitN(string(data), ":", 2)[0]
	holderPID, err := strconv.Atoi(strings.TrimSpace(pidPart))
	if err != nil || holderPID <= 0 || holderPID == os.Getpid() {
		return true, nil
	}
	// 仅进程确实不存在（ESRCH）才视为过期；活着的慢持有者不能删它的锁。
	return !isProcessAlive(holderPID), nil
}

// WithSessionsListLock 在锁内执行 sessions.json 的同步读改写。
func WithSessionsListLock[T any](listPath string, fn func() (T, error)) (T, error) {
	var zero T
	lockPath := listPath + ".lock"
	if err := os.MkdirAll(filepath.Dir(lockPath), 0o755); err != nil {
		return zero, err
	}
	token := strconv.Itoa(os.Getpid()) + ":" + uuid.NewString()
	deadline := time.Now().Add(sessionsLockTimeoutMs * time.Millisecond)
	for {
		file, err := os.OpenFile(lockPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err == nil {
			_, writeErr := file.WriteString(token)
			closeErr := file.Close()
			if writeErr != nil {
				_ = os.Remove(lockPath)
				return zero, writeErr
			}
			if closeErr != nil {
				_ = os.Remove(lockPath)
				return zero, closeErr
			}
			break
		}
		if !os.IsExist(err) {
			return zero, err
		}
		stale, checkErr := lockIsStale(lockPath)
		if errors.Is(checkErr, errLockRetry) {
			continue
		}
		if checkErr != nil {
			return zero, checkErr
		}
		if stale {
			_ = os.Remove(lockPath)
			continue
		}
		if !time.Now().Before(deadline) {
			return zero, errors.New("Timed out waiting for the sessions.json lock (" + lockPath + ")")
		}
		time.Sleep(10 * time.Millisecond)
	}

	defer func() {
		if data, err := os.ReadFile(lockPath); err == nil && string(data) == token {
			_ = os.Remove(lockPath)
		}
	}()
	return fn()
}
