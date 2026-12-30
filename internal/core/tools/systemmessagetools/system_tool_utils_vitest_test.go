// closeTag 与 splitAtCodeblocksAndNewLines 的测试。
// 来源：core/tools/systemMessageTools/systemToolUtils.vitest.ts
package systemmessagetools

import (
	"reflect"
	"testing"
)

func TestCloseTag(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{"<div>", "</div>"},
		{"<p>", "</p>"},
	}
	for _, tc := range cases {
		if got := CloseTag(tc.input); got != tc.want {
			t.Errorf("CloseTag(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestSplitAtCodeblocksAndNewLines(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  []string
	}{
		{
			name:  "plain text without codeblocks",
			input: "hello world",
			want:  []string{"hello world"},
		},
		{
			name:  "splits at codeblocks",
			input: "```<one>middle```<two>",
			want:  []string{"```", "<one>middle", "```", "<two>"},
		},
		{
			name:  "splits at new lines",
			input: "hello\nhoware\n you\n",
			want:  []string{"hello", "\n", "howare", "\n", " you", "\n"},
		},
		{
			name:  "splits at both codeblocks and new lines",
			input: "hello```\nho```ware\n you\n",
			want:  []string{"hello", "```", "\n", "ho", "```", "ware", "\n", " you", "\n"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := SplitAtCodeblocksAndNewLines(tc.input)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("SplitAtCodeblocksAndNewLines(%q) = %#v, want %#v", tc.input, got, tc.want)
			}
		})
	}
}
