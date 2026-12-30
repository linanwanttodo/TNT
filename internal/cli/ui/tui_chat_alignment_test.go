// TUIChat 对齐补充测试：消息流 markdown/思考块折叠、输入框光标与多行/历史、
// 状态栏字段、状态消息 TTL 与导航屏幕接线。
package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatRendersAssistantMarkdown(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.ChatHistory = []core.ChatHistoryItem{
		t18HistoryItem("user", "问一个问题"),
		t18HistoryItem("assistant", "这是 **加粗** 的回答"),
	}
	frame := chat.View()
	if !strings.Contains(frame, "这是 加粗 的回答") {
		t.Fatalf("markdown not rendered: %s", frame)
	}
	if strings.Contains(frame, "**") {
		t.Fatalf("markdown markers leaked: %s", frame)
	}
}

func TestTUIChatReasoningFoldsAndToggles(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	ResetReasoningFold()
	t.Cleanup(ResetReasoningFold)
	chat := t18Chat("")
	chat.ChatHistory = []core.ChatHistoryItem{{
		Message:   core.ChatMessage{Role: "assistant", Content: "answer"},
		Reasoning: &core.Reasoning{Text: "secret thought line"},
	}}
	if strings.Contains(chat.View(), "secret thought line") {
		t.Fatalf("folded reasoning should be hidden: %s", chat.View())
	}
	ToggleReasoningExpanded()
	if !strings.Contains(chat.View(), "secret thought line") {
		t.Fatalf("expanded reasoning missing: %s", chat.View())
	}
	// content 内嵌 think 标签也按思考块折叠。
	chat.ChatHistory = []core.ChatHistoryItem{
		t18HistoryItem("assistant", "<think>inline thought</think>visible body"),
	}
	ResetReasoningFold()
	frame := chat.View()
	if strings.Contains(frame, "inline thought") {
		t.Fatalf("inline think block should be folded: %s", frame)
	}
	if !strings.Contains(frame, "visible body") {
		t.Fatalf("body missing: %s", frame)
	}
}

func TestTUIChatReasoningStreamingExpanded(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	ResetReasoningFold()
	t.Cleanup(ResetReasoningFold)
	chat := t18Chat("")
	chat.StreamingReasoning = "streaming thought"
	if !strings.Contains(chat.View(), "streaming thought") {
		t.Fatalf("live reasoning should be visible: %s", chat.View())
	}
}

func TestTUIChatToolOutputGlobalFold(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	ResetToolOutputFold()
	t.Cleanup(ResetToolOutputFold)
	chat := t18Chat("")
	chat.ChatHistory = []core.ChatHistoryItem{{
		Message: core.ChatMessage{Role: "assistant"},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: "c1",
			ToolCall: core.ToolCall{
				ID:       "c1",
				Type:     "function",
				Function: core.ToolCallFunction{Name: "Bash"},
			},
			Output: []core.ContextItem{{Content: "line1\nline2"}},
		}},
	}}
	if !strings.Contains(chat.View(), "click to expand") {
		t.Fatalf("tool panel should start collapsed: %s", chat.View())
	}
	ToggleToolOutputExpanded()
	if !strings.Contains(chat.View(), "click to collapse") || !strings.Contains(chat.View(), "line2") {
		t.Fatalf("tool panel should expand with global fold: %s", chat.View())
	}
}

func TestTUIChatInputCursorMultilineAndHistory(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.HandleKey("ab", lo18Key{Input: "ab"})
	// 光标左移一格后插入，应插在中间。
	chat.HandleKey("", lo18Key{LeftArrow: true})
	chat.HandleKey("X", lo18Key{Input: "X"})
	if chat.InputBuffer != "aXb" {
		t.Fatalf("cursor insert = %q, want aXb", chat.InputBuffer)
	}
	chat.HandleKey("", lo18Key{Home: true})
	chat.HandleKey("Z", lo18Key{Input: "Z"})
	if chat.InputBuffer != "ZaXb" {
		t.Fatalf("home+insert = %q, want ZaXb", chat.InputBuffer)
	}
	chat.HandleKey("", lo18Key{End: true})
	chat.HandleKey("Y", lo18Key{Input: "Y"})
	if chat.InputBuffer != "ZaXbY" {
		t.Fatalf("end+insert = %q, want ZaXbY", chat.InputBuffer)
	}
	// Shift+Enter 换行，多行一起提交。
	chat.HandleKey("", lo18Key{Return: true, Shift: true})
	chat.HandleKey("second", lo18Key{Input: "second"})
	if !strings.Contains(chat.InputBuffer, "\n") {
		t.Fatalf("shift+enter did not insert newline: %q", chat.InputBuffer)
	}
	if !strings.Contains(chat.View(), "second") {
		t.Fatalf("multiline input not rendered: %s", chat.View())
	}
}

func TestTUIChatHistoryNavigation(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	var submitted []string
	chat := t18Chat("")
	chat.OnSubmit = func(text string) { submitted = append(submitted, text) }
	t.Setenv("TNT_HOME", t.TempDir())
	chat.history = nil
	chat.setInput("first message")
	chat.HandleKey("", lo18Key{Return: true})
	if len(submitted) != 1 || chat.InputBuffer != "" {
		t.Fatalf("submit failed: %v %q", submitted, chat.InputBuffer)
	}
	chat.HandleKey("", lo18Key{UpArrow: true})
	if chat.InputBuffer != "first message" {
		t.Fatalf("history up = %q, want first message", chat.InputBuffer)
	}
	chat.HandleKey("", lo18Key{DownArrow: true})
	if chat.InputBuffer != "" {
		t.Fatalf("history down = %q, want empty", chat.InputBuffer)
	}
}

func TestTUIChatStatusMessageTTLAndBar(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	current := time.Unix(1000, 0)
	chat := t18Chat("")
	chat.now = func() time.Time { return current }
	chat.SetStatusMessage("short notice")
	if !strings.Contains(chat.View(), "short notice") {
		t.Fatalf("status message missing: %s", chat.View())
	}
	current = current.Add(2 * time.Second)
	if !strings.Contains(chat.View(), "short notice") {
		t.Fatalf("status message expired too early")
	}
	current = current.Add(2 * time.Second)
	if strings.Contains(chat.View(), "short notice") {
		t.Fatalf("status message did not expire: %s", chat.View())
	}

	chat.TotalCost = 0.42
	chat.RunningJobs = 2
	frame := chat.View()
	for _, want := range []string{"$0.42", "2"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("status bar missing %q: %s", want, frame)
		}
	}
}

func TestTUIChatUsageNavScreen(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.OpenScreen("usage")
	if !chat.ActiveScreen() {
		t.Fatalf("usage screen did not open")
	}
	frame := chat.View()
	if !strings.Contains(frame, "Overview") && !strings.Contains(frame, "usage") && frame == "" {
		t.Fatalf("usage screen rendered nothing: %s", frame)
	}
	if strings.Contains(frame, "Ask anything") {
		t.Fatalf("composer should be hidden while a screen is open: %s", frame)
	}
	chat.HandleKey("", lo18Key{Escape: true})
	if chat.ActiveScreen() {
		t.Fatalf("escape did not close usage screen")
	}
	if !strings.Contains(chat.View(), "Ask anything") {
		t.Fatalf("chat did not return after closing screen")
	}
}
