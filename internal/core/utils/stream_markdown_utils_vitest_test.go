// streamMarkdownUtils 行为测试：块嵌套状态与 markdown 围栏停止位置。
// 来源：core/utils/streamMarkdownUtils.vitest.ts
package utils

import (
	"iter"
	"slices"
	"testing"
)

func testLinesSeq(lines ...string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, line := range lines {
			if !yield(line) {
				return
			}
		}
	}
}

func testCollectLines(seq iter.Seq[string]) []string {
	var out []string
	for line := range seq {
		out = append(out, line)
	}
	return out
}

func TestProcessBlockNestingCorrectlyHandlesStartingBlocks(t *testing.T) {
	shouldRemoveLineBeforeStart := func(line string) bool {
		return line == "[CODE]" || line == "```"
	}

	result1New, result1Skip := ProcessBlockNesting("[CODE]", false, shouldRemoveLineBeforeStart)
	if result1New != false || result1Skip != true {
		t.Fatalf("未见到首个围栏且行应被删除：期望 (false, true)，得到 (%v, %v)", result1New, result1Skip)
	}

	result2New, result2Skip := ProcessBlockNesting("normal code", false, shouldRemoveLineBeforeStart)
	if result2New != true || result2Skip != false {
		t.Fatalf("未见到首个围栏且行应保留：期望 (true, false)，得到 (%v, %v)", result2New, result2Skip)
	}

	result3New, result3Skip := ProcessBlockNesting("more code", true, shouldRemoveLineBeforeStart)
	if result3New != true || result3Skip != false {
		t.Fatalf("已见到首个围栏：期望 (true, false)，得到 (%v, %v)", result3New, result3Skip)
	}
}

func TestStopAtLinesWithMarkdownSupportHandlesNonMarkdownFiles(t *testing.T) {
	collected := testCollectLines(StopAtLinesWithMarkdownSupport(
		testLinesSeq("line 1", "line 2", "```", "line 4"),
		"test.js",
	))
	if !slices.Equal(collected, []string{"line 1", "line 2"}) {
		t.Fatalf("非 markdown 文件应在围栏处停止，得到 %v", collected)
	}
}

func TestStopAtLinesWithMarkdownSupportHandlesMarkdownFilesWithNoNestedBlocks(t *testing.T) {
	collected := testCollectLines(StopAtLinesWithMarkdownSupport(
		testLinesSeq(
			"Some markdown text",
			"",
			"```javascript",
			"function test() {",
			"  return true;",
			"}",
			"```",
			"More text",
		),
		"test.md",
	))
	want := []string{
		"Some markdown text",
		"",
		"```javascript",
		"function test() {",
		"  return true;",
		"}",
	}
	if !slices.Equal(collected, want) {
		t.Fatalf("应停在独立 ``` 行，得到 %v", collected)
	}
}
