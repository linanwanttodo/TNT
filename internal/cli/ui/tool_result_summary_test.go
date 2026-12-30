// ToolResultSummary 标签测试：文件创建/更新标记、取消标记、列表/搜索计数与 locale 切换。
// 来源：extensions/cli/src/ui/ToolResultSummary.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func frameFor(toolName, content string) string {
	lines := RenderToolResultSummary(ToolResultSummaryOptions{ToolName: toolName, Content: content, Rows: 40})
	return strings.Join(lines, "\n")
}

func TestToolResultSummaryLabels(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	if got := frameFor("Write", tools.MARKER_FILE_CREATED+": /tmp/a.ts"); !strings.Contains(got, "File created successfully") {
		t.Fatalf("got %q", got)
	}
	if got := frameFor("Write", "Successfully wrote to file: /tmp/a.ts"); !strings.Contains(got, "File updated successfully") {
		t.Fatalf("got %q", got)
	}
	if got := frameFor("UploadArtifact", tools.MARKER_PERMISSION_DENIED); !strings.Contains(got, "Cancelled by user") {
		t.Fatalf("got %q", got)
	}
	if got := frameFor("Bash", tools.MARKER_PERMISSION_DENIED); !strings.Contains(got, "Permission denied by user") {
		t.Fatalf("got %q", got)
	}
	if got := frameFor("List", "one\ntwo\nthree"); !strings.Contains(got, "Listed 3 items") {
		t.Fatalf("got %q", got)
	}
	if got := frameFor("List", "only"); !strings.Contains(got, "Listed 1 item") {
		t.Fatalf("got %q", got)
	}
	if got := frameFor("Search", "a\nb"); !strings.Contains(got, "Found 2 matches") {
		t.Fatalf("got %q", got)
	}
}

func TestToolResultSummaryLocale(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	i18n.SetLocale(i18n.LocaleZhCN)
	if got := frameFor("Write", tools.MARKER_FILE_CREATED+": /tmp/a.ts"); !strings.Contains(got, "文件创建成功") {
		t.Fatalf("got %q", got)
	}
	if got := frameFor("UploadArtifact", tools.MARKER_PERMISSION_DENIED); !strings.Contains(got, "已被用户取消") {
		t.Fatalf("got %q", got)
	}
}
