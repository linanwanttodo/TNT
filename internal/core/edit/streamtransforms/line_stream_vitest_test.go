// 测试：行流变换器的过滤、截断与 markdown 跟踪行为。
//
// 来源：core/edit/streamTransforms/lineStream.vitest.ts
package streamtransforms

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

func TestAvoidPathLine(t *testing.T) {
	got := collectLines(AvoidPathLine(linesSeq([]string{
		"// Path: src/index.ts",
		"const x = 5;",
		"//",
		"console.log(x);",
	}), "//"))
	want := []string{"const x = 5;", "//", "console.log(x);"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestAvoidEmptyComments(t *testing.T) {
	got := collectLines(AvoidEmptyComments(linesSeq([]string{
		"// Path: src/index.ts",
		"const x = 5;",
		"//",
		"console.log(x);",
	}), "//"))
	want := []string{"// Path: src/index.ts", "const x = 5;", "console.log(x);"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestStreamWithNewLines(t *testing.T) {
	got := collectLines(StreamWithNewLines(linesSeq([]string{"line1", "line2", "line3"})))
	want := []string{"line1", "\n", "line2", "\n", "line3"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestLineIsRepeated(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"const x = 5;", "const x = 6;", true},
		{"const x = 5;", "let y = 10;", false},
		{"x=5", "x=6", false},
	}
	for _, tc := range cases {
		if LineIsRepeated(tc.a, tc.b) != tc.want {
			t.Errorf("LineIsRepeated(%q, %q) = %v, want %v", tc.a, tc.b, !tc.want, tc.want)
		}
	}
}

func TestStopAtSimilarLine(t *testing.T) {
	t.Run("stops at exact same line", func(t *testing.T) {
		stopped := 0
		got := collectLines(StopAtSimilarLine(linesSeq([]string{
			"console.log();", "const y = () => {};", "const x = 6",
		}), "const x = 6", func() { stopped++ }))
		want := []string{"console.log();", "const y = () => {};"}
		if !reflect.DeepEqual(got, want) || stopped != 1 {
			t.Fatalf("got %#v stopped=%d, want %#v stopped=1", got, stopped, want)
		}
	})
	t.Run("stops at similar line", func(t *testing.T) {
		stopped := 0
		got := collectLines(StopAtSimilarLine(linesSeq([]string{
			"console.log();", "const y = () => {};", "const x = 6;",
		}), "a"+"const x = 6;", func() { stopped++ }))
		want := []string{"console.log();", "const y = () => {};"}
		if !reflect.DeepEqual(got, want) || stopped != 1 {
			t.Fatalf("got %#v stopped=%d, want %#v stopped=1", got, stopped, want)
		}
	})
	t.Run("continues on bracket ending lines", func(t *testing.T) {
		stopped := 0
		input := []string{" if (x > 0) {", "   console.log(x);", " }"}
		got := collectLines(StopAtSimilarLine(linesSeq(input), "}", func() { stopped++ }))
		if !reflect.DeepEqual(got, input) || stopped != 0 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
}

func TestStopAtLines(t *testing.T) {
	t.Run("stop at specified lines", func(t *testing.T) {
		stopped := 0
		got := collectLines(StopAtLines(linesSeq([]string{
			"const x = 5;", "let y = 10;", LinesToStopAt[0], "const z = 15;",
		}), func() { stopped++ }))
		want := []string{"const x = 5;", "let y = 10;"}
		if !reflect.DeepEqual(got, want) || stopped != 1 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
	t.Run("stop at lines with leading whitespace", func(t *testing.T) {
		stopped := 0
		got := collectLines(StopAtLines(linesSeq([]string{
			"const x = 5;", "let y = 10;", "    " + LinesToStopAt[0], "const z = 15;",
		}), func() { stopped++ }))
		want := []string{"const x = 5;", "let y = 10;"}
		if !reflect.DeepEqual(got, want) || stopped != 1 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
	t.Run("not stop inside double quotes", func(t *testing.T) {
		stopped := 0
		input := []string{"const x = 5;", `console.log("# End of file. not really");`, "let y = 10;", "const z = 15;"}
		got := collectLines(StopAtLines(linesSeq(input), func() { stopped++ }))
		if !reflect.DeepEqual(got, input) || stopped != 0 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
	t.Run("not stop inside single quotes", func(t *testing.T) {
		stopped := 0
		input := []string{"const x = 5;", "const message = '# End of file. not really';", "let y = 10;"}
		got := collectLines(StopAtLines(linesSeq(input), func() { stopped++ }))
		if !reflect.DeepEqual(got, input) || stopped != 0 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
	t.Run("not stop when part of larger text", func(t *testing.T) {
		stopped := 0
		input := []string{"const x = 5;", "// This function stops<STOP EDITING HERE>after processing", "let y = 10;"}
		got := collectLines(StopAtLines(linesSeq(input), func() { stopped++ }))
		if !reflect.DeepEqual(got, input) || stopped != 0 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
	t.Run("stop when at start of content", func(t *testing.T) {
		stopped := 0
		got := collectLines(StopAtLines(linesSeq([]string{
			"const x = 5;", "let y = 10;", "# End of file. Done here", "const z = 15;",
		}), func() { stopped++ }))
		want := []string{"const x = 5;", "let y = 10;"}
		if !reflect.DeepEqual(got, want) || stopped != 1 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
}

func TestSkipPrefixesAndLines(t *testing.T) {
	got := collectLines(SkipPrefixes(linesSeq([]string{PrefixesToSkip[0] + "const x = 5;", "let y = 10;"})))
	want := []string{"const x = 5;", "let y = 10;"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("skipPrefixes got %#v", got)
	}

	got = collectLines(SkipLines(linesSeq([]string{LinesToSkip[0] + "const x = 5;", "let y = 10;"})))
	want = []string{"let y = 10;"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("skipLines got %#v", got)
	}
}

func TestFilterEnglishLinesAtStart(t *testing.T) {
	cases := []struct {
		name  string
		input []string
		want  []string
	}{
		{"skip initial empty line", []string{"", "const x = 5;", "let y = 10;"}, []string{"const x = 5;", "let y = 10;"}},
		{"filter English first line", []string{EnglishStartPhrases[0], "let y = 10;"}, []string{"let y = 10;"}},
		{"not filter code first line", []string{"const x = 5;", "let y = 10;"}, []string{"const x = 5;", "let y = 10;"}},
		{"filter empty newline after English", []string{EnglishStartPhrases[0], "", "const x = 5;"}, []string{"const x = 5;"}},
		{"filter non-keyword semicolon sentence", []string{"a" + CodeKeywordsEndingInSemicolon[0] + ":", "const x = 5;"}, []string{"const x = 5;"}},
		{"keep keyword semicolon sentence", []string{CodeKeywordsEndingInSemicolon[0] + ":", "const x = 5;"}, []string{CodeKeywordsEndingInSemicolon[0] + ":", "const x = 5;"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collectLines(FilterEnglishLinesAtStart(linesSeq(tc.input)))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestFilterEnglishLinesAtEnd(t *testing.T) {
	got := collectLines(FilterEnglishLinesAtEnd(linesSeq([]string{"const x = 5;", "```", EnglishPostPhrases[0]})))
	want := []string{"const x = 5;", "```"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestFixCodeLlamaFirstLineIndentation(t *testing.T) {
	got := collectLines(FixCodeLlamaFirstLineIndentation(linesSeq([]string{"  const x = 5;", "let y = 10;"})))
	want := []string{"const x = 5;", "let y = 10;"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestFilterLeadingAndTrailingNewLineInsertion(t *testing.T) {
	seq := func(lines []core.DiffLine) []core.DiffLine {
		out := []core.DiffLine{}
		for line := range FilterLeadingAndTrailingNewLineInsertion(func(yield func(core.DiffLine) bool) {
			for _, l := range lines {
				if !yield(l) {
					return
				}
			}
		}) {
			out = append(out, line)
		}
		return out
	}
	newLine := func(line string) core.DiffLine {
		return core.DiffLine{DiffObject: core.DiffObject{Type: "new"}, Line: line}
	}
	oldLine := func(line string) core.DiffLine {
		return core.DiffLine{DiffObject: core.DiffObject{Type: "old"}, Line: line}
	}

	cases := []struct {
		name  string
		input []core.DiffLine
		want  []core.DiffLine
	}{
		{
			"ignore useless new first lines",
			[]core.DiffLine{newLine(UselessLines[0]), newLine("const x = 5;")},
			[]core.DiffLine{newLine("const x = 5;")},
		},
		{
			"preserve newline chars in old lines",
			[]core.DiffLine{newLine("const x = 5;"), oldLine("let y = 10;"), oldLine(""), newLine("const z = 15;")},
			[]core.DiffLine{newLine("const x = 5;"), oldLine("let y = 10;"), oldLine(""), newLine("const z = 15;")},
		},
		{
			"filter leading and trailing new line insertions",
			[]core.DiffLine{newLine(""), newLine("const x = 5;"), newLine("let y = 10;"), newLine("")},
			[]core.DiffLine{newLine("const x = 5;"), newLine("let y = 10;")},
		},
		{
			"buffer newline and render between lines",
			[]core.DiffLine{newLine("const x = 5;"), newLine(""), newLine("let y = 10;")},
			[]core.DiffLine{newLine("const x = 5;"), newLine(""), newLine("let y = 10;")},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := seq(tc.input)
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestStopAtRepeatingLines(t *testing.T) {
	t.Run("non-repeating lines pass", func(t *testing.T) {
		stopped := 0
		input := []string{"const x = 5;", "let y = 10;", "const z = 15;"}
		got := collectLines(StopAtRepeatingLines(linesSeq(input), func() { stopped++ }))
		if !reflect.DeepEqual(got, input) || stopped != 0 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
	t.Run("stops at repeating lines", func(t *testing.T) {
		stopped := 0
		got := collectLines(StopAtRepeatingLines(linesSeq([]string{
			"const x = 5;", "let y = 10;", "let y = 10;", "let y = 10;", "const z = 15;",
		}), func() { stopped++ }))
		want := []string{"const x = 5;", "let y = 10;"}
		if !reflect.DeepEqual(got, want) || stopped != 1 {
			t.Fatalf("got %#v stopped=%d", got, stopped)
		}
	})
}

func TestHasNestedMarkdownBlocks(t *testing.T) {
	cases := []struct {
		line, filepath string
		want           bool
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
		if got := HasNestedMarkdownBlocks(tc.line, tc.filepath); got != tc.want {
			t.Errorf("HasNestedMarkdownBlocks(%q, %q) = %v, want %v", tc.line, tc.filepath, got, tc.want)
		}
	}
}

func TestCollectAllLines(t *testing.T) {
	cases := []struct {
		name  string
		input []string
		want  []string
	}{
		{"all lines", []string{"line1", "line2", "line3"}, []string{"line1", "line2", "line3"}},
		{"empty stream", []string{}, []string{}},
		{"empty lines", []string{"", "line2", "", "line4"}, []string{"", "line2", "", "line4"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := utils.CollectAllLines(linesSeq(tc.input))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}

func TestShouldStopAtMarkdownBlock(t *testing.T) {
	tracker := utils.NewMarkdownBlockStateTracker([]string{"```markdown", "content", "more content"})
	if utils.ShouldStopAtMarkdownBlock(tracker, 2) {
		t.Error("expected false for non-closing line")
	}

	tracker = utils.NewMarkdownBlockStateTracker([]string{"```markdown", "# Title", "```"})
	if !utils.ShouldStopAtMarkdownBlock(tracker, 2) {
		t.Error("expected true for simple nested markdown closing")
	}

	tracker = utils.NewMarkdownBlockStateTracker([]string{
		"```markdown", "# Title", "```javascript", "console.log('hello');", "```", "```",
	})
	if utils.ShouldStopAtMarkdownBlock(tracker, 4) {
		t.Error("expected false for inner closing")
	}
	if !utils.ShouldStopAtMarkdownBlock(tracker, 5) {
		t.Error("expected true for outer closing")
	}

	tracker = utils.NewMarkdownBlockStateTracker([]string{
		"```markdown", "Content with ```inline code```", "```", "More content", "```",
	})
	if utils.ShouldStopAtMarkdownBlock(tracker, 2) {
		t.Error("expected false at index 2")
	}
	if !utils.ShouldStopAtMarkdownBlock(tracker, 4) {
		t.Error("expected true at index 4")
	}
}

func TestMarkdownBlockStateTracker(t *testing.T) {
	t.Run("bare backticks positions", func(t *testing.T) {
		state := utils.NewMarkdownBlockStateTracker([]string{"```markdown", "```", "content", "```"})
		if state.ShouldStopAtPosition(1) {
			t.Error("position 1 should not stop")
		}
		if !state.ShouldStopAtPosition(3) {
			t.Error("position 3 should stop")
		}
	})
	t.Run("state across calls", func(t *testing.T) {
		state := utils.NewMarkdownBlockStateTracker([]string{
			"```markdown", "# Title", "```javascript", "console.log('test');", "```", "More content", "```",
		})
		if state.ShouldStopAtPosition(2) {
			t.Error("position 2 should not stop")
		}
		if state.ShouldStopAtPosition(4) {
			t.Error("position 4 should not stop")
		}
		if !state.ShouldStopAtPosition(6) {
			t.Error("position 6 should stop")
		}
	})
	t.Run("complex nesting", func(t *testing.T) {
		state := utils.NewMarkdownBlockStateTracker([]string{
			"```markdown", "# Documentation", "```typescript", "interface Config {", "  name: string;", "}",
			"```", "", "```bash", "npm install", "```", "", "Final notes", "```",
		})
		if state.ShouldStopAtPosition(6) {
			t.Error("position 6 should not stop")
		}
		if state.ShouldStopAtPosition(10) {
			t.Error("position 10 should not stop")
		}
		if !state.ShouldStopAtPosition(13) {
			t.Error("position 13 should stop")
		}
	})
	t.Run("non-backtick lines", func(t *testing.T) {
		state := utils.NewMarkdownBlockStateTracker([]string{"```markdown", "regular content", "```"})
		if state.ShouldStopAtPosition(1) {
			t.Error("position 1 should not stop")
		}
	})
	t.Run("empty lines", func(t *testing.T) {
		state := utils.NewMarkdownBlockStateTracker([]string{"```markdown", "", "```"})
		if state.ShouldStopAtPosition(1) {
			t.Error("position 1 should not stop")
		}
		if !state.ShouldStopAtPosition(2) {
			t.Error("position 2 should stop")
		}
	})
}

func TestShouldChangeLineAndStop(t *testing.T) {
	cases := []struct {
		line       string
		wantLine   string
		wantChange bool
	}{
		{"[/CODE]", "[/CODE]", true},
		{"    [/CODE]", "    [/CODE]", true},
		{"some code [/CODE] more text", "some code", true},
		{"console.log(\"test [/CODE] end\");", "", false},
		{"const var[/CODE]Name = \"test\";", "", false},
		{"    ```", "    ```", true},
		{"console.log(\"test ``` end\");", "", false},
	}
	for _, tc := range cases {
		gotLine, changed := ShouldChangeLineAndStop(tc.line)
		if changed != tc.wantChange || gotLine != tc.wantLine {
			t.Errorf("ShouldChangeLineAndStop(%q) = (%q, %v), want (%q, %v)", tc.line, gotLine, changed, tc.wantLine, tc.wantChange)
		}
	}
}

func TestValidatePatternInLine(t *testing.T) {
	t.Run("not found", func(t *testing.T) {
		result := coreutils.ValidatePatternInLine("const x = 5;", "[/CODE]")
		if result.IsValid || result.PatternIndex != -1 || result.BeforePattern != "" {
			t.Fatalf("unexpected %+v", result)
		}
	})
	t.Run("preceded by non-whitespace", func(t *testing.T) {
		result := coreutils.ValidatePatternInLine(`const var[/CODE]Name = "test";`, "[/CODE]")
		if result.IsValid || result.PatternIndex != 9 {
			t.Fatalf("unexpected %+v", result)
		}
	})
	t.Run("inside double quotes", func(t *testing.T) {
		result := coreutils.ValidatePatternInLine(`console.log("test [/CODE] end");`, "[/CODE]")
		if result.IsValid || result.PatternIndex != 18 {
			t.Fatalf("unexpected %+v", result)
		}
	})
	t.Run("inside single quotes", func(t *testing.T) {
		result := coreutils.ValidatePatternInLine("const message = 'test [/CODE] end';", "[/CODE]")
		if result.IsValid || result.PatternIndex != 22 {
			t.Fatalf("unexpected %+v", result)
		}
	})
	t.Run("properly separated by whitespace", func(t *testing.T) {
		result := coreutils.ValidatePatternInLine("some code [/CODE] more text", "[/CODE]")
		if !result.IsValid || result.PatternIndex != 10 || result.BeforePattern != "some code " {
			t.Fatalf("unexpected %+v", result)
		}
	})
	t.Run("at start of line", func(t *testing.T) {
		result := coreutils.ValidatePatternInLine("[/CODE]", "[/CODE]")
		if !result.IsValid || result.PatternIndex != 0 || result.BeforePattern != "" {
			t.Fatalf("unexpected %+v", result)
		}
	})
	t.Run("whitespace before pattern", func(t *testing.T) {
		result := coreutils.ValidatePatternInLine("    [/CODE]", "[/CODE]")
		if !result.IsValid || result.PatternIndex != 4 || result.BeforePattern != "    " {
			t.Fatalf("unexpected %+v", result)
		}
	})
	t.Run("quote scenarios", func(t *testing.T) {
		result1 := coreutils.ValidatePatternInLine(`const x = "unclosed quote [/CODE]`, "[/CODE]")
		if result1.IsValid {
			t.Fatal("unmatched quote should be invalid")
		}
		result2 := coreutils.ValidatePatternInLine(`const x = "closed"; [/CODE]`, "[/CODE]")
		if !result2.IsValid {
			t.Fatal("matched quotes should be valid")
		}
	})
	t.Run("different patterns", func(t *testing.T) {
		if r := coreutils.ValidatePatternInLine("# End of file. Done", "# End of file."); !r.IsValid {
			t.Fatal("expected valid")
		}
		if r := coreutils.ValidatePatternInLine("    ```", "```"); !r.IsValid {
			t.Fatal("expected valid")
		}
	})
}

func TestFilterCodeBlockLinesOptimizedMarkdown(t *testing.T) {
	cases := []struct {
		name     string
		input    []string
		filepath string
		want     []string
	}{
		{
			"optimized state tracker for markdown files",
			[]string{"```markdown", "# Documentation", "```typescript", "const config = { name: 'test' };", "```", "Final notes", "```"},
			"README.md",
			[]string{"# Documentation", "```typescript", "const config = { name: 'test' };", "```", "Final notes"},
		},
		{
			"legacy behavior without markdown nesting",
			[]string{"```typescript", "const x = 5;", "```"},
			"script.ts",
			[]string{"const x = 5;"},
		},
		{
			"mixed markdown and code",
			[]string{"```md", "## API Reference", "", "```javascript", "async function fetchData() {", "  return await fetch('/api/data');", "}", "```", "", "Usage notes and more documentation.", "```"},
			"",
			[]string{"## API Reference", "", "```javascript", "async function fetchData() {", "  return await fetch('/api/data');", "}", "```", "", "Usage notes and more documentation."},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := collectLines(FilterCodeBlockLines(linesSeq(tc.input), tc.filepath))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %#v, want %#v", got, tc.want)
			}
		})
	}
}
