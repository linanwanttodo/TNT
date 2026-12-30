// `/checkpoint`：列出每轮开始前记录的工作区快照，并把工作树恢复到其中一次。
// 恢复不触碰对话历史，也不触碰用户自己的 git index。
//
// 来源：extensions/cli/src/ui/commands/handlers/checkpoint.ts
package handlers

import (
	"os"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// HandleCheckpoint 处理 /checkpoint list|restore 子命令。
func HandleCheckpoint(args []string) SlashCommandResult {
	subcommand := "list"
	if len(args) > 0 && args[0] != "" {
		subcommand = strings.ToLower(args[0])
	}
	currentSession := session.GetCurrentSession()
	sessionID := currentSession.SessionID
	workspaceDir := currentSession.WorkspaceDirectory
	if workspaceDir == "" {
		workspaceDir, _ = os.Getwd()
	}

	if subcommand == "list" {
		checkpoints := session.ListWorkspaceCheckpoints(sessionID)
		if len(checkpoints) == 0 {
			return SlashCommandResult{Exit: false, Output: cmdDim(i18n.T("checkpoint.empty", nil))}
		}
		lines := []string{cmdBold(i18n.T("checkpoint.header", map[string]any{"count": len(checkpoints)}))}
		for _, entry := range checkpoints {
			label := ""
			if entry.Label != "" {
				label = "  " + entry.Label
			}
			lines = append(lines, "  "+cmdCyan(entry.ID)+"  "+
				cmdDim("turn "+strconv.Itoa(entry.TurnIndex))+cmdDim(label)+"  "+cmdDim(entry.CreatedAt))
		}
		return SlashCommandResult{Exit: false, Output: strings.Join(lines, "\n")}
	}

	if subcommand == "restore" || subcommand == "rollback" {
		query := ""
		if len(args) > 1 {
			query = args[1]
		}
		if query == "" {
			return SlashCommandResult{Exit: false, Output: cmdYellow(i18n.T("checkpoint.usage", nil))}
		}
		entry := session.FindWorkspaceCheckpoint(sessionID, query)
		if entry == nil {
			return SlashCommandResult{
				Exit:   false,
				Output: cmdRed(i18n.T("checkpoint.notFound", map[string]any{"query": query})),
			}
		}
		result, err := session.RestoreWorkspaceCheckpoint(session.RestoreWorkspaceCheckpointOptions{
			SessionID:    sessionID,
			WorkspaceDir: workspaceDir,
			CheckpointID: entry.ID,
		})
		if err != nil {
			return SlashCommandResult{
				Exit: false,
				Output: cmdRed(i18n.T("checkpoint.restoreFailed", map[string]any{
					"id":    entry.ID,
					"error": err.Error(),
				})),
			}
		}
		return SlashCommandResult{
			Exit: false,
			Output: cmdGreen(i18n.T("checkpoint.restored", map[string]any{
				"id":       entry.ID,
				"turn":     entry.TurnIndex,
				"restored": len(result.Restored),
				"deleted":  len(result.Deleted),
			})),
		}
	}

	return SlashCommandResult{
		Exit:   false,
		Output: cmdYellow(i18n.T("checkpoint.unknownSubcommand", map[string]any{"subcommand": subcommand})),
	}
}
