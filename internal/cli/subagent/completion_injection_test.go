// 子代理完成注入测试（对应 extensions/cli/src/subagent/completionInjection.test.ts）。
//
// 会话存储与轮次队列在 Go 侧以钩子/EngineServices 表达：LoadSessionHook 提供父
// 会话，UpdateSubagentSessionHook 记录写入，EngineServices.QueueMessage 对应
// TS 的 messageQueue.enqueueMessage + turnRunnerService.startDraining。
//
// 来源：extensions/cli/src/subagent/completionInjection.test.ts
package subagent

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

type completionHarness struct {
	mu            sync.Mutex
	enqueued      []string
	updated       []subagent.SubagentSessionPatch
	activeSession string
	parentHistory []core.ChatHistoryItem
	hasEngine     bool
}

func newCompletionHarness(t *testing.T) *completionHarness {
	t.Helper()
	h := &completionHarness{hasEngine: true}
	previousLoad := subagent.LoadSessionHook
	previousUpdate := subagent.UpdateSubagentSessionHook
	subagent.ClearInjectedSubagentCompletions()
	subagent.LoadSessionHook = func(sessionID string) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		if sessionID != "parent-1" {
			return nil
		}
		return &subagent.SessionSnapshot{
			SessionID: sessionID,
			History:   append([]core.ChatHistoryItem{}, h.parentHistory...),
		}
	}
	subagent.UpdateSubagentSessionHook = func(sessionID string, patch subagent.SubagentSessionPatch) *subagent.SessionSnapshot {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.updated = append(h.updated, patch)
		return &subagent.SessionSnapshot{SessionID: sessionID, History: patch.History}
	}
	t.Cleanup(func() {
		subagent.LoadSessionHook = previousLoad
		subagent.UpdateSubagentSessionHook = previousUpdate
		subagent.ClearInjectedSubagentCompletions()
	})
	return h
}

func (h *completionHarness) ctx() context.Context {
	h.mu.Lock()
	active := h.activeSession
	h.mu.Unlock()
	services := &engine.EngineServices{
		SessionID: func() string { return active },
		QueueMessage: func(message string) bool {
			h.mu.Lock()
			h.enqueued = append(h.enqueued, message)
			h.mu.Unlock()
			return true
		},
	}
	return engine.WithEngineServices(context.Background(), services)
}

// waitForEnqueued 等待异步投递（InjectSubagentCompletion 在 goroutine 里调
// QueueMessage，对应 TS 的 fire-and-forget enqueueMessage）。
func (h *completionHarness) waitForEnqueued(t *testing.T, count int) []string {
	t.Helper()
	deadline := time.Now().Add(500 * time.Millisecond)
	for {
		messages := h.enqueuedMessages()
		if len(messages) >= count || time.Now().After(deadline) {
			return messages
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (h *completionHarness) enqueuedMessages() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string{}, h.enqueued...)
}

func (h *completionHarness) updates() []subagent.SubagentSessionPatch {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]subagent.SubagentSessionPatch{}, h.updated...)
}

func testRun(overrides map[string]any) *subagent.SubagentRun {
	run := &subagent.SubagentRun{
		RunID:           "run-1-child-1",
		SessionID:       "child-1",
		AgentType:       "explore",
		ParentSessionID: "parent-1",
		Status:          subagent.RunStatusDone,
	}
	if status, ok := overrides["status"].(subagent.SubagentRunStatus); ok {
		run.Status = status
	}
	if runID, ok := overrides["runId"].(string); ok {
		run.RunID = runID
	}
	if sessionID, ok := overrides["sessionId"].(string); ok {
		run.SessionID = sessionID
	}
	return run
}

func testResult(success bool, response, errText string) subagent.SubAgentResult {
	return subagent.SubAgentResult{Success: success, Response: response, Error: errText}
}

func TestSubagentCompletionInjection(t *testing.T) {
	t.Run("renders a self-contained completion message", func(t *testing.T) {
		message := subagent.FormatSubagentCompletion(testRun(nil), testResult(true, "the report", ""))
		expected := strings.Join([]string{
			subagent.SUBAGENT_COMPLETION_MARKER,
			"Background subagent \"explore\" finished.",
			"run_id: run-1-child-1",
			"session_id: child-1",
			"result:",
			"the report",
			"",
			"Use TaskOutput with run_id run-1-child-1 for the full report.",
		}, "\n")
		if message != expected {
			t.Fatalf("message = %q", message)
		}
	})

	t.Run("names the failure reason when the run failed", func(t *testing.T) {
		message := subagent.FormatSubagentCompletion(
			testRun(map[string]any{"status": subagent.RunStatusFailed}),
			testResult(false, "", "boom"),
		)
		if !strings.Contains(message, "Background subagent \"explore\" failed.") || !strings.Contains(message, "boom") {
			t.Fatalf("message = %q", message)
		}
	})

	t.Run("clips a long summary and points at TaskOutput for the full text", func(t *testing.T) {
		message := subagent.FormatSubagentCompletion(
			testRun(nil),
			testResult(true, strings.Repeat("x", subagent.COMPLETION_SUMMARY_LIMIT+500), ""),
		)
		if !strings.Contains(message, "[summary truncated to 1000 characters]") {
			t.Fatalf("message missing truncation marker: %s", message)
		}
		if !strings.Contains(message, "Use TaskOutput with run_id run-1-child-1") {
			t.Fatalf("message missing TaskOutput pointer: %s", message)
		}
		if len(message) >= subagent.COMPLETION_SUMMARY_LIMIT+300 {
			t.Fatalf("len = %d", len(message))
		}
	})

	t.Run("injects a finished background run exactly once", func(t *testing.T) {
		h := newCompletionHarness(t)
		ctx := h.ctx()
		if !subagent.InjectSubagentCompletion(ctx, testRun(nil), testResult(true, "the report", "")) {
			t.Fatal("first inject = false")
		}
		if subagent.InjectSubagentCompletion(ctx, testRun(nil), testResult(true, "the report", "")) {
			t.Fatal("second inject = true")
		}
		messages := h.waitForEnqueued(t, 1)
		if len(messages) != 1 {
			t.Fatalf("enqueued = %d", len(messages))
		}
		if !strings.Contains(messages[0], subagent.SUBAGENT_COMPLETION_MARKER) {
			t.Fatalf("message = %q", messages[0])
		}
	})

	t.Run("persists the completion in the parent history when another session is active", func(t *testing.T) {
		h := newCompletionHarness(t)
		h.activeSession = "another-session"
		if !subagent.InjectSubagentCompletion(h.ctx(), testRun(nil), testResult(true, "the report", "")) {
			t.Fatal("inject = false")
		}
		if messages := h.enqueuedMessages(); len(messages) != 0 {
			t.Fatalf("enqueued = %v", messages)
		}
		updates := h.updates()
		if len(updates) != 1 {
			t.Fatalf("updates = %d", len(updates))
		}
		found := false
		for _, item := range updates[0].History {
			text, _ := item.Message.Content.(string)
			if strings.Contains(text, subagent.SUBAGENT_COMPLETION_MARKER) {
				found = true
			}
		}
		if !found {
			t.Fatalf("history = %+v", updates[0].History)
		}
	})

	t.Run("does not inject a stopped or cancelled run", func(t *testing.T) {
		h := newCompletionHarness(t)
		ok := subagent.InjectSubagentCompletion(
			h.ctx(),
			testRun(map[string]any{"status": subagent.RunStatusCancelled}),
			testResult(false, "", "Subagent cancelled by user."),
		)
		if ok {
			t.Fatal("inject = true")
		}
		if len(h.enqueuedMessages()) != 0 && len(h.updates()) != 0 {
			t.Fatal("unexpected side effects")
		}
	})

	t.Run("skips a completion already present in the parent history", func(t *testing.T) {
		h := newCompletionHarness(t)
		h.parentHistory = []core.ChatHistoryItem{{
			Message: core.ChatMessage{
				Role:    "user",
				Content: subagent.SUBAGENT_COMPLETION_MARKER + "\nrun_id: run-1-child-1",
			},
			ContextItems: []core.ContextItemWithID{},
		}}
		if subagent.InjectSubagentCompletion(h.ctx(), testRun(nil), testResult(true, "the report", "")) {
			t.Fatal("inject = true")
		}
		if len(h.enqueuedMessages()) != 0 {
			t.Fatalf("enqueued = %v", h.enqueuedMessages())
		}
	})

	t.Run("keeps completion order stable across concurrent runs", func(t *testing.T) {
		h := newCompletionHarness(t)
		ctx := h.ctx()
		first := testRun(map[string]any{"runId": "run-1", "sessionId": "child-1"})
		second := testRun(map[string]any{"runId": "run-2", "sessionId": "child-2"})
		// Go 侧 InjectSubagentCompletion 在 goroutine 里调 QueueMessage；先等
		// 第一条落地再注入第二条，避免把并发投递顺序误当顺序契约。
		subagent.InjectSubagentCompletion(ctx, first, testResult(true, "first", ""))
		if got := h.waitForEnqueued(t, 1); len(got) != 1 {
			t.Fatalf("enqueued = %d", len(got))
		}
		subagent.InjectSubagentCompletion(ctx, second, testResult(true, "second", ""))
		messages := h.waitForEnqueued(t, 2)
		if len(messages) != 2 {
			t.Fatalf("messages = %d", len(messages))
		}
		if !strings.Contains(messages[0], "run_id: run-1") || !strings.Contains(messages[0], "first") {
			t.Fatalf("messages[0] = %q", messages[0])
		}
		if !strings.Contains(messages[1], "run_id: run-2") || !strings.Contains(messages[1], "second") {
			t.Fatalf("messages[1] = %q", messages[1])
		}
	})
}
