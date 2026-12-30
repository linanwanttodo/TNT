// ChecklistDisplay 测试：复选框渲染、空清单、全部完成与混合标题。
//
// 来源：extensions/cli/src/ui/components/ChecklistDisplay.test.tsx
package components

import (
	"strings"
	"testing"
)

func TestChecklistDisplay(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("should highlight the first incomplete item", func(t *testing.T) {
		content := "Task list status:\n- [x] Completed task\n- [ ] First incomplete task\n- [ ] Second incomplete task"
		output := RenderChecklistDisplay(ChecklistDisplayProps{Content: content})
		for _, want := range []string{"✓", "○", "Completed task", "First incomplete task", "Second incomplete task"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q: %q", want, output)
			}
		}
		if strings.Contains(output, "Task list status:") {
			t.Fatalf("marker line should be hidden: %q", output)
		}
	})

	t.Run("should handle empty checklist", func(t *testing.T) {
		output := RenderChecklistDisplay(ChecklistDisplayProps{Content: "Task list status:"})
		// TS 断言 output toBeDefined()：标记行被隐藏后帧仍是合法字符串。
		if strings.Contains(output, "Task list status:") {
			t.Fatalf("marker line should be hidden: %q", output)
		}
	})

	t.Run("should handle all completed tasks", func(t *testing.T) {
		content := "Task list status:\n- [x] Completed task 1\n- [x] Completed task 2"
		output := RenderChecklistDisplay(ChecklistDisplayProps{Content: content})
		for _, want := range []string{"✓", "Completed task 1", "Completed task 2"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q: %q", want, output)
			}
		}
	})

	t.Run("should handle mixed content with headers", func(t *testing.T) {
		content := "Task list status:\n## Important Tasks\n- [x] Done task\n- [ ] Todo task\n\n## Other Tasks\n- [ ] Another todo"
		output := RenderChecklistDisplay(ChecklistDisplayProps{Content: content})
		for _, want := range []string{"Important Tasks", "Other Tasks", "✓", "○"} {
			if !strings.Contains(output, want) {
				t.Fatalf("output missing %q: %q", want, output)
			}
		}
	})
}
