// 后台压缩准备：用量达到压缩触发点的一定比例后，后台为快照生成摘要，
// 触发时直接把准备好的摘要接上快照之后新增的历史。
//
// 安全规则：
//   - 准备期间绝不改动前台请求（不改历史、不裁剪工具结果），缓存前缀保持字节稳定；
//   - 只有当前历史仍以快照原样开头时才应用；
//   - 失败、超时、钩子拒绝或摘要被放弃都丢弃准备，由同步路径兜底。
//
// 来源：core/compaction/asyncCompaction.ts
package compaction

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// AsyncCompactionStatus 是后台准备状态。
type AsyncCompactionStatus string

const (
	AsyncCompactionIdle      AsyncCompactionStatus = "idle"
	AsyncCompactionPreparing AsyncCompactionStatus = "preparing"
	AsyncCompactionReady     AsyncCompactionStatus = "ready"
	AsyncCompactionFailed    AsyncCompactionStatus = "failed"
	AsyncCompactionBlocked   AsyncCompactionStatus = "blocked"
)

// PreparedCompaction 是一次后台准备的状态与结果。
type PreparedCompaction struct {
	Status    AsyncCompactionStatus
	Snapshot  []core.ChatHistoryItem
	StartedAt int64
	// Done 在准备结束时关闭，等待方读取 Result/Error。
	Done   chan struct{}
	Result *CompactionResult
	Error  error

	mu     sync.Mutex
	cancel context.CancelFunc
}

// Cancel 取消仍在运行的准备。
func (p *PreparedCompaction) Cancel() {
	p.mu.Lock()
	cancel := p.cancel
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Wait 阻塞直到准备结束并返回结果（失败或被拒绝时为 nil）。
func (p *PreparedCompaction) Wait() *CompactionResult {
	<-p.Done
	return p.Result
}

// AsyncCompactionInfo 是状态查询结果。
type AsyncCompactionInfo struct {
	Status         AsyncCompactionStatus `json:"status"`
	SnapshotLength *int                  `json:"snapshotLength,omitempty"`
	StartedAt      *int64                `json:"startedAt,omitempty"`
}

// HistoryExtendsSnapshot 判断 current 是否仍按顺序以快照的每个条目开头。
func HistoryExtendsSnapshot(snapshot, current []core.ChatHistoryItem) bool {
	if len(current) < len(snapshot) {
		return false
	}
	for i := range snapshot {
		if !historyItemEqual(snapshot[i], current[i]) {
			return false
		}
	}
	return true
}

// MergePreparedCompaction 返回切换点应安装的历史：准备好的压缩结果 + 快照之后原样到达的条目。
// 准备不可用（摘要被放弃或历史不再延伸自快照）时返回 nil。
func MergePreparedCompaction(prepared *PreparedCompaction, current []core.ChatHistoryItem) []core.ChatHistoryItem {
	if prepared == nil || prepared.Result == nil || prepared.Result.Abandoned {
		return nil
	}
	if !HistoryExtendsSnapshot(prepared.Snapshot, current) {
		return nil
	}
	merged := make([]core.ChatHistoryItem, 0, len(prepared.Result.CompactedHistory)+len(current)-len(prepared.Snapshot))
	merged = append(merged, prepared.Result.CompactedHistory...)
	merged = append(merged, current[len(prepared.Snapshot):]...)
	return merged
}

// AsyncCompactionPrepareOptions 是后台准备的选项。
type AsyncCompactionPrepareOptions struct {
	TimeoutMs *int
}

// AsyncCompactionManager 按会话保存后台准备。
type AsyncCompactionManager struct {
	mu        sync.Mutex
	bySession map[any]*PreparedCompaction
}

// NewAsyncCompactionManager 创建管理器。
func NewAsyncCompactionManager() *AsyncCompactionManager {
	return &AsyncCompactionManager{bySession: map[any]*PreparedCompaction{}}
}

// Status 返回某会话的准备状态。
func (m *AsyncCompactionManager) Status(session any) AsyncCompactionInfo {
	prepared := m.Get(session)
	if prepared == nil {
		return AsyncCompactionInfo{Status: AsyncCompactionIdle}
	}
	prepared.mu.Lock()
	status := prepared.Status
	prepared.mu.Unlock()
	length := len(prepared.Snapshot)
	startedAt := prepared.StartedAt
	return AsyncCompactionInfo{Status: status, SnapshotLength: &length, StartedAt: &startedAt}
}

// Get 返回某会话当前的准备（若有）。
func (m *AsyncCompactionManager) Get(session any) *PreparedCompaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bySession[session]
}

// MaybePrepare 为快照启动后台摘要，除非已有在途/已就绪的准备，
// 或失败/被拒绝的准备的快照与当前一样长（历史尚未前进时不重试）。
func (m *AsyncCompactionManager) MaybePrepare(
	session any,
	snapshot []core.ChatHistoryItem,
	run func(ctx context.Context) (*CompactionResult, error),
	options *AsyncCompactionPrepareOptions,
) *PreparedCompaction {
	m.mu.Lock()
	existing := m.bySession[session]
	if existing != nil {
		existing.mu.Lock()
		status := existing.Status
		existing.mu.Unlock()
		if status == AsyncCompactionPreparing || status == AsyncCompactionReady {
			m.mu.Unlock()
			return existing
		}
		// failed | blocked：只有对话前进过才重试。
		if len(snapshot) <= len(existing.Snapshot) {
			m.mu.Unlock()
			return existing
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	prepared := &PreparedCompaction{
		Status:    AsyncCompactionPreparing,
		Snapshot:  append([]core.ChatHistoryItem{}, snapshot...),
		StartedAt: time.Now().UnixMilli(),
		Done:      make(chan struct{}),
		cancel:    cancel,
	}
	m.bySession[session] = prepared
	m.mu.Unlock()

	var timer *time.Timer
	if options != nil && options.TimeoutMs != nil && *options.TimeoutMs > 0 {
		timer = time.AfterFunc(time.Duration(*options.TimeoutMs)*time.Millisecond, cancel)
	}

	go func() {
		defer close(prepared.Done)
		if timer != nil {
			defer timer.Stop()
		}
		result, err := run(ctx)
		prepared.mu.Lock()
		defer prepared.mu.Unlock()
		if ctx.Err() != nil {
			prepared.Status = AsyncCompactionFailed
			prepared.Error = errors.New("Background compaction cancelled")
			return
		}
		if err != nil {
			prepared.Status = AsyncCompactionFailed
			prepared.Error = err
			return
		}
		if result == nil {
			// 运行方拒绝（例如钩子拒绝）：不算失败，本快照不重试。
			prepared.Status = AsyncCompactionBlocked
			return
		}
		prepared.Result = result
		prepared.Status = AsyncCompactionReady
	}()

	return prepared
}

// Cancel 丢弃某会话的准备；仍在运行则同时取消。
func (m *AsyncCompactionManager) Cancel(session any) bool {
	m.mu.Lock()
	prepared, ok := m.bySession[session]
	if ok {
		delete(m.bySession, session)
	}
	m.mu.Unlock()
	if !ok {
		return false
	}
	prepared.mu.Lock()
	status := prepared.Status
	prepared.mu.Unlock()
	if status == AsyncCompactionPreparing {
		prepared.Cancel()
	}
	return true
}

// Take 取出并清除某会话的准备，不论其状态。
func (m *AsyncCompactionManager) Take(session any) *PreparedCompaction {
	m.mu.Lock()
	defer m.mu.Unlock()
	prepared := m.bySession[session]
	if prepared != nil {
		delete(m.bySession, session)
	}
	return prepared
}
