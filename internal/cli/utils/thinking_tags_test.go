// 思考标签拆分的测试，对照 extensions/cli/src/utils/thinkingTags.test.ts。
//
// 来源：extensions/cli/src/utils/thinkingTags.test.ts
package utils

import "testing"

func TestExtractThinkingContent(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		thinking string
		cleaned  string
	}{
		{name: "closed block", input: "<think>a</think> b", thinking: "a", cleaned: "b"},
		{name: "streaming block", input: "before<think>a", thinking: "a", cleaned: "before"},
		{name: "case insensitive tag", input: "<THINK>a</Think> b", thinking: "a", cleaned: "b"},
		{name: "first block wins and all blocks removed", input: "<think>first</think>answer<think>second</think>", thinking: "first", cleaned: "answer"},
		{name: "text before block kept", input: "lead<think>a</think>tail", thinking: "a", cleaned: "leadtail"},
		{name: "trims thought and body", input: "  <think>\n  a  \n</think>  b  ", thinking: "a", cleaned: "b"},
		{name: "empty block", input: "<think></think>b", thinking: "", cleaned: "b"},
		{name: "no tag untouched", input: "plain answer", thinking: "", cleaned: "plain answer"},
		{name: "empty input", input: "", thinking: "", cleaned: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ExtractThinkingContent(tc.input)
			if got.Thinking != tc.thinking {
				t.Errorf("thinking = %q, want %q", got.Thinking, tc.thinking)
			}
			if got.CleanedText != tc.cleaned {
				t.Errorf("cleanedText = %q, want %q", got.CleanedText, tc.cleaned)
			}
		})
	}
}

func TestStripThinkTags(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
	}{
		{name: "removes closed block and trims", input: "<think>a</think>\n\nanswer", want: "answer"},
		{name: "collapses blank run left behind", input: "a\n\n\n<think>b</think>\n\n\nc", want: "a\n\nc"},
		{name: "keeps unclosed block", input: "a<think>b", want: "a<think>b"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := StripThinkTags(tc.input); got != tc.want {
				t.Errorf("StripThinkTags(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

func TestClosedThinkBlockPattern(t *testing.T) {
	match := ClosedThinkBlockPattern().FindStringSubmatch("<think>a</think> b")
	if match == nil {
		t.Fatal("expected a match")
	}
	if match[0] != "<think>a</think>" {
		t.Errorf("full match = %q", match[0])
	}
	if match[1] != "a" {
		t.Errorf("captured thought = %q, want %q", match[1], "a")
	}
}

func TestClosedThinkBlockPatternIsReusable(t *testing.T) {
	// Go 的 regexp 无状态，重复和并发使用同一个模式不会像 JS 的 g 标志那样共享 lastIndex。
	p := ClosedThinkBlockPattern()
	first := p.FindStringSubmatch("<think>a</think> b")
	second := p.FindStringSubmatch("<think>a</think> b")
	if first == nil || second == nil || first[0] != second[0] {
		t.Fatalf("pattern changed between calls: %v / %v", first, second)
	}
	if got := p.FindAllString("<think>a</think><think>b</think>", -1); len(got) != 2 {
		t.Errorf("FindAllString = %v, want 2 matches", got)
	}
}
