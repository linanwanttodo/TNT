// 输入建议 store 与 filterSuggestion 的 parity 测试。
// 来源：extensions/cli/src/session/promptSuggestion.test.ts
package session

import (
	"strings"
	"testing"
)

func TestPromptSuggestionStore(t *testing.T) {
	t.Cleanup(ClearPromptSuggestion)

	t.Run("stores a suggestion and reports it", func(t *testing.T) {
		ClearPromptSuggestion()
		SetPromptSuggestion("run the tests")
		got := GetPromptSuggestion()
		if got == nil || got.Text != "run the tests" {
			t.Fatalf("GetPromptSuggestion() = %+v, want text run the tests", got)
		}
	})

	t.Run("ignores blank suggestions", func(t *testing.T) {
		ClearPromptSuggestion()
		SetPromptSuggestion("   ")
		if got := GetPromptSuggestion(); got != nil {
			t.Fatalf("GetPromptSuggestion() = %+v, want nil", got)
		}
	})

	t.Run("marks shown only once", func(t *testing.T) {
		ClearPromptSuggestion()
		SetPromptSuggestion("commit")
		MarkPromptSuggestionShown()
		shownAt := GetPromptSuggestion().ShownAt
		if shownAt <= 0 {
			t.Fatalf("shownAt = %d, want > 0", shownAt)
		}
		MarkPromptSuggestionShown()
		if got := GetPromptSuggestion().ShownAt; got != shownAt {
			t.Fatalf("shownAt = %d, want unchanged %d", got, shownAt)
		}
	})

	t.Run("clearing removes the suggestion", func(t *testing.T) {
		ClearPromptSuggestion()
		SetPromptSuggestion("push")
		ClearPromptSuggestion()
		if got := GetPromptSuggestion(); got != nil {
			t.Fatalf("GetPromptSuggestion() = %+v, want nil", got)
		}
	})
}

func TestFilterSuggestion(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
	}{
		{"keeps a short plain answer", "run the tests now", "run the tests now"},
		{"strips wrapping quotes", `"commit and push"`, "commit and push"},
		{"drops no suggestion", "no suggestion", ""},
		{"drops silence", "(silence)", ""},
		{"drops nothing", "Nothing", ""},
		{"drops multi-line", "line one\nline two", ""},
		{"drops overlong", strings.Repeat("a", 120), ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := FilterSuggestion(tc.raw); got != tc.want {
				t.Fatalf("FilterSuggestion(%q) = %q, want %q", tc.raw, got, tc.want)
			}
		})
	}
}
