// streamtransforms 自检：代码块过滤、停止短语、相似行截断等核心流变换。
// 来源：core/utils/streamTransforms/{filterCodeBlock,lineStream}.ts
package streamtransforms

import (
	"slices"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func seqOfLines(lines ...string) LineStream {
	return func(yield func(string) bool) {
		for _, line := range lines {
			if !yield(line) {
				return
			}
		}
	}
}

func collectLines(stream LineStream) []string {
	var out []string
	for line := range stream {
		out = append(out, line)
	}
	return out
}

func TestFilterCodeBlockLinesRemovesOuterFence(t *testing.T) {
	got := collectLines(FilterCodeBlockLines(seqOfLines(
		"```go",
		"func main() {",
		"  // nested ``` keeps going",
		"  fmt.Println(\"hi\")",
		"}",
		"```",
		"trailing text",
	), "main.go"))
	want := []string{
		"func main() {",
		"  // nested ``` keeps going",
		"  fmt.Println(\"hi\")",
		"}",
	}
	// TS 逻辑：首个围栏被跳过，遇到独立 ``` 结束围栏时直接停止，后续内容不产出。
	if !slices.Equal(got, want) {
		t.Fatalf("FilterCodeBlockLines = %v, want %v", got, want)
	}

	// 没有嵌套围栏时，结束围栏被吞掉，后续行也不再产出。
	simple := collectLines(FilterCodeBlockLines(seqOfLines(
		"[CODE]",
		"const a = 1;",
		"</CODE> placeholder",
		"```",
		"extra",
	), ""))
	if !slices.Equal(simple, []string{"const a = 1;", "</CODE> placeholder"}) {
		t.Fatalf("FilterCodeBlockLines simple = %v", simple)
	}
}

func TestStopAtLinesStopsOnLogicalStart(t *testing.T) {
	fullStopCalled := false
	fullStop := func() { fullStopCalled = true }

	got := collectLines(StopAtLines(seqOfLines(
		"const a = 1;",
		"```js",
		"after",
	), fullStop))
	if !slices.Equal(got, []string{"const a = 1;"}) || !fullStopCalled {
		t.Fatalf("StopAtLines = %v, fullStop=%v", got, fullStopCalled)
	}
}

func TestStopAtSimilarLineStopsOnRepeatedLine(t *testing.T) {
	fullStopCalled := false
	got := collectLines(StopAtSimilarLine(seqOfLines(
		"alpha",
		"beta",
		"return computeValue = result",
		"tail",
	), "return computeValue = result", func() { fullStopCalled = true }))

	if !fullStopCalled {
		t.Fatalf("遇到相同行应调用 fullStop")
	}
	if !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Fatalf("StopAtSimilarLine = %v", got)
	}

	// 括号结尾的基准行允许原样产出相同 trim 行，不触发停止。
	stopped := false
	got = collectLines(StopAtSimilarLine(seqOfLines(
		"  }",
		"  }",
		"more",
	), "}", func() { stopped = true }))
	if stopped {
		t.Fatalf("括号结尾的基准行不应触发停止")
	}
	if !slices.Equal(got, []string{"  }", "  }", "more"}) {
		t.Fatalf("StopAtSimilarLine bracket = %v", got)
	}
}

func TestStopAtRepeatingLines(t *testing.T) {
	fullStopCalled := false
	got := collectLines(StopAtRepeatingLines(seqOfLines("same", "same", "same", "same", "other"), func() {
		fullStopCalled = true
	}))
	if !fullStopCalled || !slices.Equal(got, []string{"same"}) {
		t.Fatalf("StopAtRepeatingLines = %v, fullStop=%v", got, fullStopCalled)
	}
}

func TestLineIsRepeatedThreshold(t *testing.T) {
	if LineIsRepeated("abc", "abc") {
		t.Fatalf("长度不足 5 的行不算重复")
	}
	if !LineIsRepeated("  hello world", "hello world ") {
		t.Fatalf("仅空白差异应算重复")
	}
	if LineIsRepeated("completely different", "another string here") {
		t.Fatalf("差异大的行不应算重复")
	}
}

func TestValidatePatternInLine(t *testing.T) {
	// 位于引号内：不合法。
	quoted := ValidatePatternInLine(`const s = "[/CODE]";`, "[/CODE]")
	if quoted.IsValid {
		t.Fatalf("引号内的 pattern 不应视为合法")
	}
	// 前面紧贴标识符字符：不合法。
	attached := ValidatePatternInLine("foo[/CODE]", "[/CODE]")
	if attached.IsValid {
		t.Fatalf("紧贴标识符的 pattern 不应视为合法")
	}
	// 空白分隔：合法。
	valid := ValidatePatternInLine("  [/CODE]", "[/CODE]")
	if !valid.IsValid || !strings.HasPrefix(valid.BeforePattern, "  ") {
		t.Fatalf("合法 pattern 校验失败：%+v", valid)
	}
}

func TestShouldChangeLineAndStop(t *testing.T) {
	if line, ok := ShouldChangeLineAndStop("```"); !ok || line != "```" {
		t.Fatalf("围栏行应返回原行：%q %v", line, ok)
	}
	if line, ok := ShouldChangeLineAndStop("[/CODE]"); !ok || line != "[/CODE]" {
		t.Fatalf("纯停止标记应返回原行：%q %v", line, ok)
	}
	if line, ok := ShouldChangeLineAndStop("x := 1 [/CODE]"); !ok || line != "x := 1" {
		t.Fatalf("带内容行应返回前缀：%q %v", line, ok)
	}
	if _, ok := ShouldChangeLineAndStop("x := 1"); ok {
		t.Fatalf("普通行不应命中")
	}
}

func TestFilterLeadingAndTrailingNewLineInsertion(t *testing.T) {
	diffSeq := func(yield func(core.DiffLine) bool) {
		lines := []core.DiffLine{
			{DiffObject: core.DiffObject{Type: "new"}, Line: ""},
			{DiffObject: core.DiffObject{Type: "new"}, Line: "a"},
			{DiffObject: core.DiffObject{Type: "new"}, Line: ""},
			{DiffObject: core.DiffObject{Type: "new"}, Line: "b"},
			{DiffObject: core.DiffObject{Type: "new"}, Line: ""},
		}
		for _, l := range lines {
			if !yield(l) {
				return
			}
		}
	}
	var got []string
	for l := range FilterLeadingAndTrailingNewLineInsertion(diffSeq) {
		if l.Line == "" {
			got = append(got, "<blank>")
		} else {
			got = append(got, l.Line)
		}
	}
	// 开头空行被丢弃；中间空行在遇到非空插入时刷出；结尾空行留待后续（TS 行为）。
	if !slices.Equal(got, []string{"a", "<blank>", "b"}) {
		t.Fatalf("diff 过滤结果 = %v", got)
	}
}
