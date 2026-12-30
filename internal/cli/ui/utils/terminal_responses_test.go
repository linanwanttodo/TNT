// 终端回复过滤测试。
// 来源：extensions/cli/src/ui/utils/terminalResponses.test.ts
package utils

import (
	"reflect"
	"testing"
)

func textPtr(value string) *string { return &value }

func TestIsTerminalResponseSequence(t *testing.T) {
	t.Run("matches the exact VTE OSC 11 answer with an ST terminator", func(t *testing.T) {
		if !IsTerminalResponseSequence("]11;rgb:0000/0000/0000\\") {
			t.Fatal("VTE OSC 11 answer should match")
		}
	})

	t.Run("matches BEL-terminated and other OSC colour answers", func(t *testing.T) {
		for _, input := range []string{
			"]11;rgb:ffff/ffff/ffff\x07",
			"]10;rgb:1e1e/1e1e/1e1e\\",
			"]4;0;rgb:0000/0000/0000\\",
		} {
			if !IsTerminalResponseSequence(input) {
				t.Fatalf("%q should match", input)
			}
		}
	})

	t.Run("matches DCS replies", func(t *testing.T) {
		for _, input := range []string{"P1$r0m\\", "P>|XTerm(370)\\"} {
			if !IsTerminalResponseSequence(input) {
				t.Fatalf("%q should match", input)
			}
		}
	})

	t.Run("leaves ordinary composer text alone", func(t *testing.T) {
		for _, input := range []string{"/command", "abc", "]", "[200~", "[201~", "P"} {
			if IsTerminalResponseSequence(input) {
				t.Fatalf("%q should not match", input)
			}
		}
	})
}

func TestBracketedPasteMarker(t *testing.T) {
	t.Run("recognizes both the raw and ESC-stripped marker forms", func(t *testing.T) {
		cases := map[string]string{
			"\x1b[200~": "start",
			"[200~":     "start",
			"\x1b[201~": "end",
			"[201~":     "end",
		}
		for input, want := range cases {
			if got := BracketedPasteMarker(input); got != want {
				t.Fatalf("BracketedPasteMarker(%q) = %q, want %q", input, got, want)
			}
		}
	})

	t.Run("ignores text that merely looks similar", func(t *testing.T) {
		for _, input := range []string{"[200", "200~", "abc"} {
			if got := BracketedPasteMarker(input); got != "" {
				t.Fatalf("BracketedPasteMarker(%q) = %q, want empty", input, got)
			}
		}
	})
}

func TestTerminalResponseFilter(t *testing.T) {
	t.Run("swallows an OSC 11 reply split at each ESC", func(t *testing.T) {
		filter := NewTerminalResponseFilter()

		if got := filter.Consume("]").Kind; got != FilteredKindHold {
			t.Fatalf("prefix kind = %s, want hold", got)
		}
		got := filter.Consume("11;rgb:0000/0000/0000\\")
		want := FilteredInput{Kind: FilteredKindDrop}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
		if held := filter.FlushHeld(); held != "" {
			t.Fatalf("flushHeld = %q, want empty", held)
		}
	})

	t.Run("swallows a BEL-terminated reply", func(t *testing.T) {
		filter := NewTerminalResponseFilter()

		if got := filter.Consume("]").Kind; got != FilteredKindHold {
			t.Fatalf("prefix kind = %s, want hold", got)
		}
		if got := filter.Consume("11;rgb:ffff/ffff/ffff\x07").Kind; got != FilteredKindDrop {
			t.Fatalf("payload kind = %s, want drop", got)
		}
	})

	t.Run("swallows a DCS reply split at each ESC", func(t *testing.T) {
		filter := NewTerminalResponseFilter()

		if got := filter.Consume("P").Kind; got != FilteredKindHold {
			t.Fatalf("prefix kind = %s, want hold", got)
		}
		got := filter.Consume("1$r0m\\")
		want := FilteredInput{Kind: FilteredKindDrop}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("returns a held prefix when the next event is not a reply", func(t *testing.T) {
		filter := NewTerminalResponseFilter()

		if got := filter.Consume("]").Kind; got != FilteredKindHold {
			t.Fatalf("prefix kind = %s, want hold", got)
		}
		got := filter.Consume("abc")
		want := FilteredInput{Kind: FilteredKindText, Flush: "]", Text: textPtr("abc")}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("passes ordinary text through", func(t *testing.T) {
		filter := NewTerminalResponseFilter()

		want := FilteredInput{Kind: FilteredKindText}
		if got := filter.Consume("/command"); !reflect.DeepEqual(got, want) {
			t.Fatalf("/command got %+v", got)
		}
		if got := filter.Consume("abc"); !reflect.DeepEqual(got, want) {
			t.Fatalf("abc got %+v", got)
		}
	})

	t.Run("resumes typing when a reply never terminates", func(t *testing.T) {
		// 终止符永远不来的回复过去会一直丢弃后续事件：输入框接受按键却什么都不显示，
		// 看起来像卡死。保留窗口过期后必须放手。
		filter := NewTerminalResponseFilter(500)
		started := int64(1_000)

		if got := filter.Consume("]", started).Kind; got != FilteredKindHold {
			t.Fatalf("prefix kind = %s, want hold", got)
		}
		want := FilteredInput{Kind: FilteredKindDrop}
		if got := filter.Consume("11;rgb:0000/0000/0000\\", started+10); !reflect.DeepEqual(got, want) {
			t.Fatalf("payload got %+v", got)
		}
		if got := filter.Consume("hello", started+2_000); !reflect.DeepEqual(got, FilteredInput{Kind: FilteredKindText}) {
			t.Fatalf("after expiry got %+v", got)
		}
	})

	t.Run("flushes a held prefix once the hold expires", func(t *testing.T) {
		filter := NewTerminalResponseFilter(500)

		if got := filter.Consume("]", 1_000).Kind; got != FilteredKindHold {
			t.Fatalf("prefix kind = %s, want hold", got)
		}
		got := filter.Consume("abc", 5_000)
		want := FilteredInput{Kind: FilteredKindText, Flush: "]", Text: textPtr("abc")}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}
