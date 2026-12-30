// /jobs 与 /todos 处理器：/jobs 直接打开后台任务选择器；/todos 从当前会话历史
// 重放待办状态并以勾选清单展示。
//
// 来源：extensions/cli/src/ui/commands/handlers/misc.ts
package handlers

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

// HandleJobs 打开后台任务选择器。
func HandleJobs() SlashCommandResult {
	return SlashCommandResult{OpenJobsSelector: true}
}

// HandleTodos 打印当前会话的待办清单。
func HandleTodos() SlashCommandResult {
	var history []core.ChatHistoryItem
	if services.Services.ChatHistory != nil {
		history = services.Services.ChatHistory.GetHistory()
	}
	todos, _ := tools.ReadTodoState(history)

	if len(todos) == 0 {
		return SlashCommandResult{Output: cmdDim(i18n.T("todos.none", nil))}
	}

	done := 0
	for _, todo := range todos {
		if todo.Done {
			done++
		}
	}
	symbols := ui.CurrentSymbols()
	lines := make([]string, 0, len(todos))
	for _, todo := range todos {
		mark := cmdDim(symbols.Ring)
		text := todo.Text
		if todo.Done {
			mark = cmdGreen(symbols.Check)
			text = cmdDim(text)
		}
		id := cmdCyan(fmt.Sprintf("#%d", todo.ID))
		lines = append(lines, "  "+mark+" "+id+" "+text)
	}

	out := []string{cmdBold(i18n.T("todos.header", map[string]any{"done": done, "total": len(todos)})), ""}
	out = append(out, lines...)
	return SlashCommandResult{Output: strings.Join(out, "\n")}
}
