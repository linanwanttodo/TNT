// --format agent 输出整理测试：去 ANSI、JSON 压单行且保留全部字段、长内容不截断。
package commands

import (
	"strings"
	"testing"
)

func TestFormatAgentResponse(t *testing.T) {
	t.Run("strips ANSI escape sequences", func(t *testing.T) {
		got := formatAgentResponse("\x1b[31mred\x1b[0m text")
		if got != "red text" {
			t.Fatalf("formatAgentResponse = %q, want plain text", got)
		}
		if strings.Contains(got, "\x1b") {
			t.Fatalf("output still contains ANSI: %q", got)
		}
	})

	t.Run("compacts JSON while keeping every field", func(t *testing.T) {
		input := "{\n  \"b\": 1,\n  \"a\": [1, 2],\n  \"nested\": {\"flag\": true}\n}"
		got := formatAgentResponse(input)
		want := `{"a":[1,2],"b":1,"nested":{"flag":true}}`
		if got != want {
			t.Fatalf("formatAgentResponse = %q, want %q", got, want)
		}
	})

	t.Run("does not truncate long output", func(t *testing.T) {
		long := strings.Repeat("0123456789", 5000)
		if got := formatAgentResponse(long + "\n"); got != long {
			t.Fatalf("long output was changed: len=%d, want %d", len(got), len(long))
		}
	})

	t.Run("keeps plain multi-line text intact", func(t *testing.T) {
		input := "line one\nline two\n\nline four\n"
		if got := formatAgentResponse(input); got != "line one\nline two\n\nline four" {
			t.Fatalf("formatAgentResponse = %q", got)
		}
	})
}
