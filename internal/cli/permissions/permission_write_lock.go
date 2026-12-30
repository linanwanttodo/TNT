// CLI 权限包的再导出：permissions 写入锁，实现在 internal/core/permissions。
// 来源：extensions/cli/src/permissions/permissionWriteLock.ts
package permissions

import coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"

// PermissionWriteLockOptions 是写入锁参数；零值使用 core 的默认等待与过期时间。
type PermissionWriteLockOptions = coreperm.PermissionWriteLockOptions

// WithPermissionWriteLock 持锁执行 fn，避免并发写者互相覆盖读-改-写。
func WithPermissionWriteLock[T any](lockPath string, fn func() (T, error), options *PermissionWriteLockOptions) (T, error) {
	return coreperm.WithPermissionWriteLock(lockPath, fn, options)
}
