// prompt 合并测试，对照 extensions/cli/src/utils/promptProcessor.test.ts。
//
// 来源：extensions/cli/src/utils/promptProcessor.test.ts
package utils

import (
	"errors"
	"strings"
	"testing"
)

// 替换解析函数与日志钩子，测试结束后恢复。
func stubPromptProcessor(t *testing.T, process func(string) (string, error)) *[]string {
	t.Helper()
	prevProcess, prevWarn := processRuleFn, warnLog
	warnings := []string{}
	processRuleFn = process
	warnLog = func(msg string) { warnings = append(warnings, msg) }
	t.Cleanup(func() {
		processRuleFn, warnLog = prevProcess, prevWarn
	})
	return &warnings
}

func TestProcessAndCombinePrompts(t *testing.T) {
	t.Run("no additional prompts returns initial", func(t *testing.T) {
		stubPromptProcessor(t, func(string) (string, error) { return "", nil })
		if got := ProcessAndCombinePrompts(nil, "initial"); got != "initial" {
			t.Errorf("got %q, want %q", got, "initial")
		}
	})

	t.Run("empty additional prompts returns initial", func(t *testing.T) {
		stubPromptProcessor(t, func(string) (string, error) { return "", nil })
		if got := ProcessAndCombinePrompts([]string{}, "initial"); got != "initial" {
			t.Errorf("got %q, want %q", got, "initial")
		}
	})

	t.Run("no prompts at all returns empty", func(t *testing.T) {
		stubPromptProcessor(t, func(string) (string, error) { return "", nil })
		if got := ProcessAndCombinePrompts(nil, ""); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("single additional prompt", func(t *testing.T) {
		var calls []string
		stubPromptProcessor(t, func(spec string) (string, error) {
			calls = append(calls, spec)
			return "processed prompt", nil
		})
		got := ProcessAndCombinePrompts([]string{"prompt1"}, "")
		if got != "processed prompt" {
			t.Errorf("got %q", got)
		}
		if len(calls) != 1 || calls[0] != "prompt1" {
			t.Errorf("calls = %v, want [prompt1]", calls)
		}
	})

	t.Run("combines multiple processed prompts", func(t *testing.T) {
		results := []string{"first prompt", "second prompt"}
		idx := 0
		stubPromptProcessor(t, func(string) (string, error) {
			out := results[idx]
			idx++
			return out, nil
		})
		got := ProcessAndCombinePrompts([]string{"prompt1", "prompt2"}, "")
		if got != "first prompt\n\nsecond prompt" {
			t.Errorf("got %q", got)
		}
		if idx != 2 {
			t.Errorf("processRule called %d times, want 2", idx)
		}
	})

	t.Run("combines processed prompts with initial prompt", func(t *testing.T) {
		stubPromptProcessor(t, func(spec string) (string, error) {
			if spec == "prompt1" {
				return "processed1", nil
			}
			return "processed2", nil
		})
		got := ProcessAndCombinePrompts([]string{"prompt1", "prompt2"}, "initial")
		if got != "processed1\n\nprocessed2\n\ninitial" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("keeps successes when one fails and warns", func(t *testing.T) {
		calls := 0
		warnings := stubPromptProcessor(t, func(spec string) (string, error) {
			calls++
			switch spec {
			case "good1":
				return "success1", nil
			case "bad":
				return "", errors.New("processing failed")
			case "good2":
				return "success2", nil
			}
			return "", nil
		})
		got := ProcessAndCombinePrompts([]string{"good1", "bad", "good2"}, "")
		if got != "success1\n\nsuccess2" {
			t.Errorf("got %q", got)
		}
		if calls != 3 {
			t.Errorf("processRule calls = %d, want 3", calls)
		}
		if len(*warnings) != 1 || (*warnings)[0] != `Failed to process prompt "bad": processing failed` {
			t.Errorf("warnings = %v", *warnings)
		}
	})

	t.Run("returns initial when all fail", func(t *testing.T) {
		stubPromptProcessor(t, func(string) (string, error) {
			return "", errors.New("fail")
		})
		got := ProcessAndCombinePrompts([]string{"bad1", "bad2"}, "initial")
		if got != "initial" {
			t.Errorf("got %q", got)
		}
	})

	t.Run("returns empty when all fail and no initial", func(t *testing.T) {
		stubPromptProcessor(t, func(string) (string, error) {
			return "", errors.New("processing failed")
		})
		if got := ProcessAndCombinePrompts([]string{"bad"}, ""); got != "" {
			t.Errorf("got %q, want empty", got)
		}
	})

	t.Run("warn includes the prompt spec and error message", func(t *testing.T) {
		warnings := stubPromptProcessor(t, func(string) (string, error) {
			return "", errors.New("test error")
		})
		ProcessAndCombinePrompts([]string{"bad-prompt"}, "")
		if len(*warnings) != 1 || (*warnings)[0] != `Failed to process prompt "bad-prompt": test error` {
			t.Errorf("warnings = %v", *warnings)
		}
	})
}

func TestPrependPrompt(t *testing.T) {
	cases := []struct {
		name     string
		prepend  string
		original string
		want     string
	}{
		{name: "combines two non-empty strings", prepend: "Hello", original: "World", want: "Hello\n\nWorld"},
		{name: "combines multiline strings", prepend: "Line 1\nLine 2", original: "Line 3\nLine 4", want: "Line 1\nLine 2\n\nLine 3\nLine 4"},
		{name: "special and unicode characters", prepend: "Special: @#$%^&*()", original: "Unicode: 🚀 ∑ ∆", want: "Special: @#$%^&*()\n\nUnicode: 🚀 ∑ ∆"},
		{name: "empty prepend with original", prepend: "", original: "original", want: "original"},
		{name: "prepend with empty original", prepend: "prepend", original: "", want: "prepend"},
		{name: "both empty", prepend: "", original: "", want: ""},
		{name: "trims leading and trailing whitespace", prepend: "  hello  ", original: "  world  ", want: "hello\n\nworld"},
		{name: "only whitespace", prepend: "   ", original: "   ", want: ""},
		{name: "newlines around words", prepend: "\nhello\n", original: "\nworld\n", want: "hello\n\nworld"},
		{name: "mixed whitespace characters", prepend: "\t  hello  \t", original: "\r\n  world  \r\n", want: "hello\n\nworld"},
		{name: "preserves internal whitespace", prepend: "hello\n  world", original: "foo\t\tbar", want: "hello\n  world\n\nfoo\t\tbar"},
		{name: "only newlines returns empty", prepend: "\n\n\n", original: "\n\n", want: ""},
		{name: "whitespace-only original", prepend: "content", original: "   \n  ", want: "content"},
		{name: "whitespace-only prepend", prepend: "  \t  ", original: "content", want: "content"},
		{name: "very long prepend", prepend: strings.Repeat("a", 10000), original: "short", want: strings.Repeat("a", 10000) + "\n\nshort"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := PrependPrompt(tc.prepend, tc.original); got != tc.want {
				t.Errorf("PrependPrompt(%q, %q) = %q, want %q", tc.prepend, tc.original, got, tc.want)
			}
		})
	}
}
