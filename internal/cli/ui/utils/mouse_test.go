// 终端鼠标序列解析测试。
// 来源：extensions/cli/src/ui/utils/mouse.test.ts
package utils

import (
	"reflect"
	"strings"
	"testing"
)

func mouseClick(col, row int) string {
	return "\x1b[<0;" + itoa(col) + ";" + itoa(row) + "M"
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}

func TestTerminalMouseParsing(t *testing.T) {
	t.Run("recognises the reports Ink would otherwise type into the prompt", func(t *testing.T) {
		if !IsTerminalMouseSequence("[<64;10;10M") {
			t.Fatal("[<64;10;10M should match")
		}
		if !IsTerminalMouseSequence("[<0;1;2m") {
			t.Fatal("[<0;1;2m should match")
		}
		if IsTerminalMouseSequence("hello") {
			t.Fatal("hello should not match")
		}
		if IsTerminalMouseSequence("[tag]") {
			t.Fatal("[tag] should not match")
		}
	})

	t.Run("parses presses, releases and wheel events", func(t *testing.T) {
		press := ParseSgrMouseEvent(mouseClick(12, 5))
		if press == nil || press.Event == nil {
			t.Fatal("click should parse")
		}
		if press.Event.Name != MouseLeftPress || press.Event.Col != 12 || press.Event.Row != 5 {
			t.Fatalf("got %+v", press.Event)
		}
		if got := ParseSgrMouseEvent("\x1b[<0;3;4m").Event.Name; got != MouseLeftRelease {
			t.Fatalf("release name = %s", got)
		}
		if got := ParseSgrMouseEvent("\x1b[<64;3;4M").Event.Name; got != MouseScrollUp {
			t.Fatalf("wheel up name = %s", got)
		}
		if got := ParseSgrMouseEvent("\x1b[<65;3;4M").Event.Name; got != MouseScrollDown {
			t.Fatalf("wheel down name = %s", got)
		}
	})

	t.Run("reports the held button while the pointer moves", func(t *testing.T) {
		// 按住按钮 0（code 32）是左键拖拽，33 中键，34 右键，35 无按钮。
		cases := map[string]MouseEventName{
			"\x1b[<32;10;4M": MouseLeftDrag,
			"\x1b[<33;10;4M": MouseMiddleDrag,
			"\x1b[<34;10;4M": MouseRightDrag,
			"\x1b[<35;10;4M": MouseMove,
		}
		for seq, want := range cases {
			if got := ParseSgrMouseEvent(seq).Event.Name; got != want {
				t.Fatalf("%q name = %s, want %s", seq, got, want)
			}
		}
	})

	t.Run("asks for motion reports while a button is held", func(t *testing.T) {
		if !strings.Contains(MouseEnable, "\x1b[?1002h") {
			t.Fatal("MOUSE_ENABLE should contain 1002h")
		}
		if !strings.Contains(MouseDisable, "\x1b[?1002l") {
			t.Fatal("MOUSE_DISABLE should contain 1002l")
		}
		// 点击上报与 SGR 坐标形式都要保持打开。
		if !strings.Contains(MouseEnable, "\x1b[?1000h") {
			t.Fatal("MOUSE_ENABLE should contain 1000h")
		}
		if !strings.Contains(MouseEnable, "\x1b[?1006h") {
			t.Fatal("MOUSE_ENABLE should contain 1006h")
		}
	})

	t.Run("keeps a drag burst in order", func(t *testing.T) {
		events, _ := DrainMouseEvents("\x1b[<0;5;2M\x1b[<32;5;3M\x1b[<32;6;4M\x1b[<0;6;4m")
		got := []MouseEventName{events[0].Name, events[1].Name, events[2].Name, events[3].Name}
		want := []MouseEventName{MouseLeftPress, MouseLeftDrag, MouseLeftDrag, MouseLeftRelease}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("waits for the rest of a split sequence", func(t *testing.T) {
		if !IsIncompleteMouseSequence("\x1b[<0;12") {
			t.Fatal("split sequence should be incomplete")
		}
		if ParseSgrMouseEvent("\x1b[<0;12") != nil {
			t.Fatal("split sequence must not parse")
		}
		if !IsIncompleteMouseSequence("\x1b") {
			t.Fatal("lone ESC should be incomplete")
		}
		if IsIncompleteMouseSequence("a") {
			t.Fatal("plain text is not incomplete")
		}
	})

	t.Run("drains every complete event and keeps the tail", func(t *testing.T) {
		events, rest := DrainMouseEvents(mouseClick(2, 3) + "\x1b[<64;4;5M\x1b[<0;6")
		got := []MouseEventName{events[0].Name, events[1].Name}
		want := []MouseEventName{MouseLeftPress, MouseScrollUp}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("events = %v, want %v", got, want)
		}
		if rest != "\x1b[<0;6" {
			t.Fatalf("rest = %q", rest)
		}
	})

	t.Run("reports terminal focus changes on the same channel", func(t *testing.T) {
		if !strings.Contains(MouseEnable, "\x1b[?1004h") {
			t.Fatal("MOUSE_ENABLE should contain 1004h")
		}
		if !strings.Contains(MouseDisable, "\x1b[?1004l") {
			t.Fatal("MOUSE_DISABLE should contain 1004l")
		}
		events, _ := DrainMouseEvents("\x1b[O\x1b[I\x1b[<0;1;1M")
		got := []MouseEventName{events[0].Name, events[1].Name, events[2].Name}
		want := []MouseEventName{MouseFocusOut, MouseFocusIn, MouseLeftPress}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("events = %v, want %v", got, want)
		}
	})

	t.Run("discards garbage without wedging the parser", func(t *testing.T) {
		events, _ := DrainMouseEvents("xyz" + mouseClick(1, 1))
		if len(events) != 1 {
			t.Fatalf("len(events) = %d, want 1", len(events))
		}
	})

	t.Run("maps the hint to the dock's first row only", func(t *testing.T) {
		// 30 行终端、7 行 dock：提示在第 24 行（1 起始）。
		if !IsJumpHintClick(MouseEvent{Name: MouseLeftPress, Col: 1, Row: 24}, 30, 7) {
			t.Fatal("row 24 should hit the hint")
		}
		if IsJumpHintClick(MouseEvent{Name: MouseLeftPress, Col: 1, Row: 23}, 30, 7) {
			t.Fatal("row 23 should miss the hint")
		}
		if IsJumpHintClick(MouseEvent{Name: MouseLeftPress, Col: 1, Row: 1}, 30, 0) {
			t.Fatal("zero-height dock has no hint")
		}
	})
}
