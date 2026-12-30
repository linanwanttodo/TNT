// 测试：executeFindAndReplace 的替换、异常与缩进校正行为。
//
// 来源：core/edit/searchAndReplace/executeFindAndReplace.vitest.ts
package searchandreplace

import (
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func expectTntReason(t *testing.T, err error, reason util.TntErrorReason) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error with reason %s, got nil", reason)
	}
	var tntErr *util.TntError
	if !errors.As(err, &tntErr) {
		t.Fatalf("expected TntError, got %T: %v", err, err)
	}
	if tntErr.Reason != reason {
		t.Fatalf("expected reason %s, got %s (%v)", reason, tntErr.Reason, err)
	}
}

func TestExecuteFindAndReplaceNormalCases(t *testing.T) {
	cases := []struct {
		name       string
		content    string
		oldStr     string
		newStr     string
		replaceAll bool
		want       string
	}{
		{"single occurrence default", "Hello world\nThis is a test file\nGoodbye", "Hello", "Hi", false, "Hi world\nThis is a test file\nGoodbye"},
		{"single occurrence replaceAll false", "Hello world\nHello again", "Hello world", "Hi world", false, "Hi world\nHello again"},
		{"replace all", "Hello world\nHello again\nHello there", "Hello", "Hi", true, "Hi world\nHi again\nHi there"},
		{"deletion", "Hello world", "Hello ", "", false, "world"},
		{"insertion at start", "", "", "Hello world", false, "Hello world"},
		{"preserve whitespace", "function test() {\n    const value = 'old';\n    return value;\n}", "    const value = 'old';", "    const value = 'new';", false, "function test() {\n    const value = 'new';\n    return value;\n}"},
		{"multiline", "line1\nline2\nline3", "line1\nline2", "newline1\nnewline2", false, "newline1\nnewline2\nline3"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExecuteFindAndReplace(tc.content, tc.oldStr, tc.newStr, tc.replaceAll, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExecuteFindAndReplaceSpecialCharacters(t *testing.T) {
	cases := []struct {
		name, content, oldStr, newStr, want string
	}{
		{"regex special chars", "const regex = /[a-z]+/g;", "/[a-z]+/g", "/[A-Z]+/g", "const regex = /[A-Z]+/g;"},
		{"dollar signs", `const text = "Hello $world"`, `"Hello $world"`, `"Hi $universe"`, `const text = "Hi $universe"`},
		{"backslashes", `const path = "C:\Users\test"`, `C:\Users\test`, `D:\Users\test`, `const path = "D:\Users\test"`},
		{"parentheses", "function test() { return 'old'; }", "() { return 'old'; }", "() { return 'new'; }", "function test() { return 'new'; }"},
		{"square brackets", "const arr = [1, 2, 3];", "[1, 2, 3]", "[4, 5, 6]", "const arr = [4, 5, 6];"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExecuteFindAndReplace(tc.content, tc.oldStr, tc.newStr, false, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExecuteFindAndReplaceReplaceAllBehavior(t *testing.T) {
	cases := []struct {
		name, content, oldStr, newStr, want string
	}{
		{"partial matches", "test testing tested test", "test", "exam", "exam examing examed exam"},
		{"empty replacement", "remove this remove that remove everything", "remove ", "", "this that everything"},
		{"overlapping patterns", "aaaa", "aa", "b", "bb"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExecuteFindAndReplace(tc.content, tc.oldStr, tc.newStr, true, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExecuteFindAndReplaceErrors(t *testing.T) {
	_, err := ExecuteFindAndReplace("Hello world", "xyz", "abc", false, 0)
	expectTntReason(t, err, util.TntErrorReasonFindAndReplaceOldStringNotFound)

	_, err = ExecuteFindAndReplace("Hello world", "xyz", "abc", false, 2)
	expectTntReason(t, err, util.TntErrorReasonFindAndReplaceOldStringNotFound)

	_, err = ExecuteFindAndReplace("Hello world\nHello again\nHello there", "Hello", "Hi", false, 0)
	expectTntReason(t, err, util.TntErrorReasonFindAndReplaceMultipleOccurrences)

	_, err = ExecuteFindAndReplace("test test test", "test", "exam", false, 1)
	expectTntReason(t, err, util.TntErrorReasonFindAndReplaceMultipleOccurrences)
}

func TestExecuteFindAndReplaceIndentationAdjustment(t *testing.T) {
	cases := []struct {
		name, content, oldStr, newStr, want string
	}{
		{
			"trimmed match adds indentation",
			"def foo():\n    x = 1\n    y = 2\n    return x + y\n",
			"x = 1\ny = 2",
			"x = 10\ny = 20",
			"def foo():\n    x = 10\n    y = 20\n    return x + y\n",
		},
		{
			"preserve relative inner indentation",
			"class Foo:\n    def bar(self):\n        if True:\n            x = 1\n",
			"if True:\n    x = 1",
			"if True:\n    x = 1\n    y = 2",
			"class Foo:\n    def bar(self):\n        if True:\n            x = 1\n            y = 2\n",
		},
		{
			"tab vs space mismatch",
			"function foo() {\n\tconst x = 1;\n}\n",
			"  const x = 1;",
			"  const x = 2;\n  const y = 3;",
			"function foo() {\n\tconst x = 2;\n\tconst y = 3;\n}\n",
		},
		{
			"no adjustment for exact match",
			"    x = 1\n",
			"    x = 1",
			"    x = 2",
			"    x = 2\n",
		},
		{
			"whitespace ignored match",
			"def outer():\n    if  True:\n        return  42\n",
			"if True:\n    return 42",
			"if True:\n    return 99",
			"def outer():\n    if True:\n        return 99\n",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExecuteFindAndReplace(tc.content, tc.oldStr, tc.newStr, false, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestExecuteFindAndReplaceEdgeCases(t *testing.T) {
	cases := []struct {
		name, content, oldStr, newStr, want string
	}{
		{"single char", "a b c", "b", "x", "a x c"},
		{"very long string", "start" + strings.Repeat("a", 10000) + "end", strings.Repeat("a", 10000), "short", "startshortend"},
		{"at beginning", "start middle end", "start", "begin", "begin middle end"},
		{"at end", "start middle end", "end", "finish", "start middle finish"},
		{"entire content", "replace everything", "replace everything", "new content", "new content"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExecuteFindAndReplace(tc.content, tc.oldStr, tc.newStr, false, 0)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}
