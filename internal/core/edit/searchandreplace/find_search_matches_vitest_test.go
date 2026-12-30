// 测试：findSearchMatches 多次匹配与策略选择。
//
// 来源：core/edit/searchAndReplace/findSearchMatches.vitest.ts
package searchandreplace

import (
	"strings"
	"testing"
)

func TestFindSearchMatches(t *testing.T) {
	type want struct {
		start, end int
		strategy   string
	}
	cases := []struct {
		name    string
		content string
		search  string
		want    []want
	}{
		{"single occurrence", "const foo = 'bar';", "foo", []want{{6, 9, "exactMatch"}}},
		{"multiple occurrences", "const foo = 'foo';", "foo", []want{{6, 9, "exactMatch"}, {13, 16, "exactMatch"}}},
		{"overlapping", "aaaa", "aa", []want{{0, 2, "exactMatch"}, {2, 4, "exactMatch"}}},
		{"no matches", "const bar = 'baz';", "foo", nil},
		{"multiline", "line 1 foo\nline 2 bar\nline 3 foo", "foo", []want{{7, 10, "exactMatch"}, {29, 32, "exactMatch"}}},
		{"trimmed occurrence", "const foo = 'bar';", "  foo  ", []want{{6, 9, "trimmedMatch"}}},
		{"multiple trimmed", "const foo = 'foo';", "  foo  ", []want{{6, 9, "trimmedMatch"}, {13, 16, "trimmedMatch"}}},
		{"case insensitive multiple", "const Foo = 'FOO';", "foo", []want{{6, 9, "caseInsensitiveMatch"}, {13, 16, "caseInsensitiveMatch"}}},
		{"mixed case", "const MyVariable = 'value';", "mYvArIaBlE", []want{{6, 16, "caseInsensitiveMatch"}}},
		{"varying cases", "Hello world, HELLO universe, HeLLo there", "hello", []want{{0, 5, "caseInsensitiveMatch"}, {13, 18, "caseInsensitiveMatch"}, {29, 34, "caseInsensitiveMatch"}}},
		{"multiline case", "function Test() {\n  return TRUE;\n}", "test", []want{{9, 13, "caseInsensitiveMatch"}}},
		{"preserve original length", "const VARIABLE = 'value';", "variable", []want{{6, 14, "caseInsensitiveMatch"}}},
		{"exact beats others", "const foo = 'bar';", "foo", []want{{6, 9, "exactMatch"}}},
		{"whitespace ignored", "const foo = bar;", "const   foo=bar", []want{{0, 15, "whitespaceIgnoredMatch"}}},
		{"multiple lines exact", "const foo = bar;\nconst baz = foo;", "const foo", []want{{0, 9, "exactMatch"}}},
		{"complex whitespace", "function test() {\n  return true;\n}", "function test(){return true;}", []want{{0, 34, "whitespaceIgnoredMatch"}}},
		{"empty search", "const foo = 'bar';", "", []want{{0, 0, "emptySearch"}}},
		{"whitespace-only search", "const foo = 'bar';", "   \n\t  ", []want{{0, 0, "emptySearch"}}},
		{"empty content", "", "foo", nil},
		{"at beginning", "foo bar baz", "foo", []want{{0, 3, "exactMatch"}}},
		{"at end", "foo bar baz", "baz", []want{{8, 11, "exactMatch"}}},
		{"entire content", "foo bar baz", "foo bar baz", []want{{0, 11, "exactMatch"}}},
		{"special chars", "const regex = /[a-z]+/g;", "/[a-z]+/g", []want{{14, 23, "exactMatch"}}},
		{"unicode", "const emoji = '🚀 Hello 🌍';", "🚀 Hello 🌍", []want{{15, 26, "exactMatch"}}},
		{"empty search edge", "aaaa", "", []want{{0, 0, "emptySearch"}}},
		{"fallback to trimmed", "const foo = bar;", "  foo  ", []want{{6, 9, "trimmedMatch"}}},
		{"crlf matches", "foo\r\nbar\r\nfoo\nfoo", "foo", []want{{0, 3, "exactMatch"}, {10, 13, "exactMatch"}, {14, 17, "exactMatch"}}},
		{"different strategies exact", "const foo = 'bar';\n  const   foo='baz';", "foo", []want{{6, 9, "exactMatch"}, {29, 32, "exactMatch"}}},
		{"mixed indentation", "\tfunction test() {\n    return true;\n\t}", "function test(){return true;}", []want{{1, 38, "whitespaceIgnoredMatch"}}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := FindSearchMatches(tc.content, tc.search)
			if tc.want == nil {
				if len(got) != 0 {
					t.Fatalf("expected no matches, got %+v", got)
				}
				return
			}
			if len(got) != len(tc.want) {
				t.Fatalf("got %d matches %+v, want %d", len(got), got, len(tc.want))
			}
			for i, w := range tc.want {
				if got[i].StartIndex != w.start || got[i].EndIndex != w.end || got[i].StrategyName != w.strategy {
					t.Fatalf("match %d: got %+v, want start=%d end=%d strategy=%s", i, got[i], w.start, w.end, w.strategy)
				}
			}
		})
	}

	t.Run("preserve original content length in match", func(t *testing.T) {
		content := "const VARIABLE = 'value';"
		matches := FindSearchMatches(content, "variable")
		if len(matches) != 1 {
			t.Fatalf("expected 1 match, got %d", len(matches))
		}
		if matches[0].EndIndex-matches[0].StartIndex != 8 {
			t.Fatalf("expected length 8, got %d", matches[0].EndIndex-matches[0].StartIndex)
		}
		if content[matches[0].StartIndex:matches[0].EndIndex] != "VARIABLE" {
			t.Fatalf("unexpected slice %q", content[matches[0].StartIndex:matches[0].EndIndex])
		}
	})

	t.Run("long content multiple matches", func(t *testing.T) {
		repeated := strings.Repeat("foo bar ", 1000)
		matches := FindSearchMatches(repeated, "foo")
		if len(matches) != 1000 {
			t.Fatalf("expected 1000 matches, got %d", len(matches))
		}
		if matches[0] != (SearchMatchResult{0, 3, "exactMatch"}) {
			t.Fatalf("first match: %+v", matches[0])
		}
		if matches[999] != (SearchMatchResult{7992, 7995, "exactMatch"}) {
			t.Fatalf("last match: %+v", matches[999])
		}
	})
}
