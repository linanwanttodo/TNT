// TextBuffer 的文本、光标、粘贴折叠、快速输入、bracketed paste 与终端应答过滤测试。
// 来源：extensions/cli/src/ui/TextBuffer.test.ts
package ui

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func mustText(t *testing.T, b *TextBuffer, want string) {
	t.Helper()
	if got := b.Text(); got != want {
		t.Fatalf("text = %q, want %q", got, want)
	}
}

func mustCursor(t *testing.T, b *TextBuffer, want int) {
	t.Helper()
	if got := b.Cursor(); got != want {
		t.Fatalf("cursor = %d, want %d", got, want)
	}
}

// waitPasteFlushed 轮询等待粘贴模式的静默刷新结束，替代固定 sleep 后再断言。
func waitPasteFlushed(t *testing.T, b *TextBuffer, want bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for b.IsInPasteMode() != want {
		if time.Now().After(deadline) {
			t.Fatalf("paste mode = %v, want %v", b.IsInPasteMode(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestTextBufferConstructor(t *testing.T) {
	b := NewTextBuffer()
	mustText(t, b, "")
	mustCursor(t, b, 0)

	b2 := NewTextBuffer("hello")
	mustText(t, b2, "hello")
	mustCursor(t, b2, 5)
}

func TestTextBufferSetText(t *testing.T) {
	b := NewTextBuffer()
	b.SetText("hello")
	mustText(t, b, "hello")
	mustCursor(t, b, 0)

	b.SetText("hello world")
	b.SetCursor(5)
	b.SetText("hi")
	mustText(t, b, "hi")
	mustCursor(t, b, 2)
}

func TestTextBufferSetCursor(t *testing.T) {
	b := NewTextBuffer("hello")
	b.SetCursor(3)
	mustCursor(t, b, 3)
	b.SetCursor(-5)
	mustCursor(t, b, 0)
	b.SetCursor(10)
	mustCursor(t, b, 5)
}

func TestTextBufferInsertText(t *testing.T) {
	b := NewTextBuffer("hello")
	b.SetCursor(2)
	b.InsertText("XX")
	mustText(t, b, "heXXllo")
	mustCursor(t, b, 4)

	b = NewTextBuffer("world")
	b.SetCursor(0)
	b.InsertText("hello ")
	mustText(t, b, "hello world")
	mustCursor(t, b, 6)

	b = NewTextBuffer("hello")
	b.SetCursor(5)
	b.InsertText(" world")
	mustText(t, b, "hello world")
	mustCursor(t, b, 11)
}

func TestTextBufferDeleteCharAt(t *testing.T) {
	b := NewTextBuffer("hello")
	b.SetCursor(3)
	b.DeleteCharAt(2)
	mustText(t, b, "helo")
	mustCursor(t, b, 2)

	b = NewTextBuffer("hello")
	b.SetCursor(3)
	b.DeleteCharAt(1)
	mustText(t, b, "hllo")
	mustCursor(t, b, 2)

	b = NewTextBuffer("hello")
	b.SetCursor(3)
	b.DeleteCharAt(10)
	mustText(t, b, "hello")
	mustCursor(t, b, 3)

	b.DeleteCharAt(-1)
	mustText(t, b, "hello")
	mustCursor(t, b, 3)
}

func TestTextBufferDeleteBackwardForward(t *testing.T) {
	b := NewTextBuffer("hello")
	b.SetCursor(3)
	b.DeleteBackward()
	mustText(t, b, "helo")
	mustCursor(t, b, 2)

	b = NewTextBuffer("hello")
	b.SetCursor(0)
	b.DeleteBackward()
	mustText(t, b, "hello")
	mustCursor(t, b, 0)

	b = NewTextBuffer("hello")
	b.SetCursor(2)
	b.DeleteForward()
	mustText(t, b, "helo")
	mustCursor(t, b, 2)

	b.SetCursor(5)
	b.DeleteForward()
	mustText(t, b, "helo")
	mustCursor(t, b, 4)
}

func TestTextBufferWordMovement(t *testing.T) {
	b := NewTextBuffer("hello world test")
	b.SetCursor(8)
	b.MoveWordLeft()
	mustCursor(t, b, 6)

	b.SetCursor(6)
	b.MoveWordLeft()
	mustCursor(t, b, 0)

	b.SetCursor(11)
	b.MoveWordLeft()
	mustCursor(t, b, 6)

	b.SetCursor(0)
	b.MoveWordLeft()
	mustCursor(t, b, 0)

	b.SetCursor(2)
	b.MoveWordRight()
	mustCursor(t, b, 5)

	b.SetCursor(5)
	b.MoveWordRight()
	mustCursor(t, b, 11)

	b.SetCursor(16)
	b.MoveWordRight()
	mustCursor(t, b, 16)
}

func TestTextBufferDeleteWord(t *testing.T) {
	b := NewTextBuffer("hello world test")
	b.SetCursor(8)
	b.DeleteWordBackward()
	mustText(t, b, "hello rld test")
	mustCursor(t, b, 6)

	b = NewTextBuffer("hello world test")
	b.SetCursor(6)
	b.DeleteWordBackward()
	mustText(t, b, "world test")
	mustCursor(t, b, 0)

	b = NewTextBuffer("hello world test")
	b.SetCursor(2)
	b.DeleteWordForward()
	mustText(t, b, "he world test")
	mustCursor(t, b, 2)

	b = NewTextBuffer("hello world test")
	b.SetCursor(5)
	b.DeleteWordForward()
	mustText(t, b, "hello test")
	mustCursor(t, b, 5)
}

func TestTextBufferMovement(t *testing.T) {
	b := NewTextBuffer("hello")
	b.SetCursor(2)
	b.MoveToStart()
	mustCursor(t, b, 0)
	b.SetCursor(2)
	b.MoveToEnd()
	mustCursor(t, b, 5)
	b.SetCursor(2)
	b.MoveLeft()
	mustCursor(t, b, 1)
	b.SetCursor(0)
	b.MoveLeft()
	mustCursor(t, b, 0)
	b.SetCursor(2)
	b.MoveRight()
	mustCursor(t, b, 3)
	b.SetCursor(5)
	b.MoveRight()
	mustCursor(t, b, 5)
}

func TestTextBufferClear(t *testing.T) {
	b := NewTextBuffer("hello world")
	b.SetCursor(5)
	b.Clear()
	mustText(t, b, "")
	mustCursor(t, b, 0)

	longText := strings.Repeat("a", COLLAPSE_SIZE+1)
	b.HandleInput(longText, TextBufferKey{})
	b.FlushPendingInput()
	mustText(t, b, "[Pasted Text #1 · 501 chars]")
	b.Clear()
	mustText(t, b, "")
	mustCursor(t, b, 0)
}

func TestTextBufferPasteCollapse(t *testing.T) {
	t.Run("short content stays", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("hello world", TextBufferKey{})
		mustText(t, b, "hello world")
	})

	t.Run("long content collapses", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput(strings.Repeat("a", COLLAPSE_SIZE+1), TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, "[Pasted Text #1 · 501 chars]")
	})

	t.Run("line count in placeholder", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("line1\nline2\nline3\n"+strings.Repeat("a", COLLAPSE_SIZE), TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, "[Pasted Text #1 · 4 lines]")
	})

	t.Run("eight rows collapse", func(t *testing.T) {
		rows := make([]string, 8)
		for i := range rows {
			rows[i] = fmt.Sprintf("row %d", i)
		}
		eight := strings.Join(rows, "\n")
		b := NewTextBuffer()
		b.HandleInput(eight, TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, "[Pasted Text #1 · 8 lines]")
		b.ExpandAllPasteBlocks()
		mustText(t, b, eight)
	})

	t.Run("seven rows stay", func(t *testing.T) {
		rows := make([]string, 7)
		for i := range rows {
			rows[i] = fmt.Sprintf("row %d", i)
		}
		seven := strings.Join(rows, "\n")
		b := NewTextBuffer()
		b.HandleInput(seven, TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, seven)
	})

	t.Run("one line at char gate", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput(strings.Repeat("a", 500), TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, "[Pasted Text #1 · 500 chars]")
	})

	t.Run("499 chars stay", func(t *testing.T) {
		b := NewTextBuffer()
		line := strings.Repeat("a", 499)
		b.HandleInput(line, TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, line)
	})
}

func TestTextBufferPasteExpansion(t *testing.T) {
	longText := "content " + strings.Repeat("a", COLLAPSE_SIZE)
	b := NewTextBuffer()
	b.HandleInput(longText, TextBufferKey{})
	b.FlushPendingInput()
	mustText(t, b, "[Pasted Text #1 · 508 chars]")
	b.ExpandAllPasteBlocks()
	mustText(t, b, longText)

	b = NewTextBuffer()
	text1 := strings.Repeat("a", COLLAPSE_SIZE+1)
	text2 := strings.Repeat("b", COLLAPSE_SIZE+1)
	b.HandleInput(text1, TextBufferKey{})
	b.FlushPendingInput()
	b.InsertText(" ")
	b.HandleInput(text2, TextBufferKey{})
	b.FlushPendingInput()
	mustText(t, b, "[Pasted Text #1 · 501 chars] [Pasted Text #2 · 501 chars]")

	b = NewTextBuffer()
	mixed := "line1\r\nline2\rline3\n" + strings.Repeat("a", COLLAPSE_SIZE)
	b.HandleInput(mixed, TextBufferKey{})
	b.FlushPendingInput()
	b.ExpandAllPasteBlocks()
	mustText(t, b, "line1\nline2\nline3\n"+strings.Repeat("a", COLLAPSE_SIZE))

	b = NewTextBuffer()
	b.HandleInput(strings.Repeat("a", COLLAPSE_SIZE+1), TextBufferKey{})
	b.FlushPendingInput()
	b.ExpandAllPasteBlocks()
	b.ExpandAllPasteBlocks()
	mustText(t, b, strings.Repeat("a", COLLAPSE_SIZE+1))
}

func TestTextBufferRapidInput(t *testing.T) {
	rapidText := strings.Repeat("x", RAPIDInputThreshold+1)
	b := NewTextBuffer()
	b.HandleInput(rapidText, TextBufferKey{})
	mustText(t, b, "")
	if !b.IsInRapidInputMode() {
		t.Fatal("expected rapid input mode")
	}
	b.FlushPendingInput()
	mustText(t, b, rapidText)

	chunk1 := strings.Repeat("a", 200)
	chunk2 := strings.Repeat("b", 700)
	b = NewTextBuffer()
	b.HandleInput(chunk1, TextBufferKey{})
	b.HandleInput(chunk2, TextBufferKey{})
	b.FlushPendingInput()
	mustText(t, b, "[Pasted Text #1 · 900 chars]")
	b.ExpandAllPasteBlocks()
	mustText(t, b, chunk1+chunk2)

	small := strings.Repeat("x", 60)
	large := strings.Repeat("y", 800)
	b = NewTextBuffer()
	b.HandleInput(small, TextBufferKey{})
	mustText(t, b, "")
	b.HandleInput(large, TextBufferKey{})
	b.FlushPendingInput()
	mustText(t, b, "[Pasted Text #1 · 860 chars]")
	b.ExpandAllPasteBlocks()
	mustText(t, b, small+large)
}

func TestTextBufferBracketedPaste(t *testing.T) {
	t.Run("bracketed paste collapses", func(t *testing.T) {
		content := "function test() { return 'hello'; }" + strings.Repeat("x", 800)
		b := NewTextBuffer()
		b.HandleInput("\u001b[200~", TextBufferKey{})
		if !b.IsInPasteMode() {
			t.Fatal("expected paste mode")
		}
		mustText(t, b, "")
		b.HandleInput(content, TextBufferKey{})
		mustText(t, b, "")
		b.HandleInput("\u001b[201~", TextBufferKey{})
		if b.IsInPasteMode() {
			t.Fatal("expected paste mode to end")
		}
		mustText(t, b, "[Pasted Text #1 · 835 chars]")
		b.ExpandAllPasteBlocks()
		mustText(t, b, content)
	})

	t.Run("short bracketed content stays", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("\u001b[200~", TextBufferKey{})
		b.HandleInput("Hello world!", TextBufferKey{})
		b.HandleInput("\u001b[201~", TextBufferKey{})
		mustText(t, b, "Hello world!")
	})

	t.Run("bracketed paste wins over rapid input", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("\u001b[200~", TextBufferKey{})
		b.HandleInput(strings.Repeat("x", 1000), TextBufferKey{})
		if !b.IsInPasteMode() || b.IsInRapidInputMode() {
			t.Fatal("expected paste mode only")
		}
		b.HandleInput("\u001b[201~", TextBufferKey{})
		mustText(t, b, "[Pasted Text #1 · 1000 chars]")
	})

	t.Run("esc-stripped markers", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~", TextBufferKey{})
		if !b.IsInPasteMode() {
			t.Fatal("expected paste mode")
		}
		b.HandleInput("Hello world!", TextBufferKey{})
		mustText(t, b, "")
		b.HandleInput("[201~", TextBufferKey{})
		if b.IsInPasteMode() {
			t.Fatal("expected paste mode ended")
		}
		mustText(t, b, "Hello world!")
	})

	t.Run("glued start marker", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~abc", TextBufferKey{})
		if !b.IsInPasteMode() {
			t.Fatal("expected paste mode")
		}
		mustText(t, b, "")
		b.HandleInput("[201~", TextBufferKey{})
		mustText(t, b, "abc")
	})

	t.Run("text glued to end marker", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~", TextBufferKey{})
		b.HandleInput("abc", TextBufferKey{})
		b.HandleInput("[201~def", TextBufferKey{})
		if b.IsInPasteMode() {
			t.Fatal("expected paste mode ended")
		}
		mustText(t, b, "abcdef")
	})

	t.Run("CJK glued around end marker", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~", TextBufferKey{})
		b.HandleInput("你[201~好", TextBufferKey{})
		if b.IsInPasteMode() {
			t.Fatal("expected paste mode ended")
		}
		mustText(t, b, "你好")
	})

	t.Run("IME commit echoes at once", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~你好", TextBufferKey{})
		mustText(t, b, "你好")
		if !b.IsInPasteMode() {
			t.Fatal("expected paste mode still open")
		}
		waitPasteFlushed(t, b, false)
		mustText(t, b, "你好")
	})

	t.Run("start marker re-enters paste mode without dropping payload", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~ab", TextBufferKey{})
		b.HandleInput("[200~cd", TextBufferKey{})
		mustText(t, b, "ab")
		waitPasteFlushed(t, b, false)
		mustText(t, b, "abcd")
	})

	t.Run("single key typing while stranded", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~", TextBufferKey{})
		b.HandleInput("/", TextBufferKey{})
		mustText(t, b, "/")
		b.HandleInput("h", TextBufferKey{})
		b.HandleInput("e", TextBufferKey{})
		mustText(t, b, "/he")
		if !b.IsInPasteMode() {
			t.Fatal("expected paste mode")
		}
		waitPasteFlushed(t, b, false)
		mustText(t, b, "/he")
	})

	t.Run("silence flush notifies state change", func(t *testing.T) {
		var calls atomic.Int32
		b := NewTextBuffer()
		b.SetStateChangeCallback(func() { calls.Add(1) })
		b.HandleInput("[200~", TextBufferKey{})
		b.HandleInput("abc", TextBufferKey{})
		mustText(t, b, "")
		if calls.Load() != 0 {
			t.Fatal("callback fired early")
		}
		waitPasteFlushed(t, b, false)
		mustText(t, b, "abc")
		if calls.Load() == 0 {
			t.Fatal("expected state change callback")
		}
	})

	t.Run("flushPasteMode before submit", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~", TextBufferKey{})
		b.HandleInput("hello", TextBufferKey{})
		mustText(t, b, "")
		if !b.FlushPasteMode() {
			t.Fatal("expected flush")
		}
		if b.IsInPasteMode() {
			t.Fatal("expected paste mode ended")
		}
		mustText(t, b, "hello")
	})

	t.Run("silence flush when end marker never arrives", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~", TextBufferKey{})
		b.HandleInput("abc", TextBufferKey{})
		mustText(t, b, "")
		waitPasteFlushed(t, b, false)
		mustText(t, b, "abc")
		b.HandleInput("[201~", TextBufferKey{})
		mustText(t, b, "abc")
	})

	t.Run("keeps buffering within the silence window", func(t *testing.T) {
		b := NewTextBuffer()
		b.HandleInput("[200~", TextBufferKey{})
		b.HandleInput("ab", TextBufferKey{})
		time.Sleep(150 * time.Millisecond)
		b.HandleInput("cd", TextBufferKey{})
		time.Sleep(100 * time.Millisecond)
		mustText(t, b, "")
		b.HandleInput("[201~", TextBufferKey{})
		mustText(t, b, "abcd")
	})
}

func TestTextBufferTimingBehavior(t *testing.T) {
	t.Run("combines chunks within 200ms window", func(t *testing.T) {
		chunk1 := strings.Repeat("x", 100)
		chunk2 := strings.Repeat("y", 800)
		b := NewTextBuffer()
		b.HandleInput(chunk1, TextBufferKey{})
		time.Sleep(100 * time.Millisecond)
		b.HandleInput(chunk2, TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, "[Pasted Text #1 · 900 chars]")
		b.ExpandAllPasteBlocks()
		mustText(t, b, chunk1+chunk2)
	})

	t.Run("finalizes buffered content after timeout", func(t *testing.T) {
		chunk := strings.Repeat("x", 100)
		b := NewTextBuffer()
		b.HandleInput(chunk, TextBufferKey{})
		mustText(t, b, "")
		time.Sleep(300 * time.Millisecond)
		mustText(t, b, chunk)
	})

	t.Run("separate sessions when timing window expires", func(t *testing.T) {
		chunk1 := strings.Repeat("a", 60)
		chunk2 := strings.Repeat("b", 900)
		b := NewTextBuffer()
		b.HandleInput(chunk1, TextBufferKey{})
		time.Sleep(300 * time.Millisecond)
		mustText(t, b, chunk1)
		b.HandleInput(chunk2, TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, chunk1+"[Pasted Text #1 · 900 chars]")
	})
}

func TestTextBufferRegressions(t *testing.T) {
	t.Run("typing during paste accumulation", func(t *testing.T) {
		large := strings.Repeat("x", 100)
		b := NewTextBuffer()
		b.HandleInput(large, TextBufferKey{})
		b.HandleInput("abc", TextBufferKey{})
		mustText(t, b, "")
		b.FlushPendingInput()
		mustText(t, b, large+"abc")
	})

	t.Run("typing after paste accumulation delay", func(t *testing.T) {
		large := strings.Repeat("x", 100)
		b := NewTextBuffer()
		b.HandleInput(large, TextBufferKey{})
		time.Sleep(60 * time.Millisecond)
		b.HandleInput("a", TextBufferKey{})
		mustText(t, b, "a")
		b.FlushPendingInput()
		mustText(t, b, "a"+large)
	})

	t.Run("preserve all chunks when expanding", func(t *testing.T) {
		chunks := []string{strings.Repeat("a", 1000), strings.Repeat("b", 1000), strings.Repeat("c", 1000)}
		b := NewTextBuffer()
		for _, chunk := range chunks {
			b.HandleInput(chunk, TextBufferKey{})
		}
		b.FlushPendingInput()
		mustText(t, b, "[Pasted Text #1 · 3000 chars]")
		b.ExpandAllPasteBlocks()
		mustText(t, b, strings.Join(chunks, ""))
	})

	t.Run("complete paste-to-submit workflow", func(t *testing.T) {
		pasted := `console.log("test");` + strings.Repeat("x", 800)
		b := NewTextBuffer()
		b.HandleInput(pasted, TextBufferKey{})
		b.FlushPendingInput()
		mustText(t, b, "[Pasted Text #1 · 820 chars]")
		b.ExpandAllPasteBlocks()
		mustText(t, b, pasted)
		b.Clear()
		mustText(t, b, "")
	})
}

func TestTextBufferHandleInput(t *testing.T) {
	newBuf := func() *TextBuffer {
		b := NewTextBuffer("hello")
		b.SetCursor(2)
		return b
	}

	b := newBuf()
	if !b.HandleInput("X", TextBufferKey{}) {
		t.Fatal("expected handled")
	}
	mustText(t, b, "heXllo")
	mustCursor(t, b, 3)

	b = newBuf()
	if !b.HandleInput("XYZ", TextBufferKey{}) {
		t.Fatal("expected handled")
	}
	mustText(t, b, "heXYZllo")
	mustCursor(t, b, 5)

	b = newBuf()
	if !b.HandleInput("a", TextBufferKey{Ctrl: true}) {
		t.Fatal("expected handled")
	}
	mustCursor(t, b, 0)

	b = newBuf()
	b.HandleInput("e", TextBufferKey{Ctrl: true})
	mustCursor(t, b, 5)

	b = newBuf()
	b.HandleInput("u", TextBufferKey{Ctrl: true})
	mustText(t, b, "llo")
	mustCursor(t, b, 0)

	b = newBuf()
	b.HandleInput("k", TextBufferKey{Ctrl: true})
	mustText(t, b, "he")
	mustCursor(t, b, 2)

	text := "first line\nsecond line\nthird"
	b = NewTextBuffer(text)
	b.SetCursor(strings.Index(text, "second line") + len("second line"))
	b.HandleInput("u", TextBufferKey{Ctrl: true})
	mustText(t, b, "first line\n\nthird")
	mustCursor(t, b, len("first line\n"))

	b = NewTextBuffer(text)
	b.SetCursor(strings.Index(text, "second line"))
	b.HandleInput("k", TextBufferKey{Ctrl: true})
	mustText(t, b, "first line\n\nthird")
	mustCursor(t, b, strings.Index(text, "second line"))

	b = newBuf()
	if !b.HandleInput("", TextBufferKey{LeftArrow: true}) {
		t.Fatal("expected handled")
	}
	mustCursor(t, b, 1)
	b.HandleInput("", TextBufferKey{RightArrow: true})
	mustCursor(t, b, 2)

	b = newBuf()
	if !b.HandleInput("", TextBufferKey{Delete: true}) {
		t.Fatal("expected handled")
	}
	mustText(t, b, "hllo")
	mustCursor(t, b, 1)

	b = newBuf()
	if !b.HandleInput("", TextBufferKey{Backspace: true}) {
		t.Fatal("expected handled")
	}
	mustText(t, b, "hllo")
	mustCursor(t, b, 1)

	b = newBuf()
	if !b.HandleInput("", TextBufferKey{Meta: true, LeftArrow: true}) {
		t.Fatal("expected handled")
	}
	mustCursor(t, b, 0)

	lineText := "first line\nsecond line\nthird line"
	b = NewTextBuffer(lineText)
	b.SetCursor(strings.Index(lineText, "second line") + len("second line"))
	b.HandleInput("", TextBufferKey{Meta: true, Backspace: true})
	mustText(t, b, "first line\n\nthird line")
	mustCursor(t, b, len("first line\n"))

	b = NewTextBuffer(lineText)
	pos := strings.Index(lineText, "second line")
	b.SetCursor(pos)
	b.HandleInput("", TextBufferKey{Meta: true, Delete: true})
	mustText(t, b, "first line\n\nthird line")
	mustCursor(t, b, pos)

	b = newBuf()
	if !b.HandleInput("\u001b\u007f", TextBufferKey{}) {
		t.Fatal("expected handled")
	}
	mustText(t, b, "llo")
	mustCursor(t, b, 0)

	b = newBuf()
	if b.HandleInput("", TextBufferKey{Ctrl: true}) {
		t.Fatal("expected unhandled")
	}
}

func TestTextBufferRenderWithCursor(t *testing.T) {
	b := NewTextBuffer("hello")
	b.SetCursor(2)
	if got := b.RenderWithCursor(); got.Text != "hello" || got.CursorPosition != 2 {
		t.Fatalf("got %+v", got)
	}
	empty := NewTextBuffer()
	if got := empty.RenderWithCursor("Enter text..."); got.Text != "Enter text..." || got.CursorPosition != 0 {
		t.Fatalf("got %+v", got)
	}
	if got := b.RenderWithCursor("Enter text..."); got.Text != "hello" || got.CursorPosition != 2 {
		t.Fatalf("got %+v", got)
	}
}
