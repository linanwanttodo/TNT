// 着色差异渲染测试：新增/删除/上下文行、词级替换、空差异、长差异截断与内容完整性。
//
// 来源：extensions/cli/src/ui/ColoredDiff.test.ts
package ui

import (
	"strconv"
	"strings"
	"testing"
)

func tnt250ColoredFrame(diffContent string, opts *ColoredDiffOptions) string {
	return RenderColoredDiff(diffContent, opts)
}

func TestTNT250ColoredDiff(t *testing.T) {
	t.Run("renders simple line additions", func(t *testing.T) {
		diffContent := "@@ -1,3 +1,4 @@\n function hello() {\n+  console.log(\"added line\");\n   return \"world\";\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		if !strings.Contains(frame, `console.log("added line")`) || !strings.Contains(frame, "+") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("renders simple line deletions", func(t *testing.T) {
		diffContent := "@@ -1,4 +1,3 @@\n function hello() {\n-  console.log(\"removed line\");\n   return \"world\";\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		if !strings.Contains(frame, `console.log("removed line")`) || !strings.Contains(frame, "-") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("renders context lines", func(t *testing.T) {
		diffContent := "@@ -1,4 +1,4 @@\n function hello() {\n-  console.log(\"old\");\n+  console.log(\"new\");\n   return \"world\";\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		if !strings.Contains(frame, "function hello()") || !strings.Contains(frame, `return "world"`) {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("renders word-level diffs for modified lines", func(t *testing.T) {
		diffContent := "@@ -1,3 +1,3 @@\n function hello() {\n-  return \"old text\";\n+  return \"new text\";\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		for _, want := range []string{`return "`, `text"`, "-", "+"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("handles empty diff content", func(t *testing.T) {
		frame := tnt250ColoredFrame("", nil)
		if !strings.Contains(frame, "No changes detected") {
			t.Fatalf("unexpected frame: %q", frame)
		}
	})

	t.Run("truncates long diffs", func(t *testing.T) {
		lines := make([]string, 0, 20)
		for i := 1; i <= 20; i++ {
			lines = append(lines, "+  line "+strconv.Itoa(i))
		}
		diffContent := "@@ -1,1 +1,20 @@\n function hello() {\n" + strings.Join(lines, "\n") + "\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		if !strings.Contains(frame, "more lines") {
			t.Fatalf("unexpected frame:\n%s", frame)
		}
	})

	t.Run("handles mixed add/delete groups for word-level diffing", func(t *testing.T) {
		diffContent := "@@ -1,4 +1,4 @@\n function hello() {\n-  const x = \"old value\";\n-  const y = \"another old\";\n+  const x = \"new value\";  \n+  const y = \"another new\";\n   return x + y;\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		for _, want := range []string{`const x = "`, `value"`, `const y = "another`} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("handles single-type changes without word-level diffing", func(t *testing.T) {
		diffContent := "@@ -1,3 +1,4 @@\n function hello() {\n+  console.log(\"new line 1\");\n+  console.log(\"new line 2\");\n   return \"world\";\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		for _, want := range []string{`console.log("new line 1")`, `console.log("new line 2")`, "+"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("text content matches expected diff output ignoring styling", func(t *testing.T) {
		diffContent := "@@ -1,4 +1,4 @@\n function hello() {\n-  return \"old text\";\n+  return \"new text\";\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		for _, want := range []string{"function hello()", "- ", "+ ", `return "`, `text"`, "old", "new"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		if count := strings.Count(frame, `return "`); count < 2 {
			t.Fatalf("return lines count = %d, want >= 2", count)
		}
	})

	t.Run("word-level diff preserves all original content", func(t *testing.T) {
		diffContent := "@@ -1,3 +1,3 @@\n const x = 1;\n-const y = \"hello world\";\n+const y = \"hello universe\";\n const z = 3;"
		frame := tnt250ColoredFrame(diffContent, nil)
		for _, want := range []string{"const x = 1", "const z = 3", "hello", "world", "universe", `const y = "`, "- ", "+ "} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("complex word-level diff maintains content integrity", func(t *testing.T) {
		diffContent := "@@ -1,5 +1,5 @@\n function calculate() {\n-  const result = oldFunction(a, b);\n-  return result.value;\n+  const result = newFunction(a, b, c);\n+  return result.data;\n }"
		frame := tnt250ColoredFrame(diffContent, nil)
		for _, want := range []string{"function calculate()", "const result", "oldFunction", "newFunction", "(a, b)", "(a, b, c)", "return", "result", "value", "data", "- ", "+ "} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})
}
