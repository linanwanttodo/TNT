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
		if strings.Count(frame, "├") != 2 {
			t.Fatalf("body rows should be separated by horizontal rules:\n%s", frame)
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

func TestMarkdownTableBordersAlign(t *testing.T) {
	content := strings.Join([]string{
		"| 项目 | 类型 | 典型用途 | 特点 |",
		"|---|---|---|---|",
		"| Python | 解释型、动态类型 | 脚本、数据分析、AI | 上手快，生态丰富 |",
		"| TypeScript | 编译到 JS、静态类型 | Web 前端、Node.js | 类型系统弥补 JS 不足 |",
	}, "\n")
	frame := tnt250MDPlain(tnt250MDOf(content))
	lines := strings.Split(frame, "\n")
	width := -1
	for _, line := range lines {
		if !strings.Contains(line, "│") && !strings.Contains(line, "┌") {
			continue
		}
		if w := mdDisplayWidth(line); width < 0 {
			width = w
		} else if w != width {
			t.Fatalf("line width %d != %d:\n%s", w, width, frame)
		}
		if strings.Contains(line, "…") && !strings.Contains(line, "… ") {
			t.Fatalf("truncated cell leaks width: %q", line)
		}
	}
	if !strings.Contains(frame, "类型系统弥补 JS 不") || !strings.Contains(frame, "足") {
		t.Fatalf("table wrapped text lost:\n%s", frame)
	}
}
