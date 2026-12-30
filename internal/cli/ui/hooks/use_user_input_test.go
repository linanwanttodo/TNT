// handleControlKeys 测试：Ctrl+O 折叠思考、Ctrl+P 打开面板、Ctrl+X/Ctrl+R 操作排队消息。
//
// 来源：extensions/cli/src/ui/hooks/useUserInput.test.ts
package hooks

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/cli/ui"
)

func drainUserInputQueue() {
	for stream.MessageQueueInstance.GetNextMessage() != nil {
	}
}

func ctrlKey(name string, ctrl bool) Key {
	sequence := name
	if ctrl {
		sequence = "\x18" + name
	}
	return Key{Name: name, Ctrl: ctrl, Sequence: sequence}
}

func setupUserInputTest(t *testing.T) {
	t.Helper()
	drainUserInputQueue()
	t.Cleanup(func() {
		drainUserInputQueue()
		ui.ResetComposerDraft()
		ui.ResetReasoningFold()
		ui.ResetToolOutputFold()
	})
}

func TestHandleControlKeysTogglesReasoningFold(t *testing.T) {
	setupUserInputTest(t)
	options := ControlKeysOptions{Key: ctrlKey("o", true), Exit: func() {}}
	if ui.IsReasoningExpanded() {
		t.Fatal("reasoning fold should start collapsed")
	}
	if !HandleControlKeys(options) {
		t.Fatal("first Ctrl+O should be handled")
	}
	if !ui.IsReasoningExpanded() {
		t.Fatal("reasoning fold should expand")
	}
	if !HandleControlKeys(options) {
		t.Fatal("second Ctrl+O should be handled")
	}
	if ui.IsReasoningExpanded() {
		t.Fatal("reasoning fold should collapse")
	}
}

func TestHandleControlKeysOpensPaletteOnCtrlP(t *testing.T) {
	setupUserInputTest(t)
	calls := 0
	handled := HandleControlKeys(ControlKeysOptions{
		Key:           ctrlKey("p", true),
		Exit:          func() {},
		OnOpenPalette: func() { calls++ },
	})
	if !handled {
		t.Fatal("Ctrl+P with palette should be handled")
	}
	if calls != 1 {
		t.Fatalf("onOpenPalette calls = %d, want 1", calls)
	}
	if HandleControlKeys(ControlKeysOptions{Key: ctrlKey("p", true), Exit: func() {}}) {
		t.Fatal("Ctrl+P without palette should fall through")
	}
}

func TestHandleControlKeysRemovesNewestQueuedMessage(t *testing.T) {
	setupUserInputTest(t)
	stream.MessageQueueInstance.EnqueueMessage("first", nil, nil)
	stream.MessageQueueInstance.EnqueueMessage("second", nil, nil)
	if !HandleControlKeys(ControlKeysOptions{Key: ctrlKey("x", true), Exit: func() {}}) {
		t.Fatal("Ctrl+X should be handled")
	}
	queued := stream.MessageQueueInstance.GetAllMessages()
	if len(queued) != 1 || queued[0].Message != "first" {
		t.Fatalf("queued = %+v, want [first]", queued)
	}
}

func TestHandleControlKeysRecallsNewestQueuedMessage(t *testing.T) {
	setupUserInputTest(t)
	stream.MessageQueueInstance.EnqueueMessage("keep", nil, nil)
	stream.MessageQueueInstance.EnqueueMessage("recall me", nil, nil)
	if !HandleControlKeys(ControlKeysOptions{Key: ctrlKey("r", true), Exit: func() {}}) {
		t.Fatal("Ctrl+R should be handled")
	}
	queued := stream.MessageQueueInstance.GetAllMessages()
	if len(queued) != 1 || queued[0].Message != "keep" {
		t.Fatalf("queued = %+v, want [keep]", queued)
	}
	draft := ui.GetComposerDraft()
	if draft == nil || draft.Text != "recall me" {
		t.Fatalf("composer draft = %+v, want recall me", draft)
	}
}

func TestHandleControlKeysLeavesQueueToPopupWhenDisabled(t *testing.T) {
	setupUserInputTest(t)
	stream.MessageQueueInstance.EnqueueMessage("stay", nil, nil)
	disabled := false
	if HandleControlKeys(ControlKeysOptions{
		Key:                 ctrlKey("x", true),
		Exit:                func() {},
		QueueActionsEnabled: &disabled,
	}) {
		t.Fatal("Ctrl+X should not be handled when queue actions are disabled")
	}
	if stream.MessageQueueInstance.GetQueueLength() != 1 {
		t.Fatalf("queue length = %d, want 1", stream.MessageQueueInstance.GetQueueLength())
	}
}

func TestHandleControlKeysLeavesUnhandledKey(t *testing.T) {
	setupUserInputTest(t)
	if HandleControlKeys(ControlKeysOptions{Key: ctrlKey("o", false), Exit: func() {}}) {
		t.Fatal("unhandled key should return false")
	}
}
