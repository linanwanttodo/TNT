// TodoIndicator 测试：完成项标记、五条可见行与更多摘要、折叠切换、全部完成隐藏。
// 来源：extensions/cli/src/ui/components/TodoIndicator.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func c192Todos(entries ...tools.Todo) []tools.Todo {
	out := make([]tools.Todo, len(entries))
	for i, entry := range entries {
		if entry.ID == 0 {
			entry.ID = i + 1
		}
		out[i] = entry
	}
	return out
}

func c192TodoFrame(todos []tools.Todo, expanded *bool) string {
	return strings.Join(RenderTodoIndicator(TodoIndicatorProps{Todos: todos, Expanded: expanded}), "\n")
}

func TestTodoIndicator(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() {
		i18n.SetLocale(previous)
		i18n.SetLocale(i18n.LocaleEn)
	})

	t.Run("keeps finished rows, shows five open rows, summarizes rest", func(t *testing.T) {
		frame := c192TodoFrame(c192Todos(
			tools.Todo{Text: "task 1"},
			tools.Todo{Text: "task 2"},
			tools.Todo{Text: "task 3"},
			tools.Todo{Text: "task 4"},
			tools.Todo{Text: "task 5"},
			tools.Todo{Text: "task 6"},
			tools.Todo{Text: "task 7"},
			tools.Todo{Text: "finished one", Done: true},
			tools.Todo{Text: "finished two", Done: true},
		), nil)
		for _, want := range []string{
			"TODO", "· 2/9", "☑ finished one", "☑ finished two",
			"├─ ☐ task 1", "☐ task 5", "└─ … 2 more",
		} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		if strings.Contains(frame, "task 6") {
			t.Fatalf("overflow rows should be hidden:\n%s", frame)
		}
	})

	t.Run("folds to the header counter and back", func(t *testing.T) {
		wasExpanded := ui.IsTodoExpanded()
		if wasExpanded {
			ui.ToggleTodoExpanded()
		}
		t.Cleanup(func() {
			if ui.IsTodoExpanded() != wasExpanded {
				ui.ToggleTodoExpanded()
			}
		})
		folded := c192TodoFrame(c192Todos(tools.Todo{Text: "task 1"}), nil)
		if !strings.Contains(folded, "· 0/1") || !strings.Contains(folded, "▸") || strings.Contains(folded, "task 1") {
			t.Fatalf("unexpected folded frame:\n%s", folded)
		}
		ui.ToggleTodoExpanded()
		expanded := c192TodoFrame(c192Todos(tools.Todo{Text: "task 1"}), nil)
		if !strings.Contains(expanded, "▾") || !strings.Contains(expanded, "☐ task 1") {
			t.Fatalf("unexpected expanded frame:\n%s", expanded)
		}
	})

	t.Run("shows every open row and closes spine when five or fewer remain", func(t *testing.T) {
		frame := c192TodoFrame(c192Todos(
			tools.Todo{Text: "done one", Done: true},
			tools.Todo{Text: "done two", Done: true},
			tools.Todo{Text: "done three", Done: true},
			tools.Todo{Text: "done four", Done: true},
			tools.Todo{Text: "done five", Done: true},
			tools.Todo{Text: "done six", Done: true},
			tools.Todo{Text: "task 1"},
			tools.Todo{Text: "task 2"},
			tools.Todo{Text: "task 3"},
			tools.Todo{Text: "task 4"},
			tools.Todo{Text: "task 5"},
		), nil)
		for _, want := range []string{"· 6/11", "├─ ☐ task 1", "└─ ☐ task 5"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		if strings.Contains(frame, "…") {
			t.Fatalf("no overflow expected:\n%s", frame)
		}
	})

	t.Run("takes no space once every todo is done", func(t *testing.T) {
		if frame := c192TodoFrame(c192Todos(tools.Todo{Text: "finished", Done: true}), nil); frame != "" {
			t.Fatalf("got %q, want empty", frame)
		}
	})
}
