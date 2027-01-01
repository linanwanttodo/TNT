// Bubble Tea 根模型测试：事件推送触发同步、tick 兜底、按键经模态弹窗回到 ChatBridge。
package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func newTestChatModel(t *testing.T, bridge *ChatBridge) *chatTUIModel {
	t.Helper()
	old := ChatBridgeFactory
	t.Cleanup(func() { ChatBridgeFactory = old })
	ChatBridgeFactory = func(TUIRootProps) *ChatBridge { return bridge }
	return newChatTUIModel(TUIRootProps{})
}

func TestChatProgramPushesUpdatesAndKeepsTickFallback(t *testing.T) {
	var instances []*fakeChatModal
	stubModalFactories(t, &instances)

	updates := make(chan struct{}, 1)
	syncs := 0
	var permissionRequest string
	bridge := &ChatBridge{
		Sync: func(chat *TUIChat) { syncs++ },
		PermissionResponse: func(requestID string, approved bool, createPolicy, stopStream, forSession *bool) {
			permissionRequest = requestID
		},
		Updates: updates,
	}
	model := newTestChatModel(t, bridge)
	t.Cleanup(func() { close(updates) })

	// 事件消息：立即同步并重新挂起等待。
	_, cmd := model.Update(chatUpdateMsg{})
	if syncs != 1 {
		t.Fatalf("事件到达后应同步一次，got %d", syncs)
	}
	if cmd == nil {
		t.Fatalf("事件处理后应继续等待下一次更新")
	}

	// tick 兜底：空闲时同步后不再续订，避免空转重绘。
	_, tickCmd := model.Update(chatTickMsg{})
	if syncs != 2 {
		t.Fatalf("tick 兜底应同步一次，got %d", syncs)
	}
	if tickCmd != nil {
		t.Fatalf("空闲时 tick 不应续订，got cmd")
	}

	// 回合运行中（有动画）需要继续按 tick 刷新。
	model.chat.IsWaitingForResponse = true
	_, tickCmd = model.Update(chatTickMsg{})
	if tickCmd == nil {
		t.Fatalf("运行中 tick 后应续订下一次刷新")
	}

	// 弹窗按键经 Bubble Tea Update 走 ChatBridge 回调。
	model.chat.SetActiveModals(&PermissionRequestView{ToolName: "Bash", RequestID: "perm-9"}, nil, nil)
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if permissionRequest != "perm-9" {
		t.Fatalf("权限回应未回传，got %q", permissionRequest)
	}
}

func TestChatProgramKeyInputReachesComposer(t *testing.T) {
	bridge := &ChatBridge{}
	model := newTestChatModel(t, bridge)
	model.chat.Props.Columns = 80
	model.chat.Props.Rows = 24

	model.Update(tea.KeyPressMsg{Text: "hi"})
	if model.chat.InputBuffer != "hi" {
		t.Fatalf("输入框 = %q, want hi", model.chat.InputBuffer)
	}
	var submitted string
	model.chat.OnSubmit = func(text string) { submitted = text }
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if submitted != "hi" {
		t.Fatalf("提交内容 = %q, want hi", submitted)
	}
}

func TestChatProgramIgnoresNilUpdateChannel(t *testing.T) {
	model := newTestChatModel(t, &ChatBridge{})
	if waitForUpdate(nil) != nil {
		t.Fatalf("无事件通道时 waitForUpdate 应返回 nil")
	}
	if cmd := model.Init(); cmd == nil {
		t.Fatalf("Init 应返回兜底 tick")
	}
}

func TestChatProgramShiftEnterInsertsNewline(t *testing.T) {
	model := newTestChatModel(t, &ChatBridge{})
	model.chat.Props.Columns = 80
	model.chat.Props.Rows = 24
	var submitted string
	model.chat.OnSubmit = func(text string) { submitted = text }

	model.Update(tea.KeyPressMsg{Text: "hi"})
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	model.Update(tea.KeyPressMsg{Text: "there"})
	if model.chat.InputBuffer != "hi\nthere" || submitted != "" {
		t.Fatalf("shift+enter 应换行而不提交：buffer=%q submitted=%q", model.chat.InputBuffer, submitted)
	}
}

func TestChatProgramPasteAndMouseStillWork(t *testing.T) {
	model := newTestChatModel(t, &ChatBridge{})
	model.chat.Props.Columns = 80
	model.chat.Props.Rows = 24
	model.Update(tea.PasteMsg{Content: "pasted"})
	if model.chat.InputBuffer != "pasted" {
		t.Fatalf("粘贴内容未进入输入框：%q", model.chat.InputBuffer)
	}
	model.Update(tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft})
	model.Update(tea.MouseWheelMsg{X: 1, Y: 1, Button: tea.MouseWheelUp})
}

func TestChatProgramJumpHintClickReturnsToTail(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	model := newTestChatModel(t, &ChatBridge{})
	model.chat.Props.Columns = 80
	model.chat.Props.Rows = 12
	model.chat.ShowIntroMessage = false
	model.chat.ChatHistory = t18Conversation(20)
	model.chat.HandleKey("", lo18Key{WheelUp: true})
	frame := model.chat.View()
	row := -1
	for i, line := range strings.Split(frame, "\n") {
		if strings.Contains(line, "Jump to latest message") {
			row = i
			break
		}
	}
	if row < 0 || model.chat.following {
		t.Fatalf("expected jump hint while scrolled back:\n%s", frame)
	}
	model.Update(tea.MouseClickMsg{X: 10, Y: row, Button: tea.MouseLeft})
	if !model.chat.following {
		t.Fatalf("clicking jump hint should return to the tail:\n%s", model.chat.View())
	}
	if strings.Contains(model.chat.View(), "Jump to latest message") {
		t.Fatalf("jump hint should disappear after click")
	}
}

func TestChatProgramRightClickCopiesSelection(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	t.Setenv("TNT_ALT_SCREEN", "1")
	t.Setenv("TNT_COPY_ON_SELECT", "0")
	model := newTestChatModel(t, &ChatBridge{})
	model.chat.Props.Columns = 80
	model.chat.Props.Rows = 12
	model.chat.ShowIntroMessage = false
	model.chat.ChatHistory = []core.ChatHistoryItem{t18HistoryItem("assistant", "alpha beta gamma")}
	row, start, end := -1, -1, -1
	for index, line := range strings.Split(model.chat.View(), "\n") {
		plain := stripANSIForWidth(line)
		if at := strings.Index(plain, "alpha"); at >= 0 {
			row, start, end = index, at, at+len("alpha beta gamma")
			break
		}
	}
	if row < 0 {
		t.Fatalf("row not found:\n%s", model.chat.View())
	}
	copied := ""
	original := tuiCopyText
	t.Cleanup(func() { tuiCopyText = original })
	tuiCopyText = func(text string, opts cliutils.CopyOptions) (cliutils.CopyOutcome, error) {
		copied = text
		return cliutils.CopyOutcome{Channels: []cliutils.CopyChannel{cliutils.CopyChannelOSC52}}, nil
	}
	model.Update(tea.MouseClickMsg{X: start, Y: row, Button: tea.MouseLeft})
	model.Update(tea.MouseMotionMsg{X: end, Y: row, Button: tea.MouseLeft})
	model.Update(tea.MouseReleaseMsg{X: end, Y: row, Button: tea.MouseLeft})
	if !model.chat.hasTranscriptSelection() {
		t.Fatalf("drag did not select text:\n%s", model.chat.View())
	}
	model.Update(tea.MouseClickMsg{X: start, Y: row, Button: tea.MouseRight})
	if copied != "alpha beta gamma" {
		t.Fatalf("right click copied %q, want alpha beta gamma", copied)
	}
	if model.chat.contextMenu != nil {
		t.Fatal("right click with a selection must not open the menu")
	}
}
