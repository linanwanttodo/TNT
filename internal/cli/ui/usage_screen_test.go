// 用量面板测试：页签切换与额度页的排序循环（s 键）。
// 来源：extensions/cli/src/ui/UsageScreen.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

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
		LoadPages:   func(int) UsageScreenData { return UsageScreenData{Overview: []string{"Overview"}} },
		LoadSession: func() []string { return []string{"Session"} },
		LoadContext: func() []string { return []string{"Context"} },
		QuotaOrder:  []string{"deepseek", "moonshot", "openai"},
	})
	screen.SetQuota(quota)

	for _, tab := range []string{"Models", "Session", "Context", "Quota"} {
		screen.HandleKey("", InputKey{Name: "right"})
		frame := strings.Join(screen.Lines(), "\n")
		if !strings.Contains(frame, "[ "+tab+" ]") {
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
