// 文件用途：子代理生命周期事件测试（1:1 翻译自 executor.events.test.ts）：
// 成功运行发出 started/reported/finished、失败带 success=false、子会话在派发
// 开始时创建并持久化失败信息、取消运行标为 cancelled 并写入取消提示。
//
// 来源：extensions/cli/src/subagent/executor.events.test.ts
package subagent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

type execEventsHarness struct {
	mu       sync.Mutex
	sessions map[string]*subagent.SessionSnapshot
	seq      int
	events   []map[string]any
}

func installExecEventsHarness(t *testing.T) *execEventsHarness {
	t.Helper()
	h := &execEventsHarness{sessions: map[string]*subagent.SessionSnapshot{}}
	prevSave := subagent.SaveSubagentSessionHook
	prevUpdate := subagent.UpdateSubagentSessionHook
	prevLoad := subagent.LoadSessionHook
	prevTurn := subagent.RunAgentTurnHook
	prevPublish := subagent.PublishAgentEvent
	prevMember := subagent.GetCurrentTeamRunMemberHook
	prevTeam := subagent.GetSessionActiveTeamHook
	prevTeams := subagent.LoadTeamsHook
	subagent.GetCurrentTeamRunMemberHook = nil
	subagent.GetSessionActiveTeamHook = nil
	subagent.LoadTeamsHook = nil
	subagent.SaveSubagentSessionHook = func(parentSessionID, subagentType string, history []core.ChatHistoryItem, delegationDepth int) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.seq++
		id := "child-" + itoaExec(h.seq)
		session := &subagent.SessionSnapshot{
			SessionID:       id,
			ParentSessionID: parentSessionID,
			SubagentType:    subagentType,
			History:         append([]core.ChatHistoryItem{}, history...),
			DelegationDepth: delegationDepth,
		}
		h.sessions[id] = session
		copied := *session
		return &copied
	}
	subagent.UpdateSubagentSessionHook = func(sessionID string, patch subagent.SubagentSessionPatch) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		session, ok := h.sessions[sessionID]
		if !ok {
			return nil
		}
		if patch.History != nil {
			session.History = append([]core.ChatHistoryItem{}, patch.History...)
		}
		if patch.Notice != "" {
			session.History = append(session.History, core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "user", Content: patch.Notice},
				ContextItems: []core.ContextItemWithID{},
			})
		}
		copied := *session
		return &copied
	}
	subagent.LoadSessionHook = func(sessionID string) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		session, ok := h.sessions[sessionID]
		if !ok {
			return nil
		}
		copied := *session
		return &copied
	}
	subagent.PublishAgentEvent = func(event map[string]any) {
		h.mu.Lock()
		h.events = append(h.events, event)
		h.mu.Unlock()
	}
	t.Cleanup(func() {
		subagent.SaveSubagentSessionHook = prevSave
		subagent.UpdateSubagentSessionHook = prevUpdate
		subagent.LoadSessionHook = prevLoad
		subagent.RunAgentTurnHook = prevTurn
		subagent.PublishAgentEvent = prevPublish
		subagent.GetCurrentTeamRunMemberHook = prevMember
		subagent.GetSessionActiveTeamHook = prevTeam
		subagent.LoadTeamsHook = prevTeams
		subagent.ResetSubagentLimiter(8)
		subagent.ResetPowerPolicyRuntime()
	})
	return h
}

func itoaExec(value int) string {
	if value == 0 {
		return "0"
	}
	digits := []byte{}
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}

func evAgentState(name string) *subagent.ModelServiceState {
	return &subagent.ModelServiceState{
		Model: &subagent.SubAgentModel{Name: name},
	}
}

func evParentContext() *subagent.AgentRunContext {
	return &subagent.AgentRunContext{
		ID:              "parent-1",
		DelegationDepth: 0,
		SystemMessage:   "",
		Permissions:     permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{}},
		Mode:            "default",
		AbortSignal:     context.Background(),
	}
}

func evFindEvent(events []map[string]any, eventType string) map[string]any {
	for _, event := range events {
		if event["type"] == eventType {
			return event
		}
	}
	return nil
}

func evLastAssistantContent(history []core.ChatHistoryItem) string {
	if len(history) == 0 {
		return ""
	}
	text, _ := history[len(history)-1].Message.Content.(string)
	return text
}

func TestSubagentEventsEmitStartedReportedFinished(t *testing.T) {
	h := installExecEventsHarness(t)
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		request.ChatHistory.AddAssistantMessage("R1: PASS - tests ran", nil, nil, "")
		return nil
	}
	result := subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
		Agent:           evAgentState("tester"),
		Prompt:          "run the tests",
		ParentSessionID: "parent-1",
		AbortContext:    context.Background(),
		ParentContext:   evParentContext(),
	})
	if result == nil || !result.Success {
		t.Fatalf("result = %+v", result)
	}
	types := []string{}
	for _, event := range h.events {
		types = append(types, event["type"].(string))
	}
	want := []string{"subagent.started", "subagent.reported", "subagent.finished"}
	if len(types) != len(want) {
		t.Fatalf("types = %v", types)
	}
	for i := range want {
		if types[i] != want[i] {
			t.Fatalf("types = %v", types)
		}
	}
	if h.events[0]["agentName"] != "tester" || h.events[0]["prompt"] != "run the tests" {
		t.Fatalf("started = %#v", h.events[0])
	}
	if h.events[1]["agentName"] != "tester" {
		t.Fatalf("reported = %#v", h.events[1])
	}
	if h.events[2]["agentName"] != "tester" || h.events[2]["success"] != true {
		t.Fatalf("finished = %#v", h.events[2])
	}
	for _, event := range h.events {
		if event["sessionId"] != "parent-1" {
			t.Fatalf("event sessionId = %#v", event["sessionId"])
		}
	}
}

func TestSubagentEventsEmitFailureWithError(t *testing.T) {
	h := installExecEventsHarness(t)
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		return errors.New("model offline")
	}
	result := subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
		Agent:           evAgentState("tester"),
		Prompt:          "run the tests",
		ParentSessionID: "parent-1",
		AbortContext:    context.Background(),
		ParentContext:   evParentContext(),
	})
	if result == nil || result.Success {
		t.Fatalf("result = %+v", result)
	}
	finished := evFindEvent(h.events, "subagent.finished")
	if finished == nil || finished["agentName"] != "tester" || finished["success"] != false {
		t.Fatalf("finished = %#v", finished)
	}
}

func TestSubagentEventsCreateChildAtDispatchStartAndPersistFailure(t *testing.T) {
	h := installExecEventsHarness(t)
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		return errors.New("model offline")
	}
	subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
		Agent:           evAgentState("tester"),
		Prompt:          "run the tests",
		ParentSessionID: "parent-1",
		AbortContext:    context.Background(),
		ParentContext:   evParentContext(),
	})
	started := evFindEvent(h.events, "subagent.started")
	if started == nil {
		t.Fatal("no started event")
	}
	childSessionID, _ := started["childSessionId"].(string)
	if childSessionID == "" {
		t.Fatalf("childSessionId = %#v", started["childSessionId"])
	}
	loaded := subagent.LoadSessionHook(childSessionID)
	if loaded == nil {
		t.Fatal("child session not stored")
	}
	if loaded.ParentSessionID != "parent-1" || loaded.SubagentType != "tester" {
		t.Fatalf("loaded = %#v", loaded)
	}
	if !strings.Contains(evLastAssistantContent(loaded.History), "Subagent execution failed: model offline") {
		t.Fatalf("last history = %q", evLastAssistantContent(loaded.History))
	}
	finished := evFindEvent(h.events, "subagent.finished")
	if finished == nil || finished["success"] != false {
		t.Fatalf("finished = %#v", finished)
	}
	if _, hasCancelled := finished["cancelled"]; hasCancelled {
		t.Fatalf("unexpected cancelled field: %#v", finished)
	}
}

func TestSubagentEventsReportAbortedRunAsCancelled(t *testing.T) {
	h := installExecEventsHarness(t)
	abortCtx, cancel := context.WithCancel(context.Background())
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		cancel()
		return errors.New("aborted")
	}
	result := subagent.ExecuteSubAgent(context.Background(), subagent.SubAgentExecutionOptions{
		Agent:           evAgentState("tester"),
		Prompt:          "run the tests",
		ParentSessionID: "parent-1",
		AbortContext:    abortCtx,
		AbortCancel:     cancel,
		ParentContext:   evParentContext(),
	})
	if result == nil || result.Success {
		t.Fatalf("result = %+v", result)
	}
	started := evFindEvent(h.events, "subagent.started")
	childSessionID, _ := started["childSessionId"].(string)
	finished := evFindEvent(h.events, "subagent.finished")
	if finished == nil || finished["agentName"] != "tester" || finished["success"] != false || finished["cancelled"] != true {
		t.Fatalf("finished = %#v", finished)
	}
	loaded := subagent.LoadSessionHook(childSessionID)
	if got := evLastAssistantContent(loaded.History); got != subagent.CANCELLED_NOTICE {
		t.Fatalf("last history = %q", got)
	}
}
