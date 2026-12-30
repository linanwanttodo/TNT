// /fork、/title、/goal、/sessions、/tree、/subagents、/back 处理器：会话管理的
// 捷径。选择器类命令只返回开屏标志；子代理列表同时打印文本供 headless 使用。
//
// 来源：extensions/cli/src/ui/commands/handlers/sessions.ts
package handlers

import (
	"strings"

	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// HandleFork 返回等一下要运行的 fork 命令；能复制到剪贴板时顺带复制。
func HandleFork() SlashCommandResult {
	current := session.GetCurrentSession()
	forkCommand := "tnt --fork " + current.SessionID
	outcome, err := cliutils.CopyText(forkCommand, cliutils.CopyOptions{})
	if err == nil && len(outcome.Channels) > 0 {
		return SlashCommandResult{
			Exit:   false,
			Output: cmdGray(i18n.T("session.forkCopied", map[string]any{"command": forkCommand})),
		}
	}
	return SlashCommandResult{Exit: false, Output: cmdGray(forkCommand)}
}

// HandleTitle 处理 /title（/rename 同）。
func HandleTitle(args []string) SlashCommandResult {
	title := strings.TrimSpace(strings.Join(args, " "))
	if title == "" {
		return SlashCommandResult{Exit: false, Output: cmdYellow(i18n.T("session.titleUsage", nil))}
	}
	session.UpdateSessionTitle(title)
	return SlashCommandResult{
		Exit:   false,
		Output: cmdGreen(i18n.T("session.titleUpdated", map[string]any{"title": title})),
	}
}

// HandleGoal 处理 /goal：无参数显示当前目标，clear/none 清除，其余设置。
func HandleGoal(args []string) SlashCommandResult {
	goal := strings.TrimSpace(strings.Join(args, " "))
	if goal == "" {
		current := session.GetSessionGoal()
		if current != "" {
			return SlashCommandResult{
				Exit:   false,
				Output: cmdDim(i18n.T("session.currentGoal", map[string]any{"goal": current})),
			}
		}
		return SlashCommandResult{Exit: false, Output: cmdYellow(i18n.T("session.goalUsage", nil))}
	}

	if strings.EqualFold(goal, "clear") || strings.EqualFold(goal, "none") {
		session.SetSessionGoal("")
		return SlashCommandResult{Exit: false, Output: cmdDim(i18n.T("session.goalCleared", nil))}
	}

	session.SetSessionGoal(goal)
	return SlashCommandResult{
		Exit:   false,
		Output: cmdGreen(i18n.T("session.goalSet", map[string]any{"goal": goal})),
	}
}

// HandleSessions 打开会话选择器。
func HandleSessions() SlashCommandResult {
	return SlashCommandResult{OpenSessionSelector: true}
}

// HandleTree 打开会话树选择器；headless 运行得到列表。
func HandleTree() SlashCommandResult {
	return SlashCommandResult{OpenTreeSelector: true}
}

// HandleSubagents 列出当前会话的子代理会话并打开选择器。
func HandleSubagents() SlashCommandResult {
	parent := session.GetCurrentSession()
	children := session.ListSubagentSessions(parent.SessionID)

	if len(children) == 0 {
		return SlashCommandResult{Exit: false, Output: cmdDim(i18n.T("subagent.empty", nil))}
	}

	lines := make([]string, 0, len(children))
	for _, child := range children {
		label := child.SubagentType
		if label == "" {
			label = i18n.T("subagent.unlabeled", nil)
		}
		preview := ""
		if child.FirstUserMessage != "" {
			firstLine := strings.Split(child.FirstUserMessage, "\n")[0]
			preview = " - " + firstLine
		}
		lines = append(lines, "  "+cmdCyan(label)+" "+cmdDim(child.SessionID)+preview)
	}

	out := []string{
		cmdBold(i18n.T("subagent.title", map[string]any{"count": len(children)})),
		"",
	}
	out = append(out, lines...)
	return SlashCommandResult{
		Exit:                  false,
		OpenSubagentsSelector: true,
		Output:                strings.Join(out, "\n"),
	}
}

// HandleBackToParent 返回父会话 id；当前不是委派会话时给出说明。
func HandleBackToParent() SlashCommandResult {
	parentSessionID := session.GetCurrentSession().ParentSessionID
	if parentSessionID == "" {
		return SlashCommandResult{Exit: false, Output: cmdDim(i18n.T("subagent.noParent", nil))}
	}
	return SlashCommandResult{Exit: false, LoadSessionID: parentSessionID}
}
