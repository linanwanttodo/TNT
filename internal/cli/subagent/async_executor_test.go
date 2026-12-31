// 异步子代理运行时测试（对应 extensions/cli/src/subagent/asyncExecutor.test.ts）。
//
// 说明：Go 侧异步执行器直接调用 ExecuteSubAgent（没有可替换的 executeSubAgent
// 函数变量），所以测试通过 RunAgentTurnHook 注入假模型轮次、通过会话钩子
// （SaveSubagentSessionHook / UpdateSubagentSessionHook / LoadSessionHook）
// 注入内存会话存储。TS 用 engineServices 模拟的活动会话队列在 Go 侧
// publishCompletion 以 background ctx 调用注入，会走父历史写入路径；因此完成
// 注入断言检查父历史内容而不是 enqueueMessage。
//
// 来源：extensions/cli/src/subagent/asyncExecutor.test.ts
package subagent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

type aeSession struct {
	sessionID       string
	parentSessionID string
	subagentType    string
	history         []core.ChatHistoryItem
	pending         []string
}

type aeHarness struct {
	mu          sync.Mutex
	sessions    map[string]*aeSession
	seq         int
	events      []map[string]any
	turnCalls   int
	turnFn      func(ctx context.Context, request subagent.AgentTurnRequest) error
	updateCalls int
}

func newAEHarness(t *testing.T) *aeHarness {
	t.Helper()
	h := &aeHarness{sessions: map[string]*aeSession{
		"parent-1": {sessionID: "parent-1"},
	}}
	h.turnFn = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		request.ChatHistory.AddAssistantMessage("done", nil, nil, "")
		return nil
	}
	prevSave := subagent.SaveSubagentSessionHook
	prevUpdate := subagent.UpdateSubagentSessionHook
	prevLoad := subagent.LoadSessionHook
	prevTurn := subagent.RunAgentTurnHook
	prevPublish := subagent.PublishAgentEvent
	subagent.ClearAsyncSubagentRuns()
	subagent.ClearInjectedSubagentCompletions()
	subagent.PublishAgentEvent = func(event map[string]any) {
		h.mu.Lock()
		h.events = append(h.events, event)
		h.mu.Unlock()
	}
	subagent.SaveSubagentSessionHook = func(parentSessionID, subagentType string, history []core.ChatHistoryItem, delegationDepth int) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.seq++
		id := "child-" + itoaInt(h.seq)
		session := &aeSession{
			sessionID:       id,
			parentSessionID: parentSessionID,
			subagentType:    subagentType,
			history:         append([]core.ChatHistoryItem{}, history...),
		}
		h.sessions[id] = session
		return &subagent.SessionSnapshot{SessionID: id, ParentSessionID: parentSessionID, SubagentType: subagentType, History: append([]core.ChatHistoryItem{}, history...)}
	}
	subagent.UpdateSubagentSessionHook = func(sessionID string, patch subagent.SubagentSessionPatch) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.updateCalls++
		session, ok := h.sessions[sessionID]
		if !ok {
			session = &aeSession{sessionID: sessionID}
			h.sessions[sessionID] = session
		}
		if patch.History != nil {
			session.history = append([]core.ChatHistoryItem{}, patch.History...)
		}
		if patch.PendingMessagesSet {
			session.pending = append([]string{}, patch.PendingMessages...)
		}
		return &subagent.SessionSnapshot{SessionID: sessionID, ParentSessionID: session.parentSessionID, SubagentType: session.subagentType, History: append([]core.ChatHistoryItem{}, session.history...), PendingSubagentMessages: append([]string{}, session.pending...)}
	}
	subagent.LoadSessionHook = func(sessionID string) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		session, ok := h.sessions[sessionID]
		if !ok {
			return nil
		}
		return &subagent.SessionSnapshot{
			SessionID:               session.sessionID,
			ParentSessionID:         session.parentSessionID,
			SubagentType:            session.subagentType,
			History:                 append([]core.ChatHistoryItem{}, session.history...),
			PendingSubagentMessages: append([]string{}, session.pending...),
		}
	}
	subagent.RunAgentTurnHook = func(ctx context.Context, request subagent.AgentTurnRequest) error {
		h.mu.Lock()
		h.turnCalls++
		fn := h.turnFn
		h.mu.Unlock()
		return fn(ctx, request)
	}
	t.Cleanup(func() {
		subagent.SaveSubagentSessionHook = prevSave
		subagent.UpdateSubagentSessionHook = prevUpdate
		subagent.LoadSessionHook = prevLoad
		subagent.RunAgentTurnHook = prevTurn
		subagent.PublishAgentEvent = prevPublish
		subagent.ClearAsyncSubagentRuns()
		subagent.ClearInjectedSubagentCompletions()
	})
	return h
}

func itoaInt(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}

func (h *aeHarness) setTurn(fn func(ctx context.Context, request subagent.AgentTurnRequest) error) {
	h.mu.Lock()
	h.turnFn = fn
	h.mu.Unlock()
}

func (h *aeHarness) turnCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.turnCalls
}

func (h *aeHarness) eventsSnapshot() []map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]map[string]any{}, h.events...)
}

func (h *aeHarness) historyTexts(sessionID string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	session, ok := h.sessions[sessionID]
	if !ok {
		return nil
	}
	out := []string{}
	for _, item := range session.history {
		if text, ok := item.Message.Content.(string); ok {
			out = append(out, item.Message.Role+":"+text)
		} else {
			out = append(out, item.Message.Role+":")
		}
	}
	return out
}

func (h *aeHarness) pendingOf(sessionID string) []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	if session, ok := h.sessions[sessionID]; ok {
		return append([]string{}, session.pending...)
	}
	return nil
}

func aeWaitFor(t *testing.T, check func() bool, label string) {
	t.Helper()
	// 工作区隔离要起 git worktree，慢速 CI（尤其 macOS 与 Windows）上留足时间。
	deadline := time.Now().Add(30 * time.Second)
	for !check() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", label)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func aeAgent() *subagent.ModelServiceState {
	return &subagent.ModelServiceState{Model: &subagent.SubAgentModel{Name: "explore"}}
}

func aeParentContext() *subagent.AgentRunContext {
	return &subagent.AgentRunContext{ID: "parent-1", DelegationDepth: 0, SystemMessage: "", Mode: "default"}
}

func aeEventOf(events []map[string]any, kind string) map[string]any {
	for _, event := range events {
		if event["type"] == kind {
			return event
		}
	}
	return nil
}

func TestAsyncSubagentRuntime(t *testing.T) {
	t.Run("returns a run id before the delegated turn finishes", func(t *testing.T) {
		h := newAEHarness(t)
		release := make(chan struct{})
		h.setTurn(func(ctx context.Context, request subagent.AgentTurnRequest) error {
			<-release
			request.ChatHistory.AddAssistantMessage("report", nil, nil, "")
			return nil
		})
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			Agent:           aeAgent(),
			Prompt:          "inspect the repo",
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		if dispatched.SessionID != "child-1" || dispatched.Status != subagent.RunStatusRunning || dispatched.RealmID == 0 {
			t.Fatalf("dispatched = %+v", dispatched)
		}
		if run := subagent.GetSubagentRun(dispatched.RunID); run == nil || run.Status != subagent.RunStatusRunning {
			t.Fatalf("run = %+v", run)
		}
		close(release)
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(dispatched.RunID)
			return run != nil && run.Status == subagent.RunStatusDone
		}, "run done")
		notice := aeEventOf(h.eventsSnapshot(), "notice")
		if notice == nil || notice["sessionId"] != "parent-1" || !strings.Contains(notice["message"].(string), "child-1") {
			t.Fatalf("events = %v", h.eventsSnapshot())
		}
		// 完成也作为用户消息写入父会话历史，带标记、子会话 id 与 TaskOutput 指针。
		aeWaitFor(t, func() bool {
			for _, line := range h.historyTexts("child-1") {
				_ = line
			}
			return true
		}, "history")
		completed := false
		for _, session := range h.sessions {
			for _, item := range session.history {
				if text, ok := item.Message.Content.(string); ok && strings.Contains(text, subagent.SUBAGENT_COMPLETION_MARKER) {
					if !strings.Contains(text, "child-1") || !strings.Contains(text, "TaskOutput") {
						t.Fatalf("completion = %q", text)
					}
					completed = true
				}
			}
		}
		if !completed {
			t.Fatal("completion not injected")
		}
	})

	t.Run("stores worktree isolation in the runtime config", func(t *testing.T) {
		h := newAEHarness(t)
		isolation := "worktree"
		maxTurns := 5
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			SubagentRuntimeConfig: subagent.SubagentRuntimeConfig{Isolation: &isolation, MaxTurns: &maxTurns},
			Agent:                 aeAgent(),
			Prompt:                "inspect the repo",
			ParentSessionID:       "parent-1",
			ParentContext:         aeParentContext(),
		})
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(dispatched.RunID)
			return run != nil && run.Status == subagent.RunStatusDone
		}, "run done")
		run := subagent.GetSubagentRun(dispatched.RunID)
		if run.Config.Isolation == nil || *run.Config.Isolation != "worktree" {
			t.Fatalf("config = %+v", run.Config)
		}
		if run.Config.MaxTurns == nil || *run.Config.MaxTurns != 5 {
			t.Fatalf("config = %+v", run.Config)
		}
		_ = h
	})

	t.Run("preserves the original runtime config when a finished child resumes", func(t *testing.T) {
		newAEHarness(t)
		isolation := "worktree"
		maxTurns := 5
		mode := permissions.PermissionMode("plan")
		config := subagent.SubagentRuntimeConfig{
			Isolation:      &isolation,
			MaxTurns:       &maxTurns,
			AllowedTools:   []string{"Read"},
			PermissionMode: &mode,
			Skills:         []string{"review"},
		}
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			SubagentRuntimeConfig: config,
			Agent:                 aeAgent(),
			Prompt:                "inspect the repo",
			ParentSessionID:       "parent-1",
			ParentContext:         aeParentContext(),
		})
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(dispatched.RunID)
			return run != nil && run.Status == subagent.RunStatusDone
		}, "run done")
		resumed := subagent.ResumeSubagentRun(context.Background(), "child-1", "continue", subagent.ResumeSubagentOptions{
			Agent:           aeAgent(),
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		if resumed == nil {
			t.Fatal("resume = nil")
		}
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(resumed.RunID)
			return run != nil && (run.Status == subagent.RunStatusDone || run.Status == subagent.RunStatusFailed)
		}, "resumed run settles")
		run := subagent.GetSubagentRun(resumed.RunID)
		// 恢复运行沿用原配置：isolation / maxTurns / allowedTools / permissionMode / skills。
		if run.Config.Isolation == nil || *run.Config.Isolation != "worktree" || run.Config.MaxTurns == nil || *run.Config.MaxTurns != 5 {
			t.Fatalf("config = %+v", run.Config)
		}
		if len(run.Config.AllowedTools) != 1 || run.Config.AllowedTools[0] != "Read" {
			t.Fatalf("allowedTools = %v", run.Config.AllowedTools)
		}
		if run.Config.PermissionMode == nil || string(*run.Config.PermissionMode) != "plan" {
			t.Fatalf("permissionMode = %v", run.Config.PermissionMode)
		}
		if len(run.Config.Skills) != 1 || run.Config.Skills[0] != "review" {
			t.Fatalf("skills = %v", run.Config.Skills)
		}
	})

	t.Run("keeps a running steer in the durable inbox across transcript saves", func(t *testing.T) {
		h := newAEHarness(t)
		release := make(chan struct{})
		var secondHistory []string
		h.setTurn(func(ctx context.Context, request subagent.AgentTurnRequest) error {
			if h.turnCount() == 1 {
				<-release
				request.ChatHistory.AddAssistantMessage("first done", nil, nil, "")
				return nil
			}
			history := request.ChatHistory.GetHistory()
			for _, item := range history {
				if text, ok := item.Message.Content.(string); ok {
					secondHistory = append(secondHistory, item.Message.Role+":"+text)
				}
			}
			request.ChatHistory.AddAssistantMessage("follow-up done", nil, nil, "")
			return nil
		})
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			Agent:           aeAgent(),
			Prompt:          "inspect the repo",
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		aeWaitFor(t, func() bool { return h.turnCount() == 1 }, "first turn")
		if resumed := subagent.ResumeSubagentRun(context.Background(), dispatched.SessionID, "also check tests", subagent.ResumeSubagentOptions{
			Agent:           aeAgent(),
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		}); resumed == nil {
			t.Fatal("steer resume = nil")
		}
		h.mu.Lock()
		h.sessions[dispatched.SessionID].history = []core.ChatHistoryItem{{
			Message:      core.ChatMessage{Role: "assistant", Content: "overwritten"},
			ContextItems: []core.ContextItemWithID{},
		}}
		h.mu.Unlock()
		close(release)
		aeWaitFor(t, func() bool { return h.turnCount() >= 2 }, "second turn")
		found := false
		for _, entry := range secondHistory {
			if entry == "user:also check tests" {
				found = true
			}
		}
		if !found {
			t.Fatalf("second history = %v", secondHistory)
		}
		aeWaitFor(t, func() bool { return len(h.pendingOf(dispatched.SessionID)) == 0 }, "pending drained")
	})

	t.Run("aborts the live child when the parent stops it", func(t *testing.T) {
		h := newAEHarness(t)
		h.setTurn(func(ctx context.Context, request subagent.AgentTurnRequest) error {
			<-ctx.Done()
			return ctx.Err()
		})
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			Agent:           aeAgent(),
			Prompt:          "inspect the repo",
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		aeWaitFor(t, func() bool { return h.turnCount() == 1 }, "turn started")
		if subagent.StopSubagentRun(dispatched.RunID, "other-parent") {
			t.Fatal("foreign parent stopped run")
		}
		if run := subagent.GetSubagentRun(dispatched.RunID); run == nil || run.Status == subagent.RunStatusCancelled {
			t.Fatalf("run = %+v", run)
		}
		if !subagent.StopSubagentRun(dispatched.RunID, "parent-1") {
			t.Fatal("parent could not stop run")
		}
		run := subagent.GetSubagentRun(dispatched.RunID)
		if run.Status != subagent.RunStatusCancelled || run.Result == nil || run.Result.Success || run.Result.Error != "Subagent cancelled by user." {
			t.Fatalf("run = %+v result=%+v", run, run.Result)
		}
		finished := aeEventOf(h.eventsSnapshot(), "subagent.finished")
		if finished == nil || finished["success"] != false || finished["cancelled"] != true || finished["childSessionId"] != dispatched.SessionID {
			t.Fatalf("events = %v", h.eventsSnapshot())
		}
		notice := aeEventOf(h.eventsSnapshot(), "notice")
		if notice == nil || !strings.Contains(notice["message"].(string), "cancelled") {
			t.Fatalf("notice = %v", notice)
		}
	})

	t.Run("rejects a root session as a resume target", func(t *testing.T) {
		h := newAEHarness(t)
		h.mu.Lock()
		h.sessions["root-session"] = &aeSession{
			sessionID: "root-session",
			history:   []core.ChatHistoryItem{{Message: core.ChatMessage{Role: "user", Content: "original"}, ContextItems: []core.ContextItemWithID{}}},
		}
		h.mu.Unlock()
		result := subagent.ResumeSubagentRun(context.Background(), "root-session", "injected follow-up", subagent.ResumeSubagentOptions{
			Agent:           aeAgent(),
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		if result != nil {
			t.Fatalf("result = %+v", result)
		}
		time.Sleep(20 * time.Millisecond)
		if h.turnCount() != 0 {
			t.Fatal("turn ran for rejected resume")
		}
	})

	t.Run("rejects a child owned by another parent", func(t *testing.T) {
		h := newAEHarness(t)
		h.mu.Lock()
		h.sessions["child-1"] = &aeSession{sessionID: "child-1", parentSessionID: "foreign-parent", subagentType: "explore"}
		h.mu.Unlock()
		result := subagent.ResumeSubagentRun(context.Background(), "child-1", "inject this", subagent.ResumeSubagentOptions{
			Agent:           aeAgent(),
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		if result != nil {
			t.Fatalf("result = %+v", result)
		}
		if h.turnCount() != 0 {
			t.Fatal("turn ran for rejected resume")
		}
	})

	t.Run("keeps a sibling-resumed run owned by the shared parent", func(t *testing.T) {
		h := newAEHarness(t)
		h.mu.Lock()
		h.sessions["child-1"] = &aeSession{sessionID: "child-1", parentSessionID: "parent-1", subagentType: "explore"}
		h.sessions["child-2"] = &aeSession{sessionID: "child-2", parentSessionID: "parent-1", subagentType: "tester"}
		h.mu.Unlock()
		result := subagent.ResumeSubagentRun(context.Background(), "child-1", "check tests", subagent.ResumeSubagentOptions{
			Agent:              aeAgent(),
			ParentSessionID:    "child-2",
			RequesterSessionID: "child-2",
			ParentContext:      aeParentContext(),
		})
		if result == nil {
			t.Fatal("resume = nil")
		}
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(result.RunID)
			return run != nil && run.Status == subagent.RunStatusDone
		}, "run done")
		if run := subagent.GetSubagentRun(result.RunID); run.ParentSessionID != "parent-1" {
			t.Fatalf("parentSessionId = %q", run.ParentSessionID)
		}
		_ = h
	})

	t.Run("resumes the same persisted child session with a follow-up", func(t *testing.T) {
		h := newAEHarness(t)
		secondHistoryCh := make(chan []string, 1)
		h.setTurn(func(ctx context.Context, request subagent.AgentTurnRequest) error {
			if h.turnCount() == 2 {
				history := []string{}
				for _, item := range request.ChatHistory.GetHistory() {
					if text, ok := item.Message.Content.(string); ok {
						history = append(history, item.Message.Role+":"+text)
					}
				}
				select {
				case secondHistoryCh <- history:
				default:
				}
			}
			request.ChatHistory.AddAssistantMessage("done", nil, nil, "")
			return nil
		})
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			Agent:           aeAgent(),
			Prompt:          "inspect the repo",
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(dispatched.RunID)
			return run != nil && run.Status == subagent.RunStatusDone
		}, "run done")
		if resumed := subagent.ResumeSubagentRun(context.Background(), dispatched.SessionID, "check the tests too", subagent.ResumeSubagentOptions{
			Agent:           aeAgent(),
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		}); resumed == nil {
			t.Fatal("resume = nil")
		}
		var secondHistory []string
		select {
		case secondHistory = <-secondHistoryCh:
		case <-time.After(5 * time.Second):
			t.Fatal("timed out waiting for second turn history")
		}
		want := []string{"user:inspect the repo", "assistant:done", "user:check the tests too"}
		if strings.Join(secondHistory, "|") != strings.Join(want, "|") {
			t.Fatalf("second history = %v, want %v", secondHistory, want)
		}
	})

	t.Run("stops a background run from a later turn through the session registry", func(t *testing.T) {
		h := newAEHarness(t)
		h.setTurn(func(ctx context.Context, request subagent.AgentTurnRequest) error {
			<-ctx.Done()
			return ctx.Err()
		})
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			Agent:           aeAgent(),
			Prompt:          "inspect the repo",
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		aeWaitFor(t, func() bool { return subagent.BackgroundSubagentRunCount("parent-1") == 1 }, "background count")
		if stopped := subagent.StopAllBackgroundSubagents("other-parent"); stopped != 0 {
			t.Fatalf("other parent stopped %d", stopped)
		}
		if run := subagent.GetSubagentRun(dispatched.RunID); run.Status != subagent.RunStatusRunning {
			t.Fatalf("status = %q", run.Status)
		}
		if stopped := subagent.StopAllBackgroundSubagents("parent-1"); stopped != 1 {
			t.Fatalf("stopped = %d", stopped)
		}
		aeWaitFor(t, func() bool {
			return subagent.GetSubagentRun(dispatched.RunID).Status == subagent.RunStatusCancelled
		}, "run cancelled")
		if subagent.BackgroundSubagentRunCount("parent-1") != 0 {
			t.Fatal("background count != 0")
		}
		if stopped := subagent.StopAllBackgroundSubagents("parent-1"); stopped != 0 {
			t.Fatalf("second stop = %d", stopped)
		}
	})

	t.Run("unregisters a background run that finishes on its own", func(t *testing.T) {
		newAEHarness(t)
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			Agent:           aeAgent(),
			Prompt:          "inspect the repo",
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(dispatched.RunID)
			return run != nil && run.Status == subagent.RunStatusDone
		}, "run done")
		if subagent.BackgroundSubagentRunCount("parent-1") != 0 {
			t.Fatalf("count = %d", subagent.BackgroundSubagentRunCount("parent-1"))
		}
		if stopped := subagent.StopAllBackgroundSubagents("parent-1"); stopped != 0 {
			t.Fatalf("stopped = %d", stopped)
		}
	})

	t.Run("persists the last history update when the run finishes inside the throttle window", func(t *testing.T) {
		h := newAEHarness(t)
		h.setTurn(func(ctx context.Context, request subagent.AgentTurnRequest) error {
			request.ChatHistory.SetHistory([]core.ChatHistoryItem{{
				Message:      core.ChatMessage{Role: "assistant", Content: "partial"},
				ContextItems: []core.ContextItemWithID{},
			}})
			request.ChatHistory.SetHistory([]core.ChatHistoryItem{{
				Message:      core.ChatMessage{Role: "assistant", Content: "final answer"},
				ContextItems: []core.ContextItemWithID{},
			}})
			return nil
		})
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			Agent:           aeAgent(),
			Prompt:          "inspect the repo",
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(dispatched.RunID)
			return run != nil && run.Status == subagent.RunStatusDone
		}, "run done")
		texts := h.historyTexts(dispatched.SessionID)
		if len(texts) == 0 || texts[len(texts)-1] != "assistant:final answer" {
			t.Fatalf("history = %v", texts)
		}
	})

	t.Run("persists the last history update when the run fails inside the throttle window", func(t *testing.T) {
		h := newAEHarness(t)
		h.setTurn(func(ctx context.Context, request subagent.AgentTurnRequest) error {
			request.ChatHistory.SetHistory([]core.ChatHistoryItem{{
				Message:      core.ChatMessage{Role: "assistant", Content: "partial"},
				ContextItems: []core.ContextItemWithID{},
			}})
			request.ChatHistory.SetHistory([]core.ChatHistoryItem{{
				Message:      core.ChatMessage{Role: "assistant", Content: "kept before crash"},
				ContextItems: []core.ContextItemWithID{},
			}})
			return errors.New("child crashed")
		})
		dispatched := subagent.DispatchSubAgent(context.Background(), subagent.AsyncSubAgentOptions{
			Agent:           aeAgent(),
			Prompt:          "inspect the repo",
			ParentSessionID: "parent-1",
			ParentContext:   aeParentContext(),
		})
		aeWaitFor(t, func() bool {
			run := subagent.GetSubagentRun(dispatched.RunID)
			return run != nil && run.Status == subagent.RunStatusFailed
		}, "run failed")
		texts := h.historyTexts(dispatched.SessionID)
		if len(texts) == 0 || texts[len(texts)-1] != "assistant:kept before crash" {
			t.Fatalf("history = %v", texts)
		}
	})
}
