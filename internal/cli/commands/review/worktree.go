// 评审用的 git 工作树：建一棵镜像当前工作区（已提交 + 暂存 + 未暂存 + 未跟踪）
// 的工作树，或在 pin 到某提交时不带工作区；并负责采集评审代理在其中的改动与清理。
//
// 来源：extensions/cli/src/commands/review/worktree.ts
package review

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/hooks"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

const initialWorktreeStateMessage = "tnt-review: user working tree state (staged + unstaged + untracked)"

// WorktreeOptions 是创建评审工作树的选项。
type WorktreeOptions struct {
	// Ref 为空时取 HEAD。
	Ref string
	// IncludeWorkingTree 为 nil 时默认为 true。
	IncludeWorkingTree *bool
}

// copyUntrackedFiles 把未提交的新文件手工搬进工作树，它们也是评审对象。
func copyUntrackedFiles(worktreePath string) error {
	stdout, _, err := execFileSync("git", []string{
		"-c", "core.quotepath=off",
		"ls-files", "--others", "--exclude-standard",
	}, execOptions{})
	if err != nil {
		return err
	}
	listed := strings.TrimSpace(stdout)
	if listed == "" {
		return nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	for _, file := range strings.Split(listed, "\n") {
		srcPath := filepath.Join(cwd, file)
		destPath := filepath.Join(worktreePath, file)
		if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
			continue
		}
		if err := copyFile(srcPath, destPath); err != nil {
			// 复制不了的文件跳过。
			continue
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// CreateWorktree 创建镜像当前工作区状态的工作树；ref 可把它钉在某提交上。
func CreateWorktree(ctx context.Context, index int, options WorktreeOptions) (string, error) {
	// ref 可能来自外部（评审请求）：以 "-" 开头会被 git 当作选项（argv 注入）。
	if strings.HasPrefix(options.Ref, "-") {
		return "", fmt.Errorf(`invalid worktree ref "%s": a ref must not start with '-'`, options.Ref)
	}
	if ctx == nil {
		ctx = context.Background()
	}
	includeWorkingTree := options.IncludeWorkingTree == nil || *options.IncludeWorkingTree
	worktreePath := filepath.Join(os.TempDir(), fmt.Sprintf("tnt-review-%d-%d", time.Now().UnixMilli(), index))

	ref := options.Ref
	if ref == "" {
		ref = "HEAD"
	}
	if _, stderr, err := execFileSync("git", []string{"worktree", "add", worktreePath, ref, "--detach"}, execOptions{}); err != nil {
		return "", fmt.Errorf("%s", commandError(err, stderr))
	}

	// hook 失败绝不能终止评审：工作树已经建好，事件只是观察不是闸门。
	hooks.FireWorktreeCreate(ctx, filepath.Base(worktreePath))

	if includeWorkingTree {
		// 把未提交改动（staged + unstaged）应用到工作树。
		if diff, _, err := execFileSync("git", []string{"diff", "HEAD"}, execOptions{MaxBuffer: 10 * 1024 * 1024}); err == nil {
			if strings.TrimSpace(diff) != "" {
				if _, _, applyErr := execFileSync("git", []string{"-C", worktreePath, "apply", "--allow-empty", "-"}, execOptions{Input: &diff}); applyErr != nil {
					coreutil.SessionLog.Debug("Could not apply uncommitted changes to worktree", map[string]any{"error": applyErr.Error()})
				}
			}
		} else {
			coreutil.SessionLog.Debug("Could not apply uncommitted changes to worktree", map[string]any{"error": err.Error()})
		}

		if err := copyUntrackedFiles(worktreePath); err != nil {
			coreutil.SessionLog.Debug("Could not copy untracked files to worktree", map[string]any{"error": err.Error()})
		}
	}

	// 先把初始状态提交，captureWorktreeDiff 才能只捕获代理的改动。
	if _, stderr, err := execFileSync("git", []string{"-C", worktreePath, "add", "-A"}, execOptions{}); err != nil {
		return "", fmt.Errorf("%s", commandError(err, stderr))
	}
	if _, stderr, err := execFileSync("git", []string{
		"-C", worktreePath,
		"commit", "-m", initialWorktreeStateMessage,
		"--allow-empty", "--no-verify",
	}, execOptions{}); err != nil {
		return "", fmt.Errorf("%s", commandError(err, stderr))
	}
	return worktreePath, nil
}

// CaptureWorktreeDiff 采集评审代理在工作树里做出的改动（unified diff）。
func CaptureWorktreeDiff(worktreePath string) string {
	if _, _, err := execFileSync("git", []string{"-C", worktreePath, "add", "-A"}, execOptions{}); err != nil {
		return ""
	}
	stdout, _, err := execFileSync("git", []string{"-C", worktreePath, "diff", "--cached"}, execOptions{MaxBuffer: 10 * 1024 * 1024})
	if err != nil {
		return ""
	}
	return stdout
}

// CleanupWorktree 删除工作树；git 删除失败时退回手工删除并 prune。
func CleanupWorktree(ctx context.Context, worktreePath string) {
	if ctx == nil {
		ctx = context.Background()
	}
	if _, _, err := execFileSync("git", []string{"worktree", "remove", worktreePath, "--force"}, execOptions{}); err == nil {
		hooks.FireWorktreeRemove(ctx, worktreePath)
		return
	}
	coreutil.SessionLog.Debug("Could not remove worktree, attempting manual cleanup", map[string]any{"worktreePath": worktreePath})
	if err := os.RemoveAll(worktreePath); err != nil {
		return
	}
	_, _, _ = execFileSync("git", []string{"worktree", "prune"}, execOptions{})
	hooks.FireWorktreeRemove(ctx, worktreePath)
}
