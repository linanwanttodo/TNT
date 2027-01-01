// 导航屏幕接线测试：屏幕打开/选择/关闭的按键流转（model/addModel/mcp/session/tree/config）。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// withNavRenderer 临时替换某个屏幕的渲染函数，测试按键路由后恢复。
func withNavRenderer(t *testing.T, id screens.ScreenID, render func(props screens.ScreenProps) any) {
	t.Helper()
	previous, existed := screens.ScreenRenderers[id]
	screens.ScreenRenderers[id] = render
	t.Cleanup(func() {
		if existed {
			screens.ScreenRenderers[id] = previous
			return
		}
		delete(screens.ScreenRenderers, id)
	})
}

func navTestModels() *tnt250FakeModelProvider {
	return &tnt250FakeModelProvider{
		models: []coreservices.ChatModelInfo{
			{Provider: "openai", Name: "gpt-4.1", Index: 0},
			{Provider: "anthropic", Name: "claude-sonnet-4-5", Index: 1},
		},
		current: 0,
	}
}

func TestNavModelScreenKeys(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	var switched []int
	var messages []string
	withNavRenderer(t, screens.ScreenModel, func(props screens.ScreenProps) any {
		return newModelNavModelWith(modelNavOptions{
			Provider: navTestModels(),
			Switch: func(index int) (string, string, error) {
				switched = append(switched, index)
				return "gpt-4.1", "", nil
			},
			OnClose:   props.CloseCurrentScreen,
			OnMessage: func(message string) { messages = append(messages, message) },
			OnAdd: func() {
				props.OpenScreen(string(screens.ScreenAddModel))
			},
		})
	})

	chat := t18Chat("")
	chat.OpenScreen("model")
	if !chat.ActiveScreen() || chat.NavScreen != "model" {
		t.Fatalf("model screen did not open: %q", chat.NavScreen)
	}
	frame := chat.View()
	if !strings.Contains(frame, "+ Add model") || !strings.Contains(frame, "gpt-4.1") {
		t.Fatalf("model frame:\n%s", frame)
	}

	// 初始选中当前模型；向下移到下一个，再向上回到当前模型后回车切换并关闭。
	if !strings.Contains(chat.View(), "> gpt-4.1") {
		t.Fatalf("current model should be highlighted:\n%s", chat.View())
	}
	chat.HandleKey("", lo18Key{DownArrow: true})
	if !strings.Contains(chat.View(), "> claude-sonnet-4-5") {
		t.Fatalf("down arrow did not move selection:\n%s", chat.View())
	}
	chat.HandleKey("", lo18Key{UpArrow: true})
	if !strings.Contains(chat.View(), "> gpt-4.1") {
		t.Fatalf("up arrow did not move selection back:\n%s", chat.View())
	}
	chat.HandleKey("", lo18Key{Return: true})
	if chat.ActiveScreen() {
		t.Fatalf("enter did not close model screen")
	}
	if len(switched) != 1 || switched[0] != 0 {
		t.Fatalf("switched = %v, want [0]", switched)
	}
	if len(messages) == 0 || !strings.Contains(messages[len(messages)-1], "gpt-4.1") {
		t.Fatalf("messages = %v, want switched notice", messages)
	}

	// 切到最后一个“添加模型”标签，回车进入子屏幕，再按 Esc 返回聊天。
	chat.OpenScreen("model")
	for i := 0; i < 3; i++ {
		chat.HandleKey("", lo18Key{Tab: true})
	}
	chat.HandleKey("", lo18Key{Return: true})
	if chat.NavScreen != "addModel" {
		t.Fatalf("Add a model did not open addModel screen: %q", chat.NavScreen)
	}
	chat.HandleKey("", lo18Key{Escape: true})
	if chat.ActiveScreen() {
		t.Fatalf("escape did not close addModel screen")
	}
}

func TestNavAddModelScreenOpensAndCancels(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.OpenScreen("addModel")
	if !chat.ActiveScreen() || chat.NavScreen != "addModel" {
		t.Fatalf("addModel screen did not open: %q", chat.NavScreen)
	}
	if frame := chat.View(); frame == "" {
		t.Fatalf("addModel screen rendered nothing")
	}
	chat.HandleKey("", lo18Key{Escape: true})
	if chat.ActiveScreen() {
		t.Fatalf("escape did not cancel addModel screen")
	}
}

func TestNavSessionScreenKeys(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	sessions := []session.ExtendedSessionMetadata{
		{BaseSessionMetadata: core.BaseSessionMetadata{SessionID: "s-1", Title: "first session", DateCreated: "2026-12-30T10:00:00Z"}},
		{BaseSessionMetadata: core.BaseSessionMetadata{SessionID: "s-2", Title: "second session", DateCreated: "2026-12-30T11:00:00Z"}},
	}
	var selected []string
	withNavRenderer(t, screens.ScreenSession, func(props screens.ScreenProps) any {
		return newSessionNavModelWith(sessions, props)
	})

	chat := t18Chat("")
	chat.OnSessionSelect = func(id string) { selected = append(selected, id) }
	chat.OpenScreen("session")
	if !chat.ActiveScreen() {
		t.Fatalf("session screen did not open")
	}
	if frame := chat.View(); !strings.Contains(frame, "first session") {
		t.Fatalf("session frame:\n%s", frame)
	}
	chat.HandleKey("", lo18Key{DownArrow: true})
	chat.HandleKey("", lo18Key{Return: true})
	if chat.ActiveScreen() {
		t.Fatalf("enter did not close session screen")
	}
	if len(selected) != 1 || selected[0] != "s-2" {
		t.Fatalf("selected = %v, want [s-2]", selected)
	}

	chat.OpenScreen("session")
	chat.HandleKey("", lo18Key{Escape: true})
	if chat.ActiveScreen() {
		t.Fatalf("escape did not close session screen")
	}
}

func TestNavTreeScreenKeys(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	view := treeFixture()
	var entries []string
	withNavRenderer(t, screens.ScreenTree, func(props screens.ScreenProps) any {
		return newTreeNavModelWith(func() *session.SessionTreeView { return &view }, props)
	})

	chat := t18Chat("")
	chat.OnTreeEntry = func(entryID, mode string) { entries = append(entries, entryID+":"+mode) }
	chat.OpenScreen("tree")
	if !chat.ActiveScreen() {
		t.Fatalf("tree screen did not open")
	}
	if frame := chat.View(); !strings.Contains(frame, "first answer") {
		t.Fatalf("tree frame:\n%s", frame)
	}
	chat.HandleKey("", lo18Key{Return: true})
	if chat.ActiveScreen() {
		t.Fatalf("enter did not close tree screen")
	}
	if len(entries) != 1 || entries[0] != "a2:switch" {
		t.Fatalf("entries = %v, want [a2:switch]", entries)
	}

	chat.OpenScreen("tree")
	chat.HandleKey("", lo18Key{Escape: true})
	if chat.ActiveScreen() {
		t.Fatalf("escape did not close tree screen")
	}
}

func TestNavMCPAndConfigScreensOpenAndClose(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	for _, tc := range []struct {
		id    string
		title string
	}{
		{"mcp", i18n.T("mcp.title", nil)},
		{"config", i18n.T("config.selector.title", nil)},
	} {
		chat := t18Chat("")
		chat.OpenScreen(tc.id)
		if !chat.ActiveScreen() {
			t.Fatalf("%s screen did not open", tc.id)
		}
		if frame := chat.View(); !strings.Contains(frame, tc.title) {
			t.Fatalf("%s frame missing %q:\n%s", tc.id, tc.title, frame)
		}
		chat.HandleKey("", lo18Key{Escape: true})
		if chat.ActiveScreen() {
			t.Fatalf("%s screen did not close on escape", tc.id)
		}
	}
}

func TestNavAddModelScreenLetsUserSelectText(t *testing.T) {
	chat := t18Chat("")
	chat.mouseCapture = true
	chat.OpenScreen("addModel")
	if chat.mouseCapture {
		t.Fatal("add model screen should release mouse capture so terminal selection works")
	}
	chat.CloseScreen()
	if !chat.mouseCapture {
		t.Fatal("mouse capture should be restored after closing add model screen")
	}
}
