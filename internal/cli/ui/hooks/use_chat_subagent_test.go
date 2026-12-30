// 斜杠命令委派动作测试：打开子代理选择器不动转录、请求加载父会话、
// 无处理函数时回退为普通输出。
//
// 来源：extensions/cli/src/ui/hooks/useChat.subagent.test.ts
package hooks

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestProcessSlashCommandResultOpensSubagentSelectorWithoutTouchingTranscript(t *testing.T) {
	opened := 0
	setCalls := 0
	newInput := ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:                  SlashCommandResult{OpenSubagentsSelector: true},
		ChatHistory:             []core.ChatHistoryItem{},
		SetChatHistory:          func(func([]core.ChatHistoryItem) []core.ChatHistoryItem) { setCalls++ },
		OnShowSubagentsSelector: func() { opened++ },
	})
	if opened != 1 {
		t.Fatalf("expected selector opened once, got %d", opened)
	}
	if setCalls != 0 {
		t.Fatalf("expected setChatHistory not called")
	}
	if newInput != nil {
		t.Fatalf("expected nil new input, got %q", *newInput)
	}
}

func TestProcessSlashCommandResultLoadsParentSession(t *testing.T) {
	loaded := ""
	newInput := ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{LoadSessionID: "parent-session"},
		ChatHistory:    []core.ChatHistoryItem{},
		OnLoadSession:  func(sessionID string) { loaded = sessionID },
		SetChatHistory: func(func([]core.ChatHistoryItem) []core.ChatHistoryItem) {},
	})
	if loaded != "parent-session" {
		t.Fatalf("expected parent session loaded, got %q", loaded)
	}
	if newInput != nil {
		t.Fatalf("expected nil new input, got %q", *newInput)
	}
}

func TestProcessSlashCommandResultFallsBackToPlainOutput(t *testing.T) {
	recorder := newHistoryRecorder([]core.ChatHistoryItem{})
	ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:         SlashCommandResult{LoadSessionID: "parent-session", Output: "no parent"},
		ChatHistory:    []core.ChatHistoryItem{},
		SetChatHistory: recorder.setter(),
	})
	if len(recorder.snapshots) != 1 {
		t.Fatalf("expected one setChatHistory update, got %d", len(recorder.snapshots))
	}
}
