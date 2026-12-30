// Markdown 表格测试：管道表格渲染为对齐网格、单元格保留字面行内语法、普通散文不受影响。
//
// 来源：extensions/cli/src/ui/MarkdownRenderer.table.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"
)

func TestTNT250MarkdownTables(t *testing.T) {
	t.Run("renders a pipe table as an aligned grid with a header rule", func(t *testing.T) {
		content := strings.Join([]string{
			"| 文件 | 大小 | 内容猜测 |",
			"|---|---|---|",
			"| 实验1熟悉实验环境.docx | 3.2MB | 实验一相关材料 |",
			"| 实验一报告.md | 13KB | 同上报告的 Markdown 版 |",
		}, "\n")
		frame := tnt250MDPlain(tnt250MDOf(content))
		for _, want := range []string{"┌", "│ 文件", "实验1熟悉实验环境.docx", "3.2MB", "└"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		if regexp.MustCompile(`\|---`).MatchString(frame) {
			t.Fatalf("delimiter row leaked:\n%s", frame)
		}
	})

	t.Run("keeps inline patterns out of the table cells", func(t *testing.T) {
		content := strings.Join([]string{
			"| 名字 | 备注 |",
			"|---|---|",
			"| **粗体** | `code` |",
		}, "\n")
		frame := tnt250MDPlain(tnt250MDOf(content))
		if !strings.Contains(frame, "**粗体**") {
			t.Fatalf("frame:\n%s", frame)
		}
	})

	t.Run("leaves ordinary prose untouched", func(t *testing.T) {
		frame := tnt250MDPlain(tnt250MDOf("hello | world"))
		if !strings.Contains(frame, "hello | world") || strings.Contains(frame, "┌") {
			t.Fatalf("frame:\n%s", frame)
		}
	})
}
