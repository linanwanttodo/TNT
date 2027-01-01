// 消息块前缀与全屏边框回归：系统消息不再带圆点前缀，/model 有全屏框线与半角选中标记。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestSystemMessageHasNoBulletPrefix(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18TranscriptChat()
	chat.ChatHistory = []core.ChatHistoryItem{t18HistoryItem("system", "Installed plugins (1)\nplugin-a")}
	joined := ""
	for _, line := range chat.visibleHistoryLines() {
		joined += line.text + "\n"
	}
	if strings.Contains(joined, SymbolsFor("").Bullet) {
		t.Fatalf("system message still has bullet prefix:\n%s", joined)
	}
	if !strings.Contains(joined, "Installed plugins (1)") || !strings.Contains(joined, "plugin-a") {
		t.Fatalf("system message content missing:\n%s", joined)
	}
}

func TestModelSelectorIsFramed(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	model := NewModelSelectorModel(ModelSelectorOptions{
		Provider: &tnt250FakeModelProvider{models: nil, current: -1},
		OnSelect: func(ModelOption) {},
		OnAdd:    func() {},
		OnCancel: func() {},
	})
	frame := model.View().Content
	if !strings.Contains(frame, "╭") || !strings.Contains(frame, "╰") {
		t.Fatalf("model selector missing frame:\n%s", frame)
	}
	if !strings.Contains(frame, "> Add a model") {
		t.Fatalf("model selector missing half-width selection marker:\n%s", frame)
	}
}
