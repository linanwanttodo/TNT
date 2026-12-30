// /worktree 处理器：从 CLI 列出、创建与移除 TNT 管理（~/.tnt/worktrees/ 下）的
// worktree；创建自分支/tag/HEAD，其目录即会话 cwd。
//
// 来源：extensions/cli/src/ui/commands/handlers/worktree.ts
package handlers

import (
	"fmt"
	"os"
	"strings"

	cliplugins "github.com/linanwanttodo/TNT/internal/cli/plugins"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// HandleWorktree 处理 /worktree [create [ref]|remove <path> [--force]]。
func HandleWorktree(args []string) SlashCommandResult {
	workspacePath, _ := os.Getwd()

	if !cliplugins.ManagedWorktreeAvailable(workspacePath) {
		return SlashCommandResult{Output: cmdDim(i18n.T("worktree.notGitRepository", nil))}
	}

	action := ""
	if len(args) > 0 {
		action = args[0]
	}

	if action == "create" || action == "add" {
		ref := ""
		if len(args) > 1 {
			ref = args[1]
		}
		created, err := cliplugins.CreateManagedWorktree(cliplugins.CreateManagedWorktreeOptions{
			WorkspacePath: workspacePath,
			Ref:           ref,
		})
		if err != nil {
			return SlashCommandResult{Output: i18n.T("worktree.createFailed", map[string]any{"message": err.Error()})}
		}
		refNote := " (from HEAD)"
		if ref != "" {
			refNote = fmt.Sprintf(" (from %s)", ref)
		}
		return SlashCommandResult{Output: strings.Join([]string{
			cmdGreen(i18n.T("worktree.created", map[string]any{"path": created.WorktreePath})),
			cmdDim(created.Label + refNote),
			cmdDim(i18n.T("worktree.startHint", map[string]any{"path": created.WorktreePath})),
		}, "\n")}
	}

	if action == "remove" || action == "rm" {
		target := ""
		if len(args) > 1 {
			target = args[1]
		}
		if target == "" {
			return SlashCommandResult{Output: i18n.T("worktree.removeUsage", nil)}
		}
		force := containsArg(args, "--force")
		if err := cliplugins.RemoveManagedWorktree(cliplugins.RemoveManagedWorktreeOptions{
			WorkspacePath: workspacePath,
			WorktreePath:  target,
			Force:         force,
		}); err != nil {
			return SlashCommandResult{Output: i18n.T("worktree.removeFailed", map[string]any{"message": err.Error()})}
		}
		return SlashCommandResult{Output: i18n.T("worktree.removed", map[string]any{"path": target})}
	}

	// 没有可识别的动作 → 列出受管 worktree。
	worktrees, err := cliplugins.ListManagedWorktrees(cliplugins.ListManagedWorktreesOptions{WorkspacePath: workspacePath})
	if err != nil {
		// TS 里 listManagedWorktrees 抛错会冒泡；Go 用同样的错误文本回显，不新增 i18n key。
		return SlashCommandResult{Output: err.Error()}
	}
	lines := make([]string, 0)
	if len(worktrees) == 0 {
		lines = append(lines, cmdDim(i18n.T("worktree.empty", nil)))
		lines = append(lines, cmdDim(i18n.T("worktree.createHint", nil)))
	} else {
		lines = append(lines, cmdBold(i18n.T("worktree.listHeader", map[string]any{"count": len(worktrees)})))
		lines = append(lines, "")
		for _, entry := range worktrees {
			branch := ""
			if entry.Branch != "" {
				branch = " [" + entry.Branch + "]"
			}
			dirty := ""
			if entry.Dirty {
				dirty = cmdYellow(" " + i18n.T("worktree.dirty", nil))
			}
			sessions := ""
			if entry.UsedBySessions > 0 {
				sessions = cmdDim(" " + i18n.T("worktree.sessions", map[string]any{"count": entry.UsedBySessions}))
			}
			lines = append(lines, "  "+cmdCyan(entry.WorktreePath)+branch+dirty+sessions)
		}
		lines = append(lines, "")
		lines = append(lines, cmdDim(i18n.T("worktree.removeHint", nil)))
	}
	return SlashCommandResult{Output: strings.Join(lines, "\n")}
}
