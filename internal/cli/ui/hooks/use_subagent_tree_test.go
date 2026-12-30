// 子代理树 hook 测试：生命周期事件驱动条目，计数从保存的子 transcript 补齐。
// TS 版用 ink-testing-library 渲染 SubagentTree 组件；Go 版用同包组件渲染文本帧。
//
// 来源：extensions/cli/src/ui/hooks/useSubagentTree.test.tsx
package hooks

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui/components"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/protocol"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

const subagentTreeNow int64 = 1_000_000

func subagentEvent(overrides map[string]any) protocol.AgentEvent {
	event := protocol.AgentEvent{
		SessionID: "parent",
		TurnID:    "Explorer",
		Seq:       1,
		Timestamp: subagentTreeNow,
	}
	for key, value := range overrides {
		switch key {
		case "type":
			event.Type = value.(string)
		case "sessionId":
			event.SessionID = value.(string)
		case "agentName":
			event.AgentName = value.(string)
		case "prompt":
			event.Prompt = value.(string)
		case "childSessionId":
			event.ChildSessionID = value.(string)
		case "content":
			text := value.(string)
			event.Content = &text
		case "success":
			ok := value.(bool)
			event.Success = &ok
		case "cancelled":
			ok := value.(bool)
			event.Cancelled = &ok
		}
	}
	return event
}

func renderHookTree(hook *SubagentTreeHook) string {
	entries := hook.Entries()
	converted := make([]components.SubagentTreeEntry, 0, len(entries))
	for _, entry := range entries {
		converted = append(converted, components.SubagentTreeEntry{
			ID:           entry.ID,
			AgentType:    entry.AgentType,
			Description:  entry.Description,
			Status:       string(entry.Status),
			ToolUses:     entry.ToolUses,
			Tokens:       entry.Tokens,
			LastToolInfo: entry.LastToolInfo,
			Error:        entry.Error,
			StartedAt:    entry.StartedAt,
			FinishedAt:   entry.FinishedAt,
		})
	}
	active := true
	lines := components.RenderSubagentTree(components.SubagentTreeProps{
		Entries: converted,
		Active:  &active,
		Now:     func() int64 { return subagentTreeNow + 1000 },
		Columns: 100,
	})
	return strings.Join(lines, "\n")
}

type subagentTreeMocks struct {
	children []session.ExtendedSessionMetadata
	loaded   *core.Session
}

func setupSubagentTreeTest(t *testing.T) (*SubagentTreeHook, *subagentTreeMocks) {
	t.Helper()
	prevLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(prevLocale) })
	prevList := subagentTreeListSubagentSessions
	prevLoad := subagentTreeLoadSessionByID
	mocks := &subagentTreeMocks{}
	subagentTreeListSubagentSessions = func(string) []session.ExtendedSessionMetadata {
		return mocks.children
	}
	subagentTreeLoadSessionByID = func(string) *core.Session {
		return mocks.loaded
	}
	protocol.ResetAgentEventBus()
	hook := UseSubagentTree(UseSubagentTreeOptions{ParentSessionID: "parent"})
	t.Cleanup(func() {
		hook.Close()
		protocol.ResetAgentEventBus()
		subagentTreeListSubagentSessions = prevList
		subagentTreeLoadSessionByID = prevLoad
	})
	return hook, mocks
}

func TestUseSubagentTreeRendersDelegatedRun(t *testing.T) {
	hook, _ := setupSubagentTreeTest(t)
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":      "subagent.started",
		"agentName": "Explore",
		"prompt":    "map the auth flow",
	}))
	frame := renderHookTree(hook)
	for _, want := range []string{"└─ Explore", "map the auth flow", "Initializing"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
}

func TestUseSubagentTreeIgnoresAnotherSession(t *testing.T) {
	hook, _ := setupSubagentTreeTest(t)
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":      "subagent.started",
		"sessionId": "other",
		"agentName": "Explore",
		"prompt":    "not ours",
	}))
	frame := renderHookTree(hook)
	if strings.Contains(frame, "Explore") {
		t.Fatalf("frame should not contain Explore:\n%s", frame)
	}
}

func TestUseSubagentTreeFillsCountersFromSavedTranscript(t *testing.T) {
	hook, mocks := setupSubagentTreeTest(t)
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":      "subagent.started",
		"agentName": "Explore",
		"prompt":    "map the auth flow",
	}))

	mocks.children = []session.ExtendedSessionMetadata{{
		BaseSessionMetadata: core.BaseSessionMetadata{SessionID: "child-1", SubagentType: "Explore"},
	}}
	mocks.loaded = &core.Session{
		History: []core.ChatHistoryItem{{
			Message: core.ChatMessage{
				Role:      "assistant",
				Content:   "",
				ToolCalls: []core.ToolCallDelta{{}, {}},
				Usage:     &core.Usage{PromptTokens: 120, CompletionTokens: 30},
			},
		}},
	}
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":      "subagent.finished",
		"agentName": "Explore",
		"content":   "all done",
		"success":   true,
	}))

	frame := renderHookTree(hook)
	for _, want := range []string{"Done", "2 tool uses", "150 tokens"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q:\n%s", want, frame)
		}
	}
}

func TestUseSubagentTreeMatchesParallelRunsByChildSessionID(t *testing.T) {
	hook, _ := setupSubagentTreeTest(t)
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":           "subagent.started",
		"agentName":      "Explore",
		"childSessionId": "child-a",
		"prompt":         "first",
	}))
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":           "subagent.started",
		"agentName":      "Explore",
		"childSessionId": "child-b",
		"prompt":         "second",
	}))
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":           "subagent.finished",
		"agentName":      "Explore",
		"childSessionId": "child-b",
		"content":        "done",
		"success":        true,
	}))

	lines := strings.Split(renderHookTree(hook), "\n")
	statusAfter := func(description string) string {
		index := -1
		for i, line := range lines {
			if strings.Contains(line, description) {
				index = i
				break
			}
		}
		if index < 0 {
			return ""
		}
		for _, line := range lines[index+1:] {
			if strings.Contains(line, "Initializing") || strings.Contains(line, "Done") || strings.Contains(line, "Failed") {
				return line
			}
		}
		return ""
	}
	if !strings.Contains(statusAfter("first"), "Initializing") {
		t.Fatalf("first status = %q, want Initializing", statusAfter("first"))
	}
	if !strings.Contains(statusAfter("second"), "Done") {
		t.Fatalf("second status = %q, want Done", statusAfter("second"))
	}
}

func TestUseSubagentTreeShowsChildWaitingForInput(t *testing.T) {
	hook, _ := setupSubagentTreeTest(t)
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":           "subagent.started",
		"agentName":      "Explore",
		"childSessionId": "child-a",
		"prompt":         "first",
	}))
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":           "subagent.ping",
		"agentName":      "Explore",
		"childSessionId": "child-a",
		"content":        "Which migration?",
	}))
	frame := renderHookTree(hook)
	if !strings.Contains(frame, "Waiting for parent: Which migration?") {
		t.Fatalf("frame missing waiting text:\n%s", frame)
	}
	if strings.Contains(frame, "Done") {
		t.Fatalf("frame should not contain Done:\n%s", frame)
	}
}

func TestUseSubagentTreeMarksCancelledRun(t *testing.T) {
	hook, _ := setupSubagentTreeTest(t)
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":           "subagent.started",
		"agentName":      "Explore",
		"childSessionId": "child-a",
		"prompt":         "map the auth flow",
	}))
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":           "subagent.finished",
		"agentName":      "Explore",
		"childSessionId": "child-a",
		"content":        "cancelled by user",
		"success":        false,
		"cancelled":      true,
	}))
	frame := renderHookTree(hook)
	if !strings.Contains(frame, "Cancelled") {
		t.Fatalf("frame missing Cancelled:\n%s", frame)
	}
	if strings.Contains(frame, "Failed") {
		t.Fatalf("frame should not contain Failed:\n%s", frame)
	}
}

func TestUseSubagentTreeMarksFailedRunWithError(t *testing.T) {
	hook, _ := setupSubagentTreeTest(t)
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":      "subagent.started",
		"agentName": "Explore",
		"prompt":    "map the auth flow",
	}))
	protocol.PublishAgentEvent(subagentEvent(map[string]any{
		"type":      "subagent.finished",
		"agentName": "Explore",
		"content":   "model unavailable",
		"success":   false,
	}))
	frame := renderHookTree(hook)
	if !strings.Contains(frame, "Failed: model unavailable") {
		t.Fatalf("frame missing failure text:\n%s", frame)
	}
}
