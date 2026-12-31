// 主屏渲染层测试：system-reminder 过滤、主题颜色转换与页脚模型名。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatHidesSystemReminders(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.ChatHistory = []core.ChatHistoryItem{
		t18HistoryItem("user", "<system-reminder>\nhook additional context: secret\n</system-reminder>\n\nreal question"),
		{
			Message:  core.ChatMessage{Role: "user", Content: "served prompt"},
			UserText: "typed text only",
		},
		t18HistoryItem("assistant", "answer<system-reminder>internal note</system-reminder> tail"),
	}
	frame := chat.View()
	if strings.Contains(frame, "system-reminder") || strings.Contains(frame, "hook additional context") || strings.Contains(frame, "internal note") {
		t.Fatalf("system reminder leaked into transcript: %s", frame)
	}
	for _, want := range []string{"real question", "typed text only", "answer", "tail"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("transcript missing %q: %s", want, frame)
		}
	}
}

func TestTUIChatFooterShowsCurrentModel(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.Props.ModelName = "deepseek-flash"
	frame := chat.View()
	if !strings.Contains(frame, "deepseek-flash") {
		t.Fatalf("footer missing configured model: %s", frame)
	}
	if strings.Contains(frame, "test:test") {
		t.Fatalf("footer leaked placeholder model: %s", frame)
	}
}

func TestLipglossColorReadsThemeTokens(t *testing.T) {
	cases := map[string]string{
		"rgb(215,119,87)": "#d77757",
		"#5ac8fa":         "#5ac8fa",
		"yellow":          "3",
		"cyanBright":      "14",
		"":                "",
	}
	for input, want := range cases {
		if got := lipglossColor(input); got != want {
			t.Fatalf("lipglossColor(%q) = %q, want %q", input, got, want)
		}
	}
}
