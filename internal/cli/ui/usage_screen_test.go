// 用量面板测试：柱状图刻度、模型表圆点与占比、页签切换与额度页的排序循环（s 键）。
// 来源：extensions/cli/src/ui/UsageScreen.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreusage "github.com/linanwanttodo/TNT/internal/core/usage"
)

func usageTestSummary() coreusage.UsageSummary {
	daily := make([]coreusage.UsageDaily, 0, 30)
	for offset := 29; offset >= 0; offset-- {
		day := coreusage.ShiftDay("2028-01-01", -offset)
		tokens := 0
		if offset%5 == 0 {
			tokens = 50 + offset*10
		}
		daily = append(daily, coreusage.UsageDaily{Day: day, UsageTotals: coreusage.UsageTotals{TotalTokens: tokens}})
	}
	models := []coreusage.UsageByModel{
		{Model: "claude-sonnet-4-5", UsageTotals: coreusage.UsageTotals{TotalTokens: 300, Requests: 3, Cost: 1.5}},
		{Model: "gpt-5", UsageTotals: coreusage.UsageTotals{TotalTokens: 100, Requests: 1, Cost: 0.5}},
	}
	return coreusage.UsageSummary{
		Today:      "2028-01-01",
		FirstDay:   daily[0].Day,
		Daily:      daily,
		Models:     models,
		Totals:     coreusage.UsageTotals{TotalTokens: 400, Requests: 4, Cost: 2},
		ActiveDays: 3,
	}
}

func TestUsageScreenOverviewChartAndModelTable(t *testing.T) {
	t.Setenv("LINES", "40")
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	screen := NewUsageScreen(UsageScreenOptions{
		Columns:     func() int { return 80 },
		LoadSummary: usageTestSummary,
	})
	lines := screen.Lines()
	frame := strings.Join(lines, "\n")
	plain := ansi.Strip(frame)
	for _, want := range []string{
		"Tokens per day",    // 大标题
		"┤",                 // Y 轴刻度
		"└",                 // 基线
		"2027-12-03",        // 起始日期刻度
		"2028-01-01",        // 结束日期刻度
		"claude-sonnet-4-5", // 模型名
		"75%",               // 占比
		"300",               // tokens
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("overview missing %q:\n%s", want, plain)
		}
	}
	if !strings.Contains(plain, "●") {
		t.Fatalf("model table missing coloured dot:\n%s", plain)
	}
}

func TestUsageScreenQuotaTab(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	remaining5 := 5.0
	remaining100 := 100.0
	quota := []QuotaLine{
		{Provider: "deepseek", Label: "DeepSeek", Value: "5 CNY", Status: "ok", Remaining: &remaining5},
		{Provider: "moonshot", Label: "Moonshot Kimi", Value: "100 CNY", Status: "ok", Remaining: &remaining100},
		{Provider: "openai", Label: "OpenAI", Value: "not available", Detail: "no balance API", Status: "unsupported"},
	}
	screen := NewUsageScreen(UsageScreenOptions{
		Columns:     func() int { return 80 },
		LoadSummary: usageTestSummary,
		LoadSession: func() []string { return []string{"Session"} },
		LoadContext: func() []string { return []string{"Context"} },
		QuotaOrder:  []string{"deepseek", "moonshot", "openai"},
	})
	screen.SetQuota(quota)

	for _, tab := range []string{"Models", "Session", "Context", "Quota"} {
		screen.HandleKey("", InputKey{Name: "right"})
		frame := strings.Join(screen.Lines(), "\n")
		if !strings.Contains(frame, tab) {
			t.Fatalf("expected tab %s in:\n%s", tab, frame)
		}
	}
	frame := strings.Join(screen.Lines(), "\n")
	for _, want := range []string{"DeepSeek", "Moonshot Kimi", "no balance API", "vendor order"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
	if strings.Index(frame, "DeepSeek") > strings.Index(frame, "Moonshot Kimi") {
		t.Fatalf("vendor order violated:\n%s", frame)
	}

	screen.HandleKey("s", InputKey{Name: "s", Insertable: true})
	byName := strings.Join(screen.Lines(), "\n")
	if !strings.Contains(byName, "by name") {
		t.Fatalf("missing by name:\n%s", byName)
	}
	if strings.Index(byName, "DeepSeek") > strings.Index(byName, "Moonshot Kimi") {
		t.Fatalf("by name order violated:\n%s", byName)
	}

	screen.HandleKey("s", InputKey{Name: "s", Insertable: true})
	byBalance := strings.Join(screen.Lines(), "\n")
	if !strings.Contains(byBalance, "by balance") {
		t.Fatalf("missing by balance:\n%s", byBalance)
	}
	if strings.Index(byBalance, "Moonshot Kimi") > strings.Index(byBalance, "DeepSeek") {
		t.Fatalf("by balance order violated:\n%s", byBalance)
	}

	screen.HandleKey("s", InputKey{Name: "s", Insertable: true})
	if !strings.Contains(strings.Join(screen.Lines(), "\n"), "vendor order") {
		t.Fatalf("expected vendor order back:\n%s", strings.Join(screen.Lines(), "\n"))
	}
}
