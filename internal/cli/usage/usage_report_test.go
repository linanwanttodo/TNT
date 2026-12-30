// 用量报告渲染的 parity 测试：格式化、热力图网格、窗口/热力图/会话/模型、宽度自适应、ASCII 字形、
// 空状态与 locale 切换。
// 来源：extensions/cli/src/usage/usageReport.test.ts
package usage

import (
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

func reportRec() coreusage.UsageRecord {
	return coreusage.UsageRecord{
		Timestamp:        usageAt("2026-12-24", 12),
		SessionID:        "abcdef1234567890",
		Model:            "claude-sonnet",
		InputTokens:      1000,
		OutputTokens:     500,
		CacheReadTokens:  100,
		CacheWriteTokens: 0,
		Cost:             0.42,
	}
}

func TestUsageFormattingHelpers(t *testing.T) {
	t.Run("humanizes token counts", func(t *testing.T) {
		cases := []struct {
			count int
			want  string
		}{
			{0, "0"},
			{999, "999"},
			{1500, "1.5k"},
			{150000, "150k"},
			{150845370, "150.8m"},
			{1200000000, "1.2b"},
		}
		for _, tc := range cases {
			if got := coreusage.FormatUsageTokens(float64(tc.count)); got != tc.want {
				t.Errorf("FormatUsageTokens(%d) = %q, 期望 %q", tc.count, got, tc.want)
			}
		}
	})

	t.Run("maps heat values to four intensity levels", func(t *testing.T) {
		cases := []struct {
			value, max int
			want       int
		}{
			{0, 100, 0},
			{10, 0, 0},
			{10, 100, 1},
			{25, 100, 2},
			{50, 100, 3},
			{75, 100, 4},
		}
		for _, tc := range cases {
			if got := HeatmapLevel(tc.value, tc.max); got != tc.want {
				t.Errorf("HeatmapLevel(%d, %d) = %d, 期望 %d", tc.value, tc.max, got, tc.want)
			}
		}
	})

	t.Run("aligns the heatmap grid to Monday-start weeks ending today", func(t *testing.T) {
		summary := coreusage.SummarizeUsage([]coreusage.UsageRecord{reportRec()}, coreusage.SummarizeUsageOptions{
			Now:        usageAt("2026-12-24", 12),
			WindowDays: intPtr(30),
		})
		grid := BuildHeatmapGrid(summary.Daily, "2026-12-24", 4)
		if len(grid.Columns) != 4 {
			t.Fatalf("len(columns) = %d, 期望 4", len(grid.Columns))
		}
		if len(grid.Columns[0]) != 7 {
			t.Fatalf("len(columns[0]) = %d, 期望 7", len(grid.Columns[0]))
		}
		if grid.StartDay != "2026-11-30" {
			t.Fatalf("startDay = %q, 期望 2026-11-30", grid.StartDay)
		}
		// 2026-12-24 是周四：最后一列第 3 行（周一起算）。
		if cell := grid.Columns[3][3]; cell == nil || cell.Day != "2026-12-24" {
			t.Fatalf("columns[3][3] = %v, 期望 2026-12-24", cell)
		}
		if grid.Columns[3][4] != nil || grid.Columns[3][6] != nil {
			t.Fatal("未来日期应为 nil")
		}
		for _, column := range grid.Columns {
			for _, cell := range column {
				if cell != nil && cell.Day < grid.StartDay {
					t.Fatalf("cell %q 早于 startDay %q", cell.Day, grid.StartDay)
				}
			}
		}
	})
}

func usageReportSummary() coreusage.UsageSummary {
	second := reportRec()
	second.Timestamp = usageAt("2026-12-23", 12)
	second.SessionID = "short"
	second.Model = "gpt-5"
	second.Cost = 1.25
	second.InputTokens = 2000
	second.OutputTokens = 1000

	third := reportRec()
	third.Timestamp = usageAt("2026-12-20", 12)
	third.Unpriced = true
	third.Cost = 0
	third.Model = "local-model"

	return coreusage.SummarizeUsage(
		[]coreusage.UsageRecord{reportRec(), second, third},
		coreusage.SummarizeUsageOptions{Now: usageAt("2026-12-24", 12), WindowDays: intPtr(371)},
	)
}

func withEnglishLocale(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })
}

func TestRenderUsageReportRendersWindowsHeatmapSessionsAndModels(t *testing.T) {
	withEnglishLocale(t)
	summary := usageReportSummary()
	lines := RenderUsageReport(summary, UsageReportOptions{Width: 80})
	text := strings.Join(lines, "\n")

	if lines[0] != "Usage" {
		t.Errorf("lines[0] = %q, 期望 Usage", lines[0])
	}
	for _, want := range []string{
		"Last 7 days: 6k tokens, $1.67, 3 requests",
		"Daily activity (last 40 weeks: 2026-03-23 to 2026-12-24)",
		"By session (top 2 of 2, sorted by cost)",
		"abcdef12...",
		"gpt-5",
		"By model",
		"unpriced",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("报告缺少 %q", want)
		}
	}
	// 会话按花费排序，贵的在前。
	sessionOrder := -1
	secondOrder := -1
	for index, line := range lines {
		if strings.HasPrefix(line, "short") && sessionOrder == -1 {
			sessionOrder = index
		}
		if strings.HasPrefix(line, "abcdef12...") && secondOrder == -1 {
			secondOrder = index
		}
	}
	if sessionOrder == -1 || secondOrder <= sessionOrder {
		t.Fatalf("会话顺序错误：short=%d, abcdef12...=%d", sessionOrder, secondOrder)
	}
}

func TestRenderUsageReportAdaptsHeatmapWidth(t *testing.T) {
	withEnglishLocale(t)
	summary := usageReportSummary()
	narrow := RenderUsageReport(summary, UsageReportOptions{Width: 40})
	wide := RenderUsageReport(summary, UsageReportOptions{Width: 120})
	narrowTitle := findPrefix(narrow, "Daily activity")
	wideTitle := findPrefix(wide, "Daily activity")
	if !strings.Contains(narrowTitle, "last 20 weeks") {
		t.Errorf("窄标题 = %q, 期望含 last 20 weeks", narrowTitle)
	}
	if !strings.Contains(wideTitle, "last 53 weeks") {
		t.Errorf("宽标题 = %q, 期望含 last 53 weeks", wideTitle)
	}
}

func TestRenderUsageReportUsesOnlyASCIIGlyphsInHeatmapRows(t *testing.T) {
	withEnglishLocale(t)
	lines := RenderUsageReport(usageReportSummary(), UsageReportOptions{Width: 60})
	titleIndex := -1
	for index, line := range lines {
		if strings.HasPrefix(line, "Daily activity") {
			titleIndex = index
			break
		}
	}
	if titleIndex == -1 {
		t.Fatal("找不到 Daily activity 标题")
	}
	rows := lines[titleIndex+1 : titleIndex+8]
	if len(rows) != 7 {
		t.Fatalf("热力图行数 = %d, 期望 7", len(rows))
	}
	glyphRow := regexp.MustCompile(`^[ .:+#]*$`)
	for _, row := range rows {
		if !glyphRow.MatchString(row) {
			t.Errorf("热力图行包含非 ASCII 字形：%q", row)
		}
	}
}

func TestRenderUsageReportRendersEmptyState(t *testing.T) {
	withEnglishLocale(t)
	empty := coreusage.SummarizeUsage(nil, coreusage.SummarizeUsageOptions{
		Now:        usageAt("2026-12-24", 12),
		WindowDays: intPtr(371),
	})
	output := strings.Join(RenderUsageReport(empty, UsageReportOptions{Width: 80}), "\n")
	if !strings.Contains(output, "No usage recorded yet") {
		t.Errorf("空状态缺少提示：%q", output)
	}
	if strings.Contains(output, "Daily activity") {
		t.Errorf("空状态不应包含 Daily activity：%q", output)
	}
}

func TestRenderUsageReportUsesActiveLocale(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })
	i18n.SetLocale(i18n.LocaleZhCN)
	output := strings.Join(RenderUsageReport(usageReportSummary(), UsageReportOptions{Width: 60}), "\n")
	for _, want := range []string{"用量统计", "最近 7 天", "按模型"} {
		if !strings.Contains(output, want) {
			t.Errorf("中文报告缺少 %q", want)
		}
	}
}

func findPrefix(lines []string, prefix string) string {
	for _, line := range lines {
		if strings.HasPrefix(line, prefix) {
			return line
		}
	}
	return ""
}
