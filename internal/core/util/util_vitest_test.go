// core/util/index.ts 通用工具的 parity 测试。
// 来源：core/util/index.vitest.ts
package util

import (
	"reflect"
	"testing"
	"time"
)

type item struct {
	ID   int
	Name string
}

type point struct {
	X int
	Y int
}

func TestDeduplicateArrayCases(t *testing.T) {
	eqInt := func(a, b int) bool { return a == b }
	eqStr := func(a, b string) bool { return a == b }

	if got := DeduplicateArray([]int{}, eqInt); len(got) != 0 {
		t.Fatalf("empty = %v", got)
	}
	if got := DeduplicateArray([]int{1, 2, 3, 4, 5}, eqInt); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("no duplicates = %v", got)
	}
	if got := DeduplicateArray([]int{1, 2, 2, 3, 4, 4, 5}, eqInt); !reflect.DeepEqual(got, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("duplicates = %v", got)
	}
	if got := DeduplicateArray([]int{3, 1, 4, 1, 5, 9, 2, 6, 5, 3, 5}, eqInt); !reflect.DeepEqual(got, []int{3, 1, 4, 5, 9, 2, 6}) {
		t.Fatalf("order = %v", got)
	}
	if got := DeduplicateArray([]string{"apple", "banana", "apple", "cherry", "banana", "date"}, eqStr); !reflect.DeepEqual(got, []string{"apple", "banana", "cherry", "date"}) {
		t.Fatalf("strings = %v", got)
	}
	if got := DeduplicateArray([]int{1, 1, 1, 1, 1}, eqInt); !reflect.DeepEqual(got, []int{1}) {
		t.Fatalf("all dupes = %v", got)
	}
	objects := []item{{1, "Alice"}, {2, "Bob"}, {1, "Alice"}, {3, "Charlie"}}
	gotObjects := DeduplicateArray(objects, func(a, b item) bool { return a.ID == b.ID })
	wantObjects := []item{{1, "Alice"}, {2, "Bob"}, {3, "Charlie"}}
	if !reflect.DeepEqual(gotObjects, wantObjects) {
		t.Fatalf("objects = %v", gotObjects)
	}
	points := []point{{1, 2}, {2, 1}, {1, 2}, {3, 4}}
	gotPoints := DeduplicateArray(points, func(a, b point) bool { return a.X == b.X && a.Y == b.Y })
	wantPoints := []point{{1, 2}, {2, 1}, {3, 4}}
	if !reflect.DeepEqual(gotPoints, wantPoints) {
		t.Fatalf("points = %v", gotPoints)
	}

	input := make([]int, 10000)
	for i := range input {
		input[i] = i % 100
	}
	start := time.Now()
	large := DeduplicateArray(input, eqInt)
	elapsed := time.Since(start)
	if len(large) != 100 {
		t.Fatalf("large len = %d, want 100", len(large))
	}
	if elapsed >= time.Second {
		t.Fatalf("large dedupe took %v, want < 1s", elapsed)
	}
}

func TestDedentAndGetCommonWhitespaceCases(t *testing.T) {
	cases := []struct {
		name     string
		input    string
		wantText string
		wantWS   string
	}{
		{"simple", "    line1\n    line2\n    line3", "line1\nline2\nline3", "    "},
		{"empty string", "", "", ""},
		{"only whitespace", "    ", "", ""},
		{"mixed whitespace", "    line1\n  line2\n    line3", "  line1\nline2\n  line3", "  "},
		{"no common whitespace", "line1\n  line2\n    line3", "line1\n  line2\n    line3", ""},
		{"empty lines", "    line1\n\n    line3", "line1\n\nline3", "    "},
		{"only empty lines", "\n\n", "\n\n", ""},
		{"tabs", "\tline1\n\tline2\n\tline3", "line1\nline2\nline3", "\t"},
		{"mixed tabs and spaces", "\t    line1\n\t    line2\n\t    line3", "line1\nline2\nline3", "\t    "},
		{"different leading lengths", "    line1\n  line2\n      line3", "  line1\nline2\n    line3", "  "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			text, ws := DedentAndGetCommonWhitespace(tc.input)
			if text != tc.wantText || ws != tc.wantWS {
				t.Fatalf("got (%q, %q), want (%q, %q)", text, ws, tc.wantText, tc.wantWS)
			}
		})
	}
}

func TestDedentCases(t *testing.T) {
	cases := []struct {
		name     string
		raw      string
		segments []string
		values   []any
		want     string
	}{
		{name: "removes common leading whitespace", raw: "\n      Hello\n        World\n          !\n    ", want: "Hello\n  World\n    !"},
		{name: "no indentation", raw: "Hello\nWorld\n!", want: "Hello\nWorld\n!"},
		{name: "mixed indentation", raw: "\n      Hello\n    World\n        !\n    ", want: "  Hello\nWorld\n    !"},
		{name: "leading and trailing empty lines", raw: "\n\n      Hello\n      World\n\n    ", want: "Hello\nWorld"},
		{name: "empty string", raw: "", want: ""},
		{name: "only whitespace", raw: "\n\n    ", want: ""},
		{
			name:     "interpolated value",
			segments: []string{"\n      Hello ", "\n        How are you?\n    "},
			values:   []any{"World"},
			want:     "Hello World\n  How are you?",
		},
		{
			name:     "multiple interpolated values",
			segments: []string{"\n      ", " ", "\n        ", "\n    "},
			values:   []any{"Hello", "Alice", "How are you?"},
			want:     "Hello Alice\n  How are you?",
		},
		{
			name:     "interpolated values with different indentation",
			segments: []string{"\n      ", "\n        ", "\n    "},
			values:   []any{"foo", "bar"},
			want:     "foo\n  bar",
		},
		{name: "single line with indentation", raw: "    Hello World!", want: "Hello World!"},
		{name: "only one non-empty line", raw: "\n\n      Hello World!\n\n    ", want: "Hello World!"},
		{name: "unicode characters", raw: "\n      こんにちは\n        世界\n    ", want: "こんにちは\n  世界"},
		{name: "emoji", raw: "\n      🌍\n        🌎\n          🌏\n    ", want: "🌍\n  🌎\n    🌏"},
		{name: "empty lines ignored in min indent", raw: "\n      Hello\n\n      World\n    ", want: "Hello\n\nWorld"},
		{
			name:     "templated string",
			segments: []string{"\n        This is the prefix of the file:\n        ```", "\n        ", "\n        ```"},
			values:   []any{"typescript", "console.log('hello');\nconsole.log('world');"},
			want:     "This is the prefix of the file:\n```typescript\nconsole.log('hello');\nconsole.log('world');\n```",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got string
			if tc.segments != nil {
				got = DedentSegments(tc.segments, tc.values...)
			} else {
				got = Dedent(tc.raw)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestRemoveQuotesAndEscapesCases(t *testing.T) {
	cases := []struct{ input, want string }{
		{`"Hello \"World\""`, `Hello "World"`},
		{`'It\'s a test'`, `It's a test`},
		{"“Smart Quotes”", "Smart Quotes"},
		{"`Some code snippet`", "Some code snippet"},
		{"\"\"''``Nested``''\"\"", "Nested"},
		{"No quotes here", "No quotes here"},
		{"", ""},
		{`\n\t\\`, "\n\t\\"},
	}
	for _, tc := range cases {
		if got := RemoveQuotesAndEscapes(tc.input); got != tc.want {
			t.Errorf("RemoveQuotesAndEscapes(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestGetMarkdownLanguageTagForFileCases(t *testing.T) {
	cases := map[string]string{
		"test.py":         "python",
		"test.tsx":        "tsx",
		"test.java":       "java",
		"test.class":      "java",
		"test.md":         "markdown",
		"test.sh":         "shell",
		"test.sql":        "sql",
		"test.java (1-5)": "java",
		"file.unknownext": "unknownext",
		"Makefile":        "Makefile",
		"archive.tar.gz":  "gz",
		"":                "",
		"README":          "README",
	}
	for input, want := range cases {
		if got := GetMarkdownLanguageTagForFile(input); got != want {
			t.Errorf("GetMarkdownLanguageTagForFile(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestCopyOfCases(t *testing.T) {
	original := map[string]any{"a": float64(1), "b": map[string]any{"c": float64(2)}}
	copied := CopyOf(original)
	if !reflect.DeepEqual(copied, original) {
		t.Fatalf("copied = %#v", copied)
	}
	copied["b"].(map[string]any)["c"] = float64(9)
	if original["b"].(map[string]any)["c"] != float64(2) {
		t.Fatal("copy shares nested map with original")
	}

	arr := []any{float64(1), float64(2), map[string]any{"a": float64(3)}}
	arrCopy := CopyOf(arr)
	if !reflect.DeepEqual(arrCopy, arr) {
		t.Fatalf("array copy = %#v", arrCopy)
	}
	arrCopy[2].(map[string]any)["a"] = float64(4)
	if arr[2].(map[string]any)["a"] != float64(3) {
		t.Fatal("array copy shares nested object")
	}

	if got := CopyOf[any](nil); got != nil {
		t.Fatalf("CopyOf(nil) = %#v", got)
	}

	cyclic := map[string]any{}
	cyclic["self"] = cyclic
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("expected CopyOf on circular object to panic")
			}
		}()
		_ = CopyOf[any](cyclic)
	}()
}

func TestRemoveCodeBlocksAndTrimCases(t *testing.T) {
	cases := []struct{ input, want string }{
		{"Here is some text.\n```javascript\nconsole.log('Hello');\n```\nMore text.", "Here is some text.\n\nMore text."},
		{"Text before.\n```code block 1```\nBetween code blocks.\n```code block 2```\nText after.", "Text before.\n\nBetween code blocks.\n\nText after."},
		{"No code blocks here.", "No code blocks here."},
		{"   \n```code```\n   ", ""},
		{"<think>Okay, the user wants me to help with...</think>Here is my actual response.", "Here is my actual response."},
		{"<think>Let me plan this...</think>Here's some code:\n```javascript\nconsole.log('hello');\n```\nThat should work!", "Here's some code:\n\nThat should work!"},
		{"<think>First thought</think>Some text<think>Second thought</think>More text", "Some textMore text"},
		{"<think>\nMultiline\nthinking\n</think>\nActual response", "Actual response"},
	}
	for _, tc := range cases {
		if got := RemoveCodeBlocksAndTrim(tc.input); got != tc.want {
			t.Errorf("RemoveCodeBlocksAndTrim(%q) = %q, want %q", tc.input, got, tc.want)
		}
	}
}

func TestSplitCamelCaseAndNonAlphaNumeric(t *testing.T) {
	got := SplitCamelCaseAndNonAlphaNumeric("helloWorld-foo_bar123Baz")
	want := []string{"hello", "world", "foo", "bar123", "baz"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}
