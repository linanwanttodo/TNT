// 权限写入锁：跨进程独占锁文件，让并发写者排队追加规则而不是互相覆盖。
//
// 来源：core/permissions/permissionWriteLock.ts
package permissions

import (
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	permissionLockWaitMs  = 2000
	permissionLockPollMs  = 25
	permissionLockStaleMs = 10_000
)

// PermissionWriteLockOptions 是权限写入锁选项。
type PermissionWriteLockOptions struct {
	// WaitMs 是锁被占用时最多等待多久，超过后仍然继续写。
	WaitMs int
	// PollMs 是重试间隔。
	PollMs int
	// StaleMs 是锁被视为无主、可打破的年龄。
	StaleMs int
}

// WithPermissionWriteLock 在持有独占锁文件期间执行 fn。
func WithPermissionWriteLock[T any](lockPath string, fn func() (T, error), options *PermissionWriteLockOptions) (T, error) {
	opts := &util.FileMutexOptions{
		TimeoutMs:    permissionLockWaitMs,
		PollMs:       permissionLockPollMs,
		StaleMs:      permissionLockStaleMs,
		RunOnTimeout: true,
	}
	if options != nil {
		if options.WaitMs > 0 {
			opts.TimeoutMs = options.WaitMs
		}
		if options.PollMs > 0 {
			opts.PollMs = options.PollMs
		}
		if options.StaleMs > 0 {
			opts.StaleMs = options.StaleMs
		}
	}
	return util.WithFileMutexSync(lockPath, fn, opts)
}
