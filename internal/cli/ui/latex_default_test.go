// 默认 LaTeX 开关的渲染测试，对应 TS 的 latex.default.test.tsx。
//
// TS 测试渲染 React 的 MarkdownRenderer / MemoizedMessage；Go 侧渲染组件
// 属于 19 批，这里直接断言其消费的 RenderLatexInText 与默认模式行为等价。
//
// 来源：extensions/cli/src/ui/latex.default.test.tsx
package ui

import (
	"strings"
	"testing"
)

func TestLatexDefaultMode(t *testing.T) {
	origReader := readLatexMathSetting
	t.Cleanup(func() {
		ResetLatexMathForTests()
		readLatexMathSetting = origReader
	})

	t.Run("renders a dollar expression without any command", func(t *testing.T) {
		ResetLatexMathForTests()
		readLatexMathSetting = func() (string, bool) { return "", false }
		if !IsLatexMathEnabled() {
			t.Fatal("expected default on")
		}
		frame := RenderLatexInText("The count is $n + 1$ here.")
		if !strings.Contains(frame, "n + 1") {
			t.Fatalf("missing math: %q", frame)
		}
		if strings.Contains(frame, "$n") {
			t.Fatalf("dollars kept: %q", frame)
		}
	})

	t.Run("renders the expression as the streaming answer completes", func(t *testing.T) {
		ResetLatexMathForTests()
		readLatexMathSetting = func() (string, bool) { return "", false }
		// 流式未闭合时保持原文。
		if got := RenderLatexInText("We have $n ="); !strings.Contains(got, "$n =") {
			t.Fatalf("streaming frame: %q", got)
		}
		frame := RenderLatexInText("We have $n = 2$ items.")
		if !strings.Contains(frame, "n = 2") {
			t.Fatalf("missing math: %q", frame)
		}
		if strings.Contains(frame, "$n") {
			t.Fatalf("dollars kept: %q", frame)
		}
	})
}
