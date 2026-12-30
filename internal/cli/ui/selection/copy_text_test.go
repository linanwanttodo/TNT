// selection/copyText 的单元测试，逐条对应 TS 的 copyText.test.ts。
//
// 来源：extensions/cli/src/ui/selection/copyText.test.ts
package selection

import "testing"

func TestCopyTextKeepsPlainText(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"a\nb", "a\nb"},
		{"const x = 1", "const x = 1"},
		{"first   \nsecond\t\n", "first\nsecond"},
		{"\n\na\n\nb\n\n", "a\n\nb"},
		{"\n\n", ""},
		{"plain text\n more of it", "plain text\nmore of it"},
		{" if (x) {\n      return 1;\n    }", "if (x) {\n  return 1;\n}"},
		{"    indented", "    indented"},
	}
	for _, tc := range cases {
		if got := NormalizeCopiedText(tc.in); got != tc.want {
			t.Fatalf("NormalizeCopiedText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestCopyTextCountCopiedLines(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"", 0},
		{"one", 1},
		{"one\ntwo", 2},
	}
	for _, tc := range cases {
		if got := CountCopiedLines(tc.in); got != tc.want {
			t.Fatalf("CountCopiedLines(%q) = %d, want %d", tc.in, got, tc.want)
		}
	}
}
