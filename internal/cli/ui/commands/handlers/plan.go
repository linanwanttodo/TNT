// /plan 处理器：展示会话的 markdown 计划与清单进度；`/plan edit` 打印路径让终端
// 用户打开，VS Code 宿主则在编辑器里打开同一文件。
//
// 来源：extensions/cli/src/ui/commands/handlers/plan.ts
package handlers

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/plans"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// HandlePlan 处理 /plan [show|view|edit]。
func HandlePlan(args []string) SlashCommandResult {
	subcommand := ""
	if len(args) > 0 {
		subcommand = strings.ToLower(args[0])
	}
	snapshot := plans.ReadPlanSnapshot(plans.PlanFileOptions{Root: util.WorkspaceRoot(context.Background())})

	if subcommand == "edit" {
		if !snapshot.Exists {
			return SlashCommandResult{Output: cmdYellow(i18n.T("plan.none", map[string]any{"path": snapshot.RelativePath}))}
		}
		return SlashCommandResult{Output: i18n.T("plan.editPath", map[string]any{"path": snapshot.Path})}
	}

	if subcommand != "" && subcommand != "show" && subcommand != "view" {
		return SlashCommandResult{Output: cmdYellow(i18n.T("plan.unknown", map[string]any{"subcommand": subcommand}))}
	}

	if !snapshot.Exists {
		return SlashCommandResult{Output: cmdDim(i18n.T("plan.none", map[string]any{"path": snapshot.RelativePath}))}
	}

	lines := []string{
		cmdBold(i18n.T("plan.header", map[string]any{
			"done":  snapshot.Done,
			"total": snapshot.Total,
			"path":  snapshot.RelativePath,
		})),
		"",
		strings.TrimRight(snapshot.Content, " \t\n\r\f\v"),
	}
	if snapshot.Total == 0 {
		lines = append(lines, "", cmdDim(i18n.T("plan.noSteps", nil)))
	} else if snapshot.CurrentStep != nil {
		lines = append(lines, "", i18n.T("plan.nextStep", map[string]any{
			"step": snapshot.CurrentStep.Index,
			"text": snapshot.CurrentStep.Text,
		}))
	} else {
		lines = append(lines, "", cmdGreen(i18n.T("plan.allDone", nil)))
	}
	return SlashCommandResult{Output: strings.Join(lines, "\n")}
}
