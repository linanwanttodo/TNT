// 待办提醒：连续多次工具调用没有更新 Todo 时，在下一个工具结果里提醒模型保持清单真实。
// 提醒随工具结果尾部发送（缓存前缀之后），不会像改 system 消息那样让前缀失效。
//
// 来源：core/loop/todoReminder.ts
package loop

import (
	"fmt"
	"strings"
)

// Todo 是 core/tools/todo.ts 的待办条目。
// shortcut: core/tools/todo.ts（batch 10）未落盘，先镜像用到的最小字段；落盘后调用方做一次转换。
type Todo struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// TodoReminderThreshold 是连续多少次工具调用未更新 Todo 后提醒。
// 十次就是十次：更短会在普通读写段里反复打断，提醒太频繁模型就学会忽略。
const TodoReminderThreshold = 10

// BuildTodoReminder 生成提醒文本，列出当前清单与完成数。
func BuildTodoReminder(todos []Todo, threshold int) string {
	done := 0
	lines := make([]string, 0, len(todos))
	for _, todo := range todos {
		if todo.Done {
			done++
		}
		mark := " "
		if todo.Done {
			mark = "x"
		}
		lines = append(lines, fmt.Sprintf("[%s] #%d: %s", mark, todo.ID, todo.Text))
	}
	return fmt.Sprintf(
		"%d tool calls have passed without a todo update. Keep the list below truthful as you work: mark an item completed only when its result is verified, add work you have discovered, and keep at most one item in progress.\n\nCurrent todo list (%d of %d done):\n%s",
		threshold, done, len(todos), strings.Join(lines, "\n"),
	)
}

// TodoReminderTracker 是每轮的待办提醒状态。
type TodoReminderTracker struct {
	callsSinceUpdate int
}

// RecordToolResult 记一次完成的工具结果，越过阈值且清单非空时返回提醒文本。
func (t *TodoReminderTracker) RecordToolResult(toolName string, todos []Todo) *string {
	if toolName == "Todo" {
		t.callsSinceUpdate = 0
		return nil
	}
	t.callsSinceUpdate++
	if t.callsSinceUpdate < TodoReminderThreshold {
		return nil
	}
	if len(todos) == 0 {
		return nil
	}
	t.callsSinceUpdate = 0
	message := BuildTodoReminder(todos, TodoReminderThreshold)
	return &message
}
