// 输入框上方的待办清单：完成项保留勾选标记，未完成项超过预算折叠成摘要行，
// 点击标题箭头可整块折叠只留计数。
//
// 来源：extensions/cli/src/ui/components/TodoIndicator.tsx
package components

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

const c192MaxVisibleTodos = 5

// TodoIndicatorProps 是待办指示器的输入。
type TodoIndicatorProps struct {
	Todos   []tools.Todo
	MaxRows int
	// Expanded 为 nil 时读取全局折叠偏好（todoFold）。
	Expanded *bool
}

// RenderTodoIndicator 渲染待办清单文本行；无待办或全部完成时返回 nil。
func RenderTodoIndicator(props TodoIndicatorProps) []string {
	todos := props.Todos
	if len(todos) == 0 {
		return nil
	}
	done := make([]tools.Todo, 0)
	open := make([]tools.Todo, 0)
	for _, todo := range todos {
		if todo.Done {
			done = append(done, todo)
		} else {
			open = append(open, todo)
		}
	}
	if len(open) == 0 {
		return nil
	}
	maxRows := props.MaxRows
	if maxRows <= 0 {
		maxRows = c192MaxVisibleTodos
	}
	expanded := ui.IsTodoExpanded()
	if props.Expanded != nil {
		expanded = *props.Expanded
	}
	branch := func(isLast bool) string {
		if isLast {
			return "└─ "
		}
		return "├─ "
	}
	row := func(todo tools.Todo, isLast bool) string {
		if todo.Done {
			return branch(isLast) + "☑ " + todo.Text
		}
		return branch(isLast) + "☐ " + todo.Text
	}
	header := func() string {
		marker := " ▸"
		if expanded {
			marker = " ▾"
		}
		return fmt.Sprintf("%s · %d/%d%s", i18n.T("todos.badge", nil), len(done), len(todos), marker)
	}
	if !expanded {
		return []string{header()}
	}
	limit := maxRows
	if limit < 1 {
		limit = 1
	}
	visibleCount := len(open)
	if visibleCount > limit {
		visibleCount = limit
	}
	visible := open[:visibleCount]
	hidden := len(open) - len(visible)
	lines := []string{header()}
	for _, todo := range done {
		lines = append(lines, row(todo, false))
	}
	for index, todo := range visible {
		isLast := hidden == 0 && index == len(visible)-1
		lines = append(lines, row(todo, isLast))
	}
	if hidden > 0 {
		lines = append(lines, "└─ "+i18n.T("ui.todoMore", map[string]any{"count": hidden}))
	}
	return lines
}
