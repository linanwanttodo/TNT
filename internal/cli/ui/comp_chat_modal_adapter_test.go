// 交互弹窗适配测试：把真实权限/问答/命令输入组件接到 TUIChat 上跑按键流转。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func newModalTestChat(t *testing.T) *TUIChat {
	t.Helper()
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })
	RegisterChatModals()
	chat := NewTUIChat(TUIChatProps{Columns: 100, Rows: 30})
	chat.Props.Directory = "proj"
	chat.Props.ModelName = "test:test"
	return chat
}

func TestPermissionModalThroughTUIChat(t *testing.T) {
	chat := newModalTestChat(t)
	chat.SetActiveModals(&PermissionRequestView{
		ToolName:  "Edit",
		ToolArgs:  map[string]any{"file_path": "/tmp/a.txt", "old_string": "a", "new_string": "b"},
		RequestID: "perm-1",
	}, nil, nil)
	view := chat.View()
	if !strings.Contains(view, "Allow this tool call?") || !strings.Contains(view, "1. Allow once") {
		t.Fatalf("权限弹窗未渲染:\n%s", view)
	}

	var requestID string
	var approved, createPolicy, stopStream, forSession bool
	chat.OnPermissionResponse = func(id string, ok bool, policy, stop, session *bool) {
		requestID, approved = id, ok
		createPolicy = policy != nil && *policy
		stopStream = stop != nil && *stop
		forSession = session != nil && *session
	}

	// shift+tab：总是允许并创建策略。
	chat.HandleKey("", KeyState{Tab: true, ShiftTab: true})
	if requestID != "perm-1" || !approved || !createPolicy {
		t.Fatalf("shift+tab 响应 = id %q approved %v policy %v", requestID, approved, createPolicy)
	}

	chat.SetActiveModals(&PermissionRequestView{ToolName: "Bash", ToolArgs: map[string]any{"command": "rm -rf /tmp/x"}, RequestID: "perm-2"}, nil, nil)
	chat.HandleKey("", KeyState{Escape: true})
	if requestID != "perm-2" || approved || !stopStream {
		t.Fatalf("Esc 响应 = id %q approved %v stop %v", requestID, approved, stopStream)
	}

	chat.SetActiveModals(&PermissionRequestView{ToolName: "Bash", ToolArgs: map[string]any{"command": "ls"}, RequestID: "perm-3"}, nil, nil)
	chat.HandleKey("s", KeyState{Input: "s"})
	if requestID != "perm-3" || !approved || !forSession {
		t.Fatalf("s 响应 = id %q approved %v session %v", requestID, approved, forSession)
	}
}

func TestQuizModalThroughTUIChat(t *testing.T) {
	chat := newModalTestChat(t)
	chat.SetActiveModals(nil, &QuizRequestView{
		RequestID: "quiz-1",
		Questions: []coreservices.QuizQuestion{{
			Question: "Pick one",
			Options:  []string{"A", "B"},
		}},
	}, nil)
	view := chat.View()
	if !strings.Contains(view, "Pick one") || !strings.Contains(view, "A") {
		t.Fatalf("问答弹窗未渲染:\n%s", view)
	}

	var answer string
	var custom bool
	var answers []coreservices.QuizItemAnswer
	chat.OnQuizAnswer = func(requestID, value string, isCustom bool, items []coreservices.QuizItemAnswer) {
		answer, custom, answers = value, isCustom, items
	}
	chat.HandleKey("", KeyState{DownArrow: true})
	chat.HandleKey("", KeyState{Return: true})
	if answer != "B" || custom || len(answers) != 1 || answers[0].Answer != "B" {
		t.Fatalf("问答答案 = %q custom %v answers %+v", answer, custom, answers)
	}
	if chat.ActiveQuiz != nil {
		t.Fatalf("回答后应关闭问答弹窗")
	}
}

func TestCommandInputModalThroughTUIChat(t *testing.T) {
	chat := newModalTestChat(t)
	chat.SetActiveModals(nil, nil, &coreservices.CommandInputRequest{RequestID: "cmd-1", Prompt: "Enter token:"})
	if view := chat.View(); !strings.Contains(view, "Enter token:") {
		t.Fatalf("命令输入弹窗未渲染:\n%s", view)
	}
	var value, cancelled string
	chat.OnCommandInputAnswer = func(requestID, input string) { value = input }
	chat.OnCommandInputCancel = func(requestID string) { cancelled = requestID }

	chat.HandleKey("abc", KeyState{Input: "abc"})
	chat.HandleKey("", KeyState{Return: true})
	if value != "abc" {
		t.Fatalf("命令输入答案 = %q", value)
	}

	chat.SetActiveModals(nil, nil, &coreservices.CommandInputRequest{RequestID: "cmd-2", Prompt: "Enter token:"})
	chat.HandleKey("", KeyState{Escape: true})
	if cancelled != "cmd-2" {
		t.Fatalf("命令输入取消 = %q", cancelled)
	}
}
