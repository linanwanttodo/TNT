// composer 鼠标选区测试：拖选复制、双击选词、vim normal 模式放行、
// 剪贴板粘贴与粘贴替换选区。
// 来源：extensions/cli/src/ui/components/TextInput.mouse.test.tsx
package components

import (
	"os"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

type c192TextInputHarness struct {
	input   *TextInput
	buffer  *VisualTextBuffer
	status  []string
	cleanup func()
}

func c192MountTextInput(t *testing.T, initialText string, allowMouseSelection bool) *c192TextInputHarness {
	t.Helper()
	buffer := NewVisualTextBuffer(initialText, 20, 4)
	harness := &c192TextInputHarness{buffer: buffer}
	input, cleanup := NewTextInput(TextInputProps{
		Buffer:              buffer,
		Focus:               true,
		AllowMouseSelection: allowMouseSelection,
		OnStatusMessage:     func(message string) { harness.status = append(harness.status, message) },
	})
	harness.input = input
	harness.cleanup = cleanup
	t.Cleanup(cleanup)
	if GetComposerSelectionChannel() == nil {
		t.Fatalf("composer channel did not mount")
	}
	return harness
}

type c192CopyCall struct {
	text string
}

func c192StubClipboard(t *testing.T, pasted string, calls *[]c192CopyCall) {
	t.Helper()
	originalCopy := CopyTextToClipboard
	originalRead := ReadClipboardText
	CopyTextToClipboard = func(text string) (CopyOutcome, error) {
		*calls = append(*calls, c192CopyCall{text: text})
		return CopyOutcome{Channels: []string{"osc52"}}, nil
	}
	ReadClipboardText = func() (string, error) { return pasted, nil }
	t.Cleanup(func() {
		CopyTextToClipboard = originalCopy
		ReadClipboardText = originalRead
	})
}

func c192Mouse(name string, row, col int) MouseEvent {
	return MouseEvent{Name: name, Row: row, Col: col}
}

func TestTextInputMouseSelection(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	t.Run("drag-selects the input and copies the range", func(t *testing.T) {
		if err := os.Unsetenv("TNT_COPY_ON_SELECT"); err != nil {
			t.Fatal(err)
		}
		var calls []c192CopyCall
		c192StubClipboard(t, "pasted", &calls)
		harness := c192MountTextInput(t, "abcdef", true)
		channel := GetComposerSelectionChannel()
		if !channel.HitTest(1, 1) {
			t.Fatalf("hitTest(1,1) = false")
		}
		channel.HandleMouse(c192Mouse("left-press", 1, 1))
		channel.HandleMouse(c192Mouse("left-drag", 1, 4))
		channel.HandleMouse(c192Mouse("left-release", 1, 4))
		if len(calls) != 1 || calls[0].text != "abc" {
			t.Fatalf("copy calls = %+v, want one call with abc", calls)
		}
		if len(harness.status) != 1 || harness.status[0] != "copied 1 line" {
			t.Fatalf("status = %v, want [copied 1 line]", harness.status)
		}
		if channel.HasSelection() {
			t.Fatalf("selection should clear after copy")
		}
	})

	t.Run("keeps selection when copy-on-select is off and clears on click", func(t *testing.T) {
		t.Setenv("TNT_COPY_ON_SELECT", "0")
		var calls []c192CopyCall
		c192StubClipboard(t, "", &calls)
		c192MountTextInput(t, "abcdef", true)
		channel := GetComposerSelectionChannel()
		channel.HandleMouse(c192Mouse("left-press", 1, 1))
		channel.HandleMouse(c192Mouse("left-drag", 1, 4))
		channel.HandleMouse(c192Mouse("left-release", 1, 4))
		if len(calls) != 0 {
			t.Fatalf("copy should not run with copy-on-select off")
		}
		if !channel.HasSelection() {
			t.Fatalf("selection should remain")
		}
		channel.HandleMouse(c192Mouse("left-press", 1, 6))
		channel.HandleMouse(c192Mouse("left-release", 1, 6))
		if channel.HasSelection() {
			t.Fatalf("selection should clear on click")
		}
	})

	t.Run("selects a word on double click", func(t *testing.T) {
		t.Setenv("TNT_COPY_ON_SELECT", "0")
		var calls []c192CopyCall
		c192StubClipboard(t, "", &calls)
		c192MountTextInput(t, "hello world", true)
		channel := GetComposerSelectionChannel()
		channel.HandleMouse(c192Mouse("left-press", 1, 8))
		channel.HandleMouse(c192Mouse("left-release", 1, 8))
		channel.HandleMouse(c192Mouse("left-press", 1, 8))
		channel.HandleMouse(c192Mouse("left-release", 1, 8))
		if !channel.HasSelection() {
			t.Fatalf("double click should select word")
		}
		channel.CopySelection()
		if len(calls) != 1 || calls[0].text != "world" {
			t.Fatalf("copy calls = %+v, want world", calls)
		}
	})

	t.Run("does not take over mouse selection in vim normal mode", func(t *testing.T) {
		t.Setenv("TNT_COPY_ON_SELECT", "0")
		var calls []c192CopyCall
		c192StubClipboard(t, "", &calls)
		c192MountTextInput(t, "abcdef", false)
		channel := GetComposerSelectionChannel()
		channel.HandleMouse(c192Mouse("left-press", 1, 1))
		channel.HandleMouse(c192Mouse("left-drag", 1, 5))
		channel.HandleMouse(c192Mouse("left-release", 1, 5))
		if channel.HasSelection() {
			t.Fatalf("selection should be disabled in vim normal mode")
		}
	})

	t.Run("pastes clipboard text at the caret", func(t *testing.T) {
		var calls []c192CopyCall
		c192StubClipboard(t, "pasted", &calls)
		harness := c192MountTextInput(t, "ab", true)
		GetComposerSelectionChannel().PasteClipboard()
		if harness.buffer.Text() != "pastedab" {
			t.Fatalf("buffer text = %q, want pastedab", harness.buffer.Text())
		}
		if len(harness.status) != 0 {
			t.Fatalf("status = %v, want empty", harness.status)
		}
	})

	t.Run("replaces the selection when pasting", func(t *testing.T) {
		t.Setenv("TNT_COPY_ON_SELECT", "0")
		var calls []c192CopyCall
		c192StubClipboard(t, "pasted", &calls)
		harness := c192MountTextInput(t, "abcdef", true)
		channel := GetComposerSelectionChannel()
		channel.HandleMouse(c192Mouse("left-press", 1, 1))
		channel.HandleMouse(c192Mouse("left-drag", 1, 4))
		channel.HandleMouse(c192Mouse("left-release", 1, 4))
		channel.PasteClipboard()
		if harness.buffer.Text() != "pasteddef" {
			t.Fatalf("buffer text = %q, want pasteddef", harness.buffer.Text())
		}
	})
}
