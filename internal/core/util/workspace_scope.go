// 工作区作用域：按 context 传递当前工作区根目录，缺省回退到进程 cwd。
//
// 来源：core/util/workspaceScope.ts
package util

import (
	"context"
	"os"
)

type workspaceScopeKey struct{}

// WorkspaceRoot 返回 ctx 中记录的工作区根目录；没有时回退到 os.Getwd。
func WorkspaceRoot(ctx context.Context) string {
	if ctx != nil {
		if root, ok := ctx.Value(workspaceScopeKey{}).(string); ok && root != "" {
			return root
		}
	}
	if cwd, err := os.Getwd(); err == nil {
		return cwd
	}
	return "."
}

// RunInWorkspaceScope 在 ctx 中带上 root 执行 task，并在 task 结束时恢复。
func RunInWorkspaceScope[T any](ctx context.Context, root string, task func(context.Context) T) T {
	if ctx == nil {
		ctx = context.Background()
	}
	return task(context.WithValue(ctx, workspaceScopeKey{}, root))
}
