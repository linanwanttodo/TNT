// 流式差异工具测试（翻译自 core/diff/util.vitest.ts）。
//
// 来源：core/diff/util.vitest.ts
package diff

import (
	"fmt"
	"iter"
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func collectStrings(seq iter.Seq[string]) []string {
	var out []string
	for line := range seq {
		out = append(out, line)
	}
	return out
}

func TestMatchLine(t *testing.T) {
	// TS 原文件里 describe.skip("matchLine")，这里保持 skip 并注明原因。
	t.Skip("TS 侧 describe.skip(\"matchLine\")，保持同样跳过")
}

func TestStreamLines(t *testing.T) {
	toAnySeq := func(values ...any) iter.Seq[any] {
		return func(yield func(any) bool) {
			for _, value := range values {
				if !yield(value) {
					return
				}
			}
		}
	}

	t.Run("should split chunks into lines correctly", func(t *testing.T) {
		got := collectStrings(StreamLines(toAnySeq("line1\nline", "2\nline3\n", "line4"), false))
		want := []string{"line1", "line2", "line3", "line4"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("should handle ChatMessage chunks", func(t *testing.T) {
		mk := func(content string) core.ChatMessage {
			return core.ChatMessage{Role: "assistant", Content: content}
		}
		got := collectStrings(StreamLines(toAnySeq(
			mk("line1\nline"),
			mk("2\nline3\n"),
			mk("line4"),
		), false))
		want := []string{"line1", "line2", "line3", "line4"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("should log lines if log parameter is true", func(t *testing.T) {
		var logged []string
		oldLogf := StreamLinesLogf
		StreamLinesLogf = func(format string, args ...any) {
			logged = append(append(logged, format), formatArgs(args))
		}
		defer func() { StreamLinesLogf = oldLogf }()

		got := collectStrings(StreamLines(toAnySeq("line1\nline2\n", "line3"), true))
		want := []string{"line1", "line2", "line3"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		if len(logged) == 0 || !strings.Contains(logged[0], "Streamed lines:") {
			t.Fatalf("missing log, got %v", logged)
		}
	})
}

func formatArgs(args []any) string {
	parts := make([]string, 0, len(args))
	for _, a := range args {
		parts = append(parts, fmt.Sprint(a))
	}
	return strings.Join(parts, " ")
}

func TestGenerateLines(t *testing.T) {
	lines := []string{"line1", "line2", "line3"}
	got := collectStrings(GenerateLines(lines))
	if !reflect.DeepEqual(got, lines) {
		t.Fatalf("got %v, want %v", got, lines)
	}
}
