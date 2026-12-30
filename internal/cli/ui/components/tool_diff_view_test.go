// ToolDiffView 工具函数与组件测试：diff 检测/拆分/解析/统计、
// 折叠与展开渲染、腾讯深浅主题。
// 来源：extensions/cli/src/ui/components/ToolDiffView.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestToolDiffViewUtilities(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	t.Run("detects unified diff content accurately", func(t *testing.T) {
		if !IsDiffContent("@@ -1,3 +1,4 @@\n-old\n+new") {
			t.Fatalf("hunk diff not detected")
		}
		if !IsDiffContent("diff --git a/file.ts b/file.ts\n--- a/file.ts\n+++ b/file.ts") {
			t.Fatalf("git diff not detected")
		}
		if !IsDiffContent("--- src/a.ts\n+++ src/a.ts\n@@ -1 +1 @@") {
			t.Fatalf("plain unified diff not detected")
		}
		if IsDiffContent("ordinary plain console text output") {
			t.Fatalf("plain text detected as diff")
		}
	})

	t.Run("separates notes from diff body", func(t *testing.T) {
		raw := "Successfully edited src/index.ts\n--- src/index.ts\n+++ src/index.ts\n@@ -1,2 +1,2 @@\n-old\n+new"
		notes, diff := SeparateDiffAndNotes(raw)
		if notes != "Successfully edited src/index.ts" {
			t.Fatalf("notes = %q", notes)
		}
		for _, want := range []string{"@@ -1,2 +1,2 @@", "-old", "+new"} {
			if !strings.Contains(diff, want) {
				t.Fatalf("diff missing %q:\n%s", want, diff)
			}
		}
	})

	t.Run("parses diff lines and extracts hunk line numbers", func(t *testing.T) {
		sample := "--- a/file.ts\n+++ b/file.ts\n@@ -10,3 +10,4 @@\n  context\n-remove\n+added1\n+added2\n  tail"
		lines := ParseDiffLines(sample)
		additions, deletions := GetDiffSummary(lines)
		if additions != 2 || deletions != 1 {
			t.Fatalf("summary = +%d -%d, want +2 -1", additions, deletions)
		}
		var delLine, addLine *ParsedDiffLine
		for index := range lines {
			if lines[index].Type == "del" && delLine == nil {
				delLine = &lines[index]
			}
			if lines[index].Type == "add" && addLine == nil {
				addLine = &lines[index]
			}
		}
		if delLine == nil || delLine.OldLineNumber == nil || *delLine.OldLineNumber != 11 || delLine.Content != "remove" {
			t.Fatalf("del line = %+v", delLine)
		}
		if addLine == nil || addLine.NewLineNumber == nil || *addLine.NewLineNumber != 11 || addLine.Content != "added1" {
			t.Fatalf("add line = %+v", addLine)
		}
	})
}

func TestToolDiffViewComponent(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	sampleDiff := "@@ -1,5 +1,6 @@\n line1\n-line2\n+line2_modified\n+line2_extra\n line3\n line4\n line5"
	frameOf := func(props ToolDiffViewProps) string {
		return strings.Join(RenderToolDiffView(props), "\n")
	}

	t.Run("renders collapsed tail rows and earlier count", func(t *testing.T) {
		frame := frameOf(ToolDiffViewProps{DiffContent: sampleDiff, Expanded: false, CollapsedLines: 3})
		if !strings.Contains(frame, "earlier lines, click to expand") {
			t.Fatalf("missing earlier hint:\n%s", frame)
		}
		if !strings.Contains(frame, "line5") || !strings.Contains(frame, "line4") {
			t.Fatalf("missing tail rows:\n%s", frame)
		}
		if strings.Contains(frame, "line1") {
			t.Fatalf("collapsed view should not show line1:\n%s", frame)
		}
	})

	t.Run("renders expanded full changes with markers", func(t *testing.T) {
		frame := frameOf(ToolDiffViewProps{DiffContent: sampleDiff, Expanded: true})
		for _, want := range []string{"+", "-", "line2_modified", "line2", "click to collapse"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
	})

	t.Run("renders with tencent dark and light themes", func(t *testing.T) {
		darkFrame := frameOf(ToolDiffViewProps{DiffContent: sampleDiff, Expanded: true, CustomTheme: &TencentDarkTheme})
		if !strings.Contains(darkFrame, "line2_modified") {
			t.Fatalf("dark frame missing content")
		}
		lightFrame := frameOf(ToolDiffViewProps{DiffContent: sampleDiff, Expanded: true, CustomTheme: &TencentLightTheme})
		if !strings.Contains(lightFrame, "line2_modified") {
			t.Fatalf("light frame missing content")
		}
	})
}
