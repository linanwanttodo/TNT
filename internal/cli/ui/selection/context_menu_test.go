// selection/contextMenu 的单元测试，逐条对应 TS 的 contextMenu.test.ts。
//
// 来源：extensions/cli/src/ui/selection/contextMenu.test.ts
package selection

import "testing"

func TestContextMenuItems(t *testing.T) {
	empty := ContextMenuItems(ContextMenuAvailability{HasSelection: false, TargetHasText: false})
	want := []struct {
		id      ContextMenuAction
		enabled bool
	}{{"copy", false}, {"paste", true}, {"selectAll", false}}
	if len(empty) != len(want) {
		t.Fatalf("len = %d", len(empty))
	}
	for i, w := range want {
		if empty[i].ID != w.id || empty[i].Enabled != w.enabled {
			t.Fatalf("item %d = %+v, want %+v", i, empty[i], w)
		}
	}

	ready := ContextMenuItems(ContextMenuAvailability{HasSelection: true, TargetHasText: true})
	for _, item := range ready {
		if !item.Enabled {
			t.Fatalf("expected enabled: %+v", item)
		}
	}
	labelKeys := []ContextMenuLabelKey{"selection.menuCopy", "selection.menuPaste", "selection.menuSelectAll"}
	for i, key := range labelKeys {
		if ready[i].LabelKey != key {
			t.Fatalf("label %d = %s, want %s", i, ready[i].LabelKey, key)
		}
	}
}

func TestContextMenuFirstEnabledIndex(t *testing.T) {
	items := ContextMenuItems(ContextMenuAvailability{HasSelection: false, TargetHasText: true})
	if got := FirstEnabledIndex(items); got != 1 {
		t.Fatalf("got %d, want 1", got)
	}
}

func TestContextMenuMoveMenuIndex(t *testing.T) {
	items := ContextMenuItems(ContextMenuAvailability{HasSelection: false, TargetHasText: false})
	if got := MoveMenuIndex(1, 1, items); got != 1 {
		t.Fatalf("only paste enabled: got %d", got)
	}
	ready := ContextMenuItems(ContextMenuAvailability{HasSelection: true, TargetHasText: true})
	if got := MoveMenuIndex(0, -1, ready); got != 2 {
		t.Fatalf("wrap backwards: got %d", got)
	}
	if got := MoveMenuIndex(2, 1, ready); got != 0 {
		t.Fatalf("wrap forwards: got %d", got)
	}
}

func TestContextMenuPerformAction(t *testing.T) {
	var calls []string
	handlers := ContextMenuActionHandlers{
		Copy:      func(target ContextMenuTarget) { calls = append(calls, "copy:"+string(target)) },
		Paste:     func() { calls = append(calls, "paste") },
		SelectAll: func(target ContextMenuTarget) { calls = append(calls, "selectAll:"+string(target)) },
	}
	PerformContextMenuAction(ContextMenuCopy, ContextMenuTargetComposer, handlers)
	PerformContextMenuAction(ContextMenuPaste, ContextMenuTargetTranscript, handlers)
	PerformContextMenuAction(ContextMenuSelectAll, ContextMenuTargetTranscript, handlers)
	want := []string{"copy:composer", "paste", "selectAll:transcript"}
	if len(calls) != len(want) {
		t.Fatalf("calls = %v", calls)
	}
	for i := range want {
		if calls[i] != want[i] {
			t.Fatalf("call %d = %s, want %s", i, calls[i], want[i])
		}
	}
}

func TestContextMenuEnabled(t *testing.T) {
	if !ContextMenuEnabled(map[string]string{}) {
		t.Fatal("empty env must enable menu")
	}
	if ContextMenuEnabled(map[string]string{"TNT_RIGHT_CLICK_MENU": "0"}) {
		t.Fatal("TNT_RIGHT_CLICK_MENU=0 must disable menu")
	}
}
