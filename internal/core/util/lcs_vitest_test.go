// 最长公共子序列的 parity 测试。
// 来源：core/util/lcs.vitest.ts
package util

import (
	"strings"
	"testing"
)

func TestLongestCommonSubsequenceCases(t *testing.T) {
	long1 := strings.Repeat("a", 1000) + strings.Repeat("b", 1000)
	long2 := strings.Repeat("a", 1000) + strings.Repeat("c", 1000)
	cases := []struct {
		a, b string
		want string
	}{
		{"abcde", "ace", "ace"},
		{"abc", "abc", "abc"},
		{"abc", "def", ""},
		{"", "abc", ""},
		{"abc", "", ""},
		{"", "", ""},
		{"xyz", "abc", ""},
		{"a!@#b$c", "!@#$", "!@#$"},
		{"a!@#b$c", "xyz", ""},
		{long1, long2, strings.Repeat("a", 1000)},
	}
	for _, tc := range cases {
		if got := LongestCommonSubsequence(tc.a, tc.b); got != tc.want {
			t.Errorf("LongestCommonSubsequence(%q, %q) = %q, want %q", tc.a, tc.b, got, tc.want)
		}
	}
}
