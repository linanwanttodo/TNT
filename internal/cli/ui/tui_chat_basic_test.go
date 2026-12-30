// TUIChat 基础 UI 测试：渲染、加载态、远程 URL 与中文本地化。
//
// 来源：extensions/cli/src/ui/TUIChat.basic.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func t18Chat(remoteURL string) *TUIChat {
	props := TUIChatProps{RemoteURL: remoteURL, Columns: 100, Rows: 30}
	if remoteURL != "" && strings.HasPrefix(remoteURL, "http") {
		// 本地默认尺寸也保持稳定，便于断言。
		props.Columns = 100
		props.Rows = 30
	}
	chat := NewTUIChat(props)
	if remoteURL == "" {
		chat.ShowIntroMessage = true
	}
	return chat
}

func t18HistoryItem(role, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: role, Content: content}}
}

func TestTUIChatBasicRenders(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	if strings.TrimSpace(chat.View()) == "" {
		t.Fatalf("rendered frame is empty")
	}
}

func TestTUIChatShowsUILoadingServices(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	if !strings.Contains(chat.View(), "Ask anything") {
		t.Fatalf("frame missing prompt: %s", chat.View())
	}
}

func TestTUIChatHandlesRemoteURL(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("http://localhost:3000")
	frame := chat.View()
	if frame == "" || !strings.Contains(frame, "Remote Mode") {
		t.Fatalf("remote frame missing Remote Mode: %s", frame)
	}
}

func TestTUIChatLocalizesComposer(t *testing.T) {
	i18n.SetLocale(i18n.LocaleZhCN)
	t.Cleanup(func() { i18n.SetLocale(i18n.LocaleEn) })
	chat := t18Chat("")
	frame := chat.View()
	if !strings.Contains(frame, "输入内容") {
		t.Fatalf("zh frame missing localized placeholder: %s", frame)
	}
	if !strings.Contains(frame, "上下文") {
		t.Fatalf("zh frame missing context hint: %s", frame)
	}
	if strings.Contains(frame, "Ask anything") {
		t.Fatalf("zh frame still shows English placeholder: %s", frame)
	}
}
