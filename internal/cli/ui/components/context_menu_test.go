// ContextMenu 测试：菜单项渲染、无选区时禁用复制、点击启用项触发动作。
//
// 来源：extensions/cli/src/ui/components/ContextMenu.test.tsx
package components

import (
	"strings"
	"testing"
)

func TestContextMenu(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("renders the entries and disables copy without a selection", func(t *testing.T) {
		items := ContextMenuItems(false, true)
		menu := &ContextMenu{
			Menu:    &ContextMenuView{Row: 2, Col: 2, Items: items, SelectedIndex: 1},
			Rows:    10,
			Columns: 30,
		}
		frame := menu.Render()
		for _, want := range []string{"Copy", "Paste", "Select all"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q: %q", want, frame)
			}
		}
		if items[0].Enabled {
			t.Fatal("copy should be disabled without a selection")
		}
	})

	t.Run("runs an enabled entry on click", func(t *testing.T) {
		actions := make([]ContextMenuAction, 0)
		items := ContextMenuItems(true, true)
		menu := &ContextMenu{
			Menu:     &ContextMenuView{Row: 2, Col: 2, Items: items, SelectedIndex: 0},
			Rows:     10,
			Columns:  30,
			OnAction: func(action ContextMenuAction) { actions = append(actions, action) },
		}
		// Absolute menu at row 2, col 2: the first row inside the border is Copy.
		if !menu.HandleClick(3, 3) {
			t.Fatal("click on Copy should be handled")
		}
		if len(actions) != 1 || actions[0] != "copy" {
			t.Fatalf("actions = %v, want [copy]", actions)
		}
	})
}
