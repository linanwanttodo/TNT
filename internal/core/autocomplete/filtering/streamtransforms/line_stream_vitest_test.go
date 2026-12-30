// 行流变换器的单元测试。
//
// 来源：core/autocomplete/filtering/streamTransforms/lineStream.vitest.ts
package streamtransforms

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

func TestAvoidPathLine(t *testing.T) {
	lines := mockStream([]string{"// Path: src/index.ts", "const x = 5;", "//", "console.log(x);"})
	got := collectStrings(AvoidPathLine(lines, "//"))
	want := []string{"const x = 5;", "//", "console.log(x);"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestAvoidEmptyComments(t *testing.T) {
	lines := mockStream([]string{"// Path: src/index.ts", "const x = 5;", "//", "console.log(x);"})
	got := collectStrings(AvoidEmptyComments(lines, "//"))
	want := []string{"// Path: src/index.ts", "const x = 5;", "console.log(x);"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestStreamWithNewLines(t *testing.T) {
	got := collectStrings(StreamWithNewLines(mockStream([]string{"line1", "line2", "line3"})))
	want := []string{"line1", "\n", "line2", "\n", "line3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestLineIsRepeated(t *testing.T) {
	if !LineIsRepeated("const x = 5;", "const x = 6;") {
		t.Fatal("similar lines should be repeated")
	}
	if LineIsRepeated("const x = 5;", "let y = 10;") {
		t.Fatal("different lines should not be repeated")
	}
	if LineIsRepeated("x=5", "x=6") {
		t.Fatal("short lines should not be repeated")
	}
}

func TestStopAtSimilarLine(t *testing.T) {
	t.Run("should stop at the exact same line", func(t *testing.T) {
		calls := 0
		lineToTest := "const x = 6"
		result := StopAtSimilarLine(mockStream([]string{"console.log();", "const y = () => {};", lineToTest}), lineToTest, func() { calls++ })
		got := collectStrings(result)
		if !reflect.DeepEqual(got, []string{"console.log();", "const y = () => {};"}) || calls != 1 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})

	t.Run("should stop at a similar line", func(t *testing.T) {
		calls := 0
		lineToTest := "const x = 6;"
		result := StopAtSimilarLine(mockStream([]string{"console.log();", "const y = () => {};", lineToTest}), "a"+lineToTest, func() { calls++ })
		got := collectStrings(result)
		if !reflect.DeepEqual(got, []string{"console.log();", "const y = () => {};"}) || calls != 1 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})

	t.Run("should continue on bracket ending lines", func(t *testing.T) {
		calls := 0
		result := StopAtSimilarLine(mockStream([]string{" if (x > 0) {", "   console.log(x);", " }"}), "}", func() { calls++ })
		got := collectStrings(result)
		want := []string{" if (x > 0) {", "   console.log(x);", " }"}
		if !reflect.DeepEqual(got, want) || calls != 0 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})
}

func TestStopAtLines(t *testing.T) {
	stopLine := LinesToStopAt[0]

	t.Run("should stop at specified lines", func(t *testing.T) {
		calls := 0
		got := collectStrings(StopAtLines(mockStream([]string{"const x = 5;", "let y = 10;", stopLine, "const z = 15;"}), func() { calls++ }))
		if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;"}) || calls != 1 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})

	t.Run("should stop at lines with leading whitespace", func(t *testing.T) {
		calls := 0
		got := collectStrings(StopAtLines(mockStream([]string{"const x = 5;", "let y = 10;", "    " + stopLine, "const z = 15;"}), func() { calls++ }))
		if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;"}) || calls != 1 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})

	t.Run("should NOT stop when stop phrase is inside quotes", func(t *testing.T) {
		calls := 0
		lines := []string{"const x = 5;", `console.log("# End of file. not really");`, "let y = 10;", "const z = 15;"}
		got := collectStrings(StopAtLines(mockStream(lines), func() { calls++ }))
		if !reflect.DeepEqual(got, lines) || calls != 0 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})

	t.Run("should NOT stop when stop phrase is inside single quotes", func(t *testing.T) {
		calls := 0
		lines := []string{"const x = 5;", "const message = '# End of file. not really';", "let y = 10;"}
		got := collectStrings(StopAtLines(mockStream(lines), func() { calls++ }))
		if !reflect.DeepEqual(got, lines) || calls != 0 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})

	t.Run("should NOT stop when stop phrase is part of larger text", func(t *testing.T) {
		calls := 0
		lines := []string{"const x = 5;", "// This function stops<STOP EDITING HERE>after processing", "let y = 10;"}
		got := collectStrings(StopAtLines(mockStream(lines), func() { calls++ }))
		if !reflect.DeepEqual(got, lines) || calls != 0 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})

	t.Run("should stop when stop phrase appears properly at start of content", func(t *testing.T) {
		calls := 0
		got := collectStrings(StopAtLines(mockStream([]string{"const x = 5;", "let y = 10;", "# End of file. Done here", "const z = 15;"}), func() { calls++ }))
		if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;"}) || calls != 1 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})
}

func TestSkipPrefixes(t *testing.T) {
	got := collectStrings(SkipPrefixes(mockStream([]string{PrefixesToSkip[0] + "const x = 5;", "let y = 10;"})))
	if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;"}) {
		t.Fatalf("got %#v", got)
	}
}

func TestSkipLines(t *testing.T) {
	got := collectStrings(SkipLines(mockStream([]string{LinesToSkip[0] + "const x = 5;", "let y = 10;"})))
	if !reflect.DeepEqual(got, []string{"let y = 10;"}) {
		t.Fatalf("got %#v", got)
	}
}

func TestLineStreamFilterCodeBlockLines(t *testing.T) {
	cases := []struct {
		name     string
		filepath string
		lines    []string
		want     []string
	}{
		{name: "unfenced code", lines: []string{"const x = 5;"}, want: []string{"const x = 5;"}},
		{name: "unfenced code with a code block", lines: []string{"const x = 5;", "```bash", "ls -al", "```"}, want: []string{"const x = 5;", "```bash", "ls -al", "```"}},
		{name: "two code blocks", lines: []string{"const x = 5;", "```bash", "ls -al", "```", "```bash", "ls -al", "```"}, want: []string{"const x = 5;", "```bash", "ls -al", "```", "```bash", "ls -al", "```"}},
		{name: "remove lines before first valid line", lines: []string{"```ts", "const x = 5;"}, want: []string{"const x = 5;"}},
		{name: "remove outer blocks", lines: []string{"```ts", "const x = 5;", "```"}, want: []string{"const x = 5;"}},
		{name: "leave inner blocks intact", lines: []string{"```md", "const x = 5;", "```bash", "ls -al", "```", "```"}, want: []string{"const x = 5;", "```bash", "ls -al", "```"}},
		{
			name: "ignore ticks inside code blocks such as tests",
			lines: []string{
				"```typescript",
				`it("should handle included inner ticks", async () => {`,
				" const linesGenerator = await getLineGenerator([`",
				" \"```md\"",
				" \"const x = 5;\"",
				" \"```bash\"",
				" \"echo ```test```\"",
				" \"```\"",
				" \"```\"",
				"]);",
				"```",
			},
			want: []string{
				`it("should handle included inner ticks", async () => {`,
				" const linesGenerator = await getLineGenerator([`",
				" \"```md\"",
				" \"const x = 5;\"",
				" \"```bash\"",
				" \"echo ```test```\"",
				" \"```\"",
				" \"```\"",
				"]);",
			},
		},
		{name: "handle included inner ticks", lines: []string{"```md", "const x = 5;", "```bash", "echo ```test```", "```", "```"}, want: []string{"const x = 5;", "```bash", "echo ```test```", "```"}},
		{name: "leave single inner blocks intact but not trailing text", lines: []string{"```md", "const x = 5;", "```bash", "ls -al", "```", "```", "trailing text"}, want: []string{"const x = 5;", "```bash", "ls -al", "```"}},
		{
			name: "leave double inner blocks intact but not trailing text",
			lines: []string{
				"```md", "const x = 5;", "```bash", "ls -al", "```", "const y = 10;", "```sh", "echo `hello world`", "```", "```", "trailing text",
			},
			want: []string{"const x = 5;", "```bash", "ls -al", "```", "const y = 10;", "```sh", "echo `hello world`", "```"},
		},
		{name: "inner blocks intact without trailing or leading text", lines: []string{"[CODE]", "const x = 5;", "```bash", "ls -al", "```", "[/CODE]", "trailing text"}, want: []string{"const x = 5;", "```bash", "ls -al", "```"}},
		{
			name:     "markdown nested code blocks with filename included",
			filepath: "README.md",
			lines:    []string{"```markdown README.md", "# Project Structure", "", "```", "debug-test-folder/", "├── AdvancedPage.tsx", "├── Calculator.java", "└── test.ts", "```", "```"},
			want:     []string{"# Project Structure", "", "```", "debug-test-folder/", "├── AdvancedPage.tsx", "├── Calculator.java", "└── test.ts", "```"},
		},
		{
			name:  "markdown nested code blocks with filename excluded",
			lines: []string{"```markdown README.md", "# Project Structure", "", "```", "debug-test-folder/", "├── AdvancedPage.tsx", "├── Calculator.java", "└── test.ts", "```", "```"},
			want:  []string{"# Project Structure", "", "```", "debug-test-folder/", "├── AdvancedPage.tsx", "├── Calculator.java", "└── test.ts", "```"},
		},
		{
			name:     "non-markdown files normally with filepath parameter",
			filepath: "test.js",
			lines:    []string{"```", "function test() {", "  return 'hello';", "}", "```"},
			want:     []string{"function test() {", "  return 'hello';", "}"},
		},
		{
			name:     "simple markdown code blocks",
			filepath: "README.md",
			lines:    []string{"```", "Here's some code:", "```", "function example() {", "  console.log('test');", "}", "```"},
			want:     []string{"Here's some code:", "```", "function example() {", "  console.log('test');", "}", "```"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collectStrings(FilterCodeBlockLines(mockStream(tc.lines), tc.filepath))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestFilterEnglishLinesAtStart(t *testing.T) {
	t.Run("should skip initial empty line", func(t *testing.T) {
		got := collectStrings(FilterEnglishLinesAtStart(mockStream([]string{"", "const x = 5;", "let y = 10;"})))
		if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;"}) {
			t.Fatalf("got %#v", got)
		}
	})

	t.Run("should filter out English first line", func(t *testing.T) {
		got := collectStrings(FilterEnglishLinesAtStart(mockStream([]string{EnglishStartPhrases[0], "let y = 10;"})))
		if !reflect.DeepEqual(got, []string{"let y = 10;"}) {
			t.Fatalf("got %#v", got)
		}
	})

	t.Run("should not filter out non-English first line", func(t *testing.T) {
		got := collectStrings(FilterEnglishLinesAtStart(mockStream([]string{"const x = 5;", "let y = 10;"})))
		if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;"}) {
			t.Fatalf("got %#v", got)
		}
	})

	t.Run("should filter out empty newline after first line english word", func(t *testing.T) {
		got := collectStrings(FilterEnglishLinesAtStart(mockStream([]string{EnglishStartPhrases[0], "", "const x = 5;"})))
		if !reflect.DeepEqual(got, []string{"const x = 5;"}) {
			t.Fatalf("got %#v", got)
		}
	})

	t.Run("should filter out sentences ending in a semi-colon that are not code keywords", func(t *testing.T) {
		got := collectStrings(FilterEnglishLinesAtStart(mockStream([]string{"a" + CodeKeywordsEndingInSemicolon[0] + ":", "const x = 5;"})))
		if !reflect.DeepEqual(got, []string{"const x = 5;"}) {
			t.Fatalf("got %#v", got)
		}
	})

	t.Run("should not filter out sentences ending in a semi-colon that are code keywords", func(t *testing.T) {
		keyword := CodeKeywordsEndingInSemicolon[0] + ":"
		got := collectStrings(FilterEnglishLinesAtStart(mockStream([]string{keyword, "const x = 5;"})))
		if !reflect.DeepEqual(got, []string{keyword, "const x = 5;"}) {
			t.Fatalf("got %#v", got)
		}
	})
}

func TestFilterEnglishLinesAtEnd(t *testing.T) {
	got := collectStrings(FilterEnglishLinesAtEnd(mockStream([]string{"const x = 5;", "```", EnglishPostPhrases[0]})))
	if !reflect.DeepEqual(got, []string{"const x = 5;", "```"}) {
		t.Fatalf("got %#v", got)
	}
}

func TestFixCodeLlamaFirstLineIndentation(t *testing.T) {
	got := collectStrings(FixCodeLlamaFirstLineIndentation(mockStream([]string{"  const x = 5;", "let y = 10;"})))
	if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;"}) {
		t.Fatalf("got %#v", got)
	}
}

func TestFilterLeadingAndTrailingNewLineInsertion(t *testing.T) {
	collectDiff := func(lines []core.DiffLine) []core.DiffLine {
		seq := FilterLeadingAndTrailingNewLineInsertion(func(yield func(core.DiffLine) bool) {
			for _, l := range lines {
				if !yield(l) {
					return
				}
			}
		})
		var out []core.DiffLine
		for l := range seq {
			out = append(out, l)
		}
		return out
	}
	newLine := func(line string) core.DiffLine {
		return core.DiffLine{DiffObject: core.DiffObject{Type: "new"}, Line: line}
	}
	oldLine := func(line string) core.DiffLine {
		return core.DiffLine{DiffObject: core.DiffObject{Type: "old"}, Line: line}
	}

	t.Run("should ignore useless new first lines", func(t *testing.T) {
		got := collectDiff([]core.DiffLine{newLine(UselessLines[0]), newLine("const x = 5;")})
		want := []core.DiffLine{newLine("const x = 5;")}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("should handle preserve newlines chars in old lines", func(t *testing.T) {
		lines := []core.DiffLine{newLine("const x = 5;"), oldLine("let y = 10;"), oldLine(""), newLine("const z = 15;")}
		got := collectDiff(lines)
		if !reflect.DeepEqual(got, lines) {
			t.Fatalf("got %#v, want %#v", got, lines)
		}
	})

	t.Run("should filter leading and trailing new line insertions", func(t *testing.T) {
		got := collectDiff([]core.DiffLine{newLine(""), newLine("const x = 5;"), newLine("let y = 10;"), newLine("")})
		want := []core.DiffLine{newLine("const x = 5;"), newLine("let y = 10;")}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("should buffer newline chars and then render them if we encounter another non-empty line", func(t *testing.T) {
		lines := []core.DiffLine{newLine("const x = 5;"), newLine(""), newLine("let y = 10;")}
		got := collectDiff(lines)
		if !reflect.DeepEqual(got, lines) {
			t.Fatalf("got %#v, want %#v", got, lines)
		}
	})
}

func TestStopAtRepeatingLines(t *testing.T) {
	t.Run("should handle non-repeating lines correctly", func(t *testing.T) {
		calls := 0
		got := collectStrings(StopAtRepeatingLines(mockStream([]string{"const x = 5;", "let y = 10;", "const z = 15;"}), func() { calls++ }))
		if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;", "const z = 15;"}) || calls != 0 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})

	t.Run("should stop at repeating lines", func(t *testing.T) {
		calls := 0
		got := collectStrings(StopAtRepeatingLines(mockStream([]string{"const x = 5;", "let y = 10;", "let y = 10;", "let y = 10;", "const z = 15;"}), func() { calls++ }))
		if !reflect.DeepEqual(got, []string{"const x = 5;", "let y = 10;"}) || calls != 1 {
			t.Fatalf("got %#v calls=%d", got, calls)
		}
	})
}

func TestHasNestedMarkdownBlocks(t *testing.T) {
	cases := []struct {
		firstLine string
		filepath  string
		want      bool
	}{
		{"```markdown", "", true},
		{"```md", "", true},
		{"```gfm", "", true},
		{"```typescript", "README.md", true},
		{"```javascript", "docs.markdown", true},
		{"```typescript", "script.js", false},
		{"```python", "", false},
		{"const x = 5;", "", false},
		{"```markdown README.md", "", true},
		{"```md with extra text", "", true},
	}
	for _, tc := range cases {
		if got := HasNestedMarkdownBlocks(tc.firstLine, tc.filepath); got != tc.want {
			t.Errorf("HasNestedMarkdownBlocks(%q, %q) = %v, want %v", tc.firstLine, tc.filepath, got, tc.want)
		}
	}
}

func TestCollectAllLines(t *testing.T) {
	got := coreutils.CollectAllLines(mockStream([]string{"line1", "line2", "line3"}))
	if !reflect.DeepEqual(got, []string{"line1", "line2", "line3"}) {
		t.Fatalf("got %#v", got)
	}
	if got := coreutils.CollectAllLines(mockStream(nil)); len(got) != 0 {
		t.Fatalf("got %#v", got)
	}
	got = coreutils.CollectAllLines(mockStream([]string{"", "line2", "", "line4"}))
	if !reflect.DeepEqual(got, []string{"", "line2", "", "line4"}) {
		t.Fatalf("got %#v", got)
	}
}

func TestShouldStopAtMarkdownBlock(t *testing.T) {
	t.Run("returns false when current line is not closing backticks", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "content", "more content"})
		if coreutils.ShouldStopAtMarkdownBlock(state, 2) {
			t.Fatal("expected false")
		}
	})

	t.Run("handles simple nested markdown case", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "# Title", "```"})
		if !coreutils.ShouldStopAtMarkdownBlock(state, 2) {
			t.Fatal("expected true")
		}
	})

	t.Run("handles complex nested markdown with inner code blocks", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "# Title", "```javascript", "console.log('hello');", "```", "```"})
		if coreutils.ShouldStopAtMarkdownBlock(state, 4) {
			t.Fatal("expected false at inner closing")
		}
		if !coreutils.ShouldStopAtMarkdownBlock(state, 5) {
			t.Fatal("expected true at outer closing")
		}
	})

	t.Run("handles multiple bare backticks scenario", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "Content with ```inline code```", "```", "More content", "```"})
		if coreutils.ShouldStopAtMarkdownBlock(state, 2) {
			t.Fatal("expected false at index 2")
		}
		if !coreutils.ShouldStopAtMarkdownBlock(state, 4) {
			t.Fatal("expected true at index 4")
		}
	})
}

func TestShouldChangeLineAndStop(t *testing.T) {
	cases := []struct {
		name string
		line string
		want string
		ok   bool
	}{
		{"[/CODE] at start of line", "[/CODE]", "[/CODE]", true},
		{"[/CODE] with leading whitespace", "    [/CODE]", "    [/CODE]", true},
		{"partial line before [/CODE]", "some code [/CODE] more text", "some code", true},
		{"not triggered within quotes", `console.log("test [/CODE] end");`, "", false},
		{"not triggered in middle of identifier", `const var[/CODE]Name = "test";`, "", false},
		{"``` with trimStart", "    ```", "    ```", true},
		{"``` in middle of line", "console.log(\"test ``` end\");", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ShouldChangeLineAndStop(tc.line)
			if ok != tc.ok || (ok && got != tc.want) {
				t.Fatalf("got (%q,%v), want (%q,%v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestMarkdownBlockState(t *testing.T) {
	t.Run("initializes with correct state", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "content", "```", "more content", "```"})
		if state == nil {
			t.Fatal("state should not be nil")
		}
	})

	t.Run("correctly identifies bare backticks positions", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "```", "content", "```"})
		if state.ShouldStopAtPosition(1) {
			t.Fatal("expected false at 1")
		}
		if !state.ShouldStopAtPosition(3) {
			t.Fatal("expected true at 3")
		}
	})

	t.Run("maintains state across multiple calls", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "# Title", "```javascript", "console.log('test');", "```", "More content", "```"})
		if state.ShouldStopAtPosition(2) {
			t.Fatal("expected false at 2")
		}
		if state.ShouldStopAtPosition(4) {
			t.Fatal("expected false at 4")
		}
		if !state.ShouldStopAtPosition(6) {
			t.Fatal("expected true at 6")
		}
	})

	t.Run("handles complex nesting scenarios efficiently", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{
			"```markdown", "# Documentation", "```typescript", "interface Config {", "  name: string;", "}", "```", "", "```bash", "npm install", "```", "", "Final notes", "```",
		})
		if state.ShouldStopAtPosition(6) {
			t.Fatal("expected false at 6")
		}
		if state.ShouldStopAtPosition(10) {
			t.Fatal("expected false at 10")
		}
		if !state.ShouldStopAtPosition(13) {
			t.Fatal("expected true at 13")
		}
	})

	t.Run("handles non-backtick lines correctly", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "regular content", "```"})
		if state.ShouldStopAtPosition(1) {
			t.Fatal("expected false at 1")
		}
	})

	t.Run("handles empty lines and edge cases", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "", "```"})
		if state.ShouldStopAtPosition(1) {
			t.Fatal("expected false at 1")
		}
		if !state.ShouldStopAtPosition(2) {
			t.Fatal("expected true at 2")
		}
	})

	t.Run("resets nest count when reaching final bare backticks", func(t *testing.T) {
		state := coreutils.NewMarkdownBlockStateTracker([]string{"```markdown", "content", "```"})
		if !state.ShouldStopAtPosition(2) {
			t.Fatal("expected true at 2")
		}
	})
}

func TestShouldStopAtMarkdownBlockOptimization(t *testing.T) {
	allLines := make([]string, 100)
	for i := range allLines {
		switch {
		case i == 0:
			allLines[i] = "```markdown"
		case i == 99:
			allLines[i] = "```"
		case i%10 == 0:
			allLines[i] = "```javascript"
		case i%10 == 5:
			allLines[i] = "```"
		default:
			allLines[i] = "line " + itoa(i)
		}
	}
	state := coreutils.NewMarkdownBlockStateTracker(allLines)
	start := time.Now()
	for i := 10; i < 90; i += 10 {
		if strings.TrimSpace(allLines[i]) == "```" {
			coreutils.ShouldStopAtMarkdownBlock(state, i)
		}
	}
	if time.Since(start) >= 10*time.Millisecond {
		t.Fatalf("expected fast state caching, took %v", time.Since(start))
	}
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b [20]byte
	pos := len(b)
	for i > 0 {
		pos--
		b[pos] = byte('0' + i%10)
		i /= 10
	}
	return string(b[pos:])
}

func TestFilterCodeBlockLinesWithOptimizedMarkdownBlockState(t *testing.T) {
	t.Run("uses optimized state tracker for markdown files", func(t *testing.T) {
		got := collectStrings(FilterCodeBlockLines(mockStream([]string{"```markdown", "# Documentation", "```typescript", "const config = { name: 'test' };", "```", "Final notes", "```"}), "README.md"))
		want := []string{"# Documentation", "```typescript", "const config = { name: 'test' };", "```", "Final notes"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})

	t.Run("falls back to legacy behavior when no markdown nesting detected", func(t *testing.T) {
		got := collectStrings(FilterCodeBlockLines(mockStream([]string{"```typescript", "const x = 5;", "```"}), "script.ts"))
		if !reflect.DeepEqual(got, []string{"const x = 5;"}) {
			t.Fatalf("got %#v", got)
		}
	})

	t.Run("handles mixed markdown and code scenarios with optimization", func(t *testing.T) {
		got := collectStrings(FilterCodeBlockLines(mockStream([]string{"```md", "## API Reference", "", "```javascript", "async function fetchData() {", "  return await fetch('/api/data');", "}", "```", "", "Usage notes and more documentation.", "```"}), ""))
		want := []string{"## API Reference", "", "```javascript", "async function fetchData() {", "  return await fetch('/api/data');", "}", "```", "", "Usage notes and more documentation."}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	})
}

func TestValidatePatternInLine(t *testing.T) {
	cases := []struct {
		name       string
		line       string
		pattern    string
		wantValid  bool
		wantIndex  int
		wantBefore string
	}{
		{"pattern not found", "const x = 5;", "[/CODE]", false, -1, ""},
		{"preceded by non-whitespace", `const var[/CODE]Name = "test";`, "[/CODE]", false, 9, ""},
		{"inside double quotes", `console.log("test [/CODE] end");`, "[/CODE]", false, 18, ""},
		{"inside single quotes", "const message = 'test [/CODE] end';", "[/CODE]", false, 22, ""},
		{"properly separated by whitespace", "some code [/CODE] more text", "[/CODE]", true, 10, "some code "},
		{"at start of line", "[/CODE]", "[/CODE]", true, 0, ""},
		{"only whitespace before", "    [/CODE]", "[/CODE]", true, 4, "    "},
		{"unclosed quote invalid", `const x = "unclosed quote [/CODE]`, "[/CODE]", false, 26, ""},
		{"different pattern end of file", "# End of file. Done", "# End of file.", true, 0, ""},
		{"different pattern backticks", "    ```", "```", true, 4, "    "},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ValidatePatternInLine(tc.line, tc.pattern)
			if got.IsValid != tc.wantValid || got.PatternIndex != tc.wantIndex {
				t.Fatalf("got %+v, want valid=%v index=%d before=%q", got, tc.wantValid, tc.wantIndex, tc.wantBefore)
			}
			if tc.wantValid && got.BeforePattern != tc.wantBefore {
				t.Fatalf("before pattern got %q, want %q", got.BeforePattern, tc.wantBefore)
			}
		})
	}
}
