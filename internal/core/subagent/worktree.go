// 子代理隔离用的 git worktree：在系统临时目录下以 detached HEAD 挂出一个
// 工作树，清理时反查主仓库并强制移除。
//
// hook（WorktreeCreate / WorktreeRemove）与 LSP 管理器释放由其它批次移植；
// 这里以可注入钩子表达，未接线时安全空转。
//
// 来源：core/subagent/worktree.ts
package subagent

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const worktreePrefix = "tnt-subagent-"

// DisposeLSPManagerHook 对应 core/lsp/manager 的 disposeLspManager。
var DisposeLSPManagerHook func(worktree string)

func runGit(args ...string) (string, error) {
	command := exec.Command("git", args...)
	output, err := command.Output()
	return string(output), err
}

func randomHex(n int) string {
	buffer := make([]byte, (n+1)/2)
	if _, err := rand.Read(buffer); err != nil {
		return "00000000"[:n]
	}
	return hex.EncodeToString(buffer)[:n]
}

// CreateSubagentWorktree 在当前工作区仓库上创建一个临时 worktree。
func CreateSubagentWorktree(ctx context.Context) (string, error) {
	root := util.WorkspaceRoot(ctx)
	if _, err := runGit("-C", root, "rev-parse", "--show-toplevel"); err != nil {
		return "", err
	}
	worktree := filepath.Join(
		os.TempDir(),
		fmt.Sprintf("%s%d-%s", worktreePrefix, os.Getpid(), randomHex(8)),
	)
	if _, err := runGit("-C", root, "worktree", "add", "--detach", worktree, "HEAD"); err != nil {
		return "", err
	}
	func() {
		defer func() { _ = recover() }()
		hooks.FireWorktreeCreate(ctx, filepath.Base(worktree))
	}()
	return worktree, nil
}

// CleanupSubagentWorktree 移除一个子代理 worktree。只处理自己命名前缀的目录；
// 失败时退回递归删除并 prune。
func CleanupSubagentWorktree(ctx context.Context, worktree string) {
	if !strings.HasPrefix(filepath.Base(worktree), worktreePrefix) {
		return
	}
	if DisposeLSPManagerHook != nil {
		func() {
			defer func() { _ = recover() }()
			DisposeLSPManagerHook(worktree)
		}()
	}
	output, err := runGit("-C", worktree, "rev-parse", "--path-format=absolute", "--git-common-dir")
	removed := false
	if err == nil {
		root := filepath.Dir(strings.TrimSpace(output))
		if _, removeErr := runGit("-C", root, "worktree", "remove", "--force", worktree); removeErr == nil {
			removed = true
		}
	}
	if !removed {
		_ = os.RemoveAll(worktree)
		_, _ = runGit("worktree", "prune")
	}
	func() {
		defer func() { _ = recover() }()
		hooks.FireWorktreeRemove(ctx, worktree)
	}()
}
