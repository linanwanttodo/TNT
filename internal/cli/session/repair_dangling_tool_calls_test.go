// repairDanglingToolCalls 与恢复路径的 parity 测试：悬空调用必须被占位结果补齐，
// 并按 provider 实际看到的投影校验 tool_calls 与 tool 消息成对。
// 来源：extensions/cli/src/session/repairDanglingToolCalls.test.ts
package session

import (
	"testing"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

func repairUserItem(text string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: text}, ContextItems: []core.ContextItemWithID{}}
}

func repairToolCall(id, name, args string) core.ToolCall {
	return core.ToolCall{ID: id, Type: "function", Function: core.ToolCallFunction{Name: name, Arguments: args}}
}

func repairAssistantWithCalls(text string, calls []core.ToolCall, states []core.ToolCallState) core.ChatHistoryItem {
	deltas := make([]core.ToolCallDelta, 0, len(calls))
	for _, tc := range calls {
		fn := tc.Function
		deltas = append(deltas, core.ToolCallDelta{ID: tc.ID, Type: tc.Type, Function: &fn})
	}
	item := core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "assistant", Content: text, ToolCalls: deltas},
		ContextItems: []core.ContextItemWithID{},
	}
	if states != nil {
		item.ToolCallStates = states
	}
	return item
}

// requestMessages 是 processStreamingResponse 发给 provider 的投影。
func requestMessages(t *testing.T, history []core.ChatHistoryItem) []coreutil.ChatCompletionMessageParam {
	t.Helper()
	messages, err := coreutil.ConvertFromUnifiedHistoryWithSystemMessage(history, "system prompt")
	if err != nil {
		t.Fatalf("ConvertFromUnifiedHistoryWithSystemMessage: %v", err)
	}
	return messages
}

type trafficCall struct {
	id    string
	index int
}

type trafficResult struct {
	id      string
	index   int
	content string
}

// collectToolTraffic 把每个 tool_call 与应答它的 tool 结果配对。
func collectToolTraffic(messages []coreutil.ChatCompletionMessageParam) ([]trafficCall, []trafficResult) {
	calls := []trafficCall{}
	results := []trafficResult{}
	for index, message := range messages {
		for _, call := range message.ToolCalls {
			calls = append(calls, trafficCall{id: call.ID, index: index})
		}
		if message.Role == "tool" {
			content, _ := message.Content.(string)
			results = append(results, trafficResult{id: message.ToolCallID, index: index, content: content})
		}
	}
	return calls, results
}

func danglingOnly(calls []trafficCall, results []trafficResult) []string {
	out := []string{}
	for _, call := range calls {
		answered := false
		for _, result := range results {
			if result.id == call.id && result.index > call.index {
				answered = true
				break
			}
		}
		if !answered {
			out = append(out, call.id)
		}
	}
	return out
}

func TestRepairDanglingToolCalls(t *testing.T) {
	t.Run("answers a call without a result so tool_calls and tool messages pair up", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			repairUserItem("run the checks"),
			repairAssistantWithCalls("running", []core.ToolCall{repairToolCall("call_1", "Bash", `{"command":"npm test"`)}, nil),
		}
		repaired := coresession.RepairDanglingToolCalls(history)
		calls, results := collectToolTraffic(requestMessages(t, repaired))

		if len(calls) != 1 || calls[0].id != "call_1" {
			t.Fatalf("calls = %+v", calls)
		}
		if len(results) != 1 || results[0].id != "call_1" {
			t.Fatalf("results = %+v", results)
		}
		if got := danglingOnly(calls, results); len(got) != 0 {
			t.Fatalf("dangling = %v", got)
		}
		if results[0].content != coresession.InterruptedToolResultContent {
			t.Fatalf("result content = %q", results[0].content)
		}
		assistant := repaired[1].Message
		if len(assistant.ToolCalls) != 1 || assistant.ToolCalls[0].Function == nil || assistant.ToolCalls[0].Function.Name != "Bash" || assistant.ToolCalls[0].Function.Arguments != `{"command":"npm test"` {
			t.Fatalf("assistant toolCalls = %+v", assistant.ToolCalls)
		}
		if len(repaired[1].ToolCallStates) != 1 || repaired[1].ToolCallStates[0].Status != "errored" {
			t.Fatalf("toolCallStates = %+v", repaired[1].ToolCallStates)
		}
	})

	t.Run("leaves an already paired assistant item untouched", func(t *testing.T) {
		call := repairToolCall("call_2", "Read", `{"filepath":"src/a.ts"}`)
		paired := repairAssistantWithCalls("done", []core.ToolCall{call}, []core.ToolCallState{{
			ToolCallID: "call_2",
			ToolCall:   call,
			Status:     "done",
			ParsedArgs: map[string]any{"filepath": "src/a.ts"},
			Output: []core.ContextItem{{
				Content:     "file body",
				Name:        "Tool Result: Read",
				Description: "Tool execution result",
			}},
		}})
		history := []core.ChatHistoryItem{repairUserItem("read it"), paired}

		repaired := coresession.RepairDanglingToolCalls(history)
		if &repaired[1] != &history[1] {
			t.Fatal("already paired item was copied")
		}
		calls, results := collectToolTraffic(requestMessages(t, repaired))
		if got := danglingOnly(calls, results); len(got) != 0 {
			t.Fatalf("dangling = %v", got)
		}
		if len(results) != 1 || results[0].content != "file body" {
			t.Fatalf("results = %+v", results)
		}
	})

	t.Run("repairs a state that exists but never received its output", func(t *testing.T) {
		call := repairToolCall("call_3", "Bash", `{"command":"rm -rf dist"}`)
		crashed := repairAssistantWithCalls("cleaning", []core.ToolCall{call}, []core.ToolCallState{{
			ToolCallID: "call_3",
			ToolCall:   call,
			Status:     "calling",
			ParsedArgs: map[string]any{"command": "rm -rf dist"},
		}})
		history := []core.ChatHistoryItem{repairUserItem("clean"), crashed}

		repaired := coresession.RepairDanglingToolCalls(history)
		state := repaired[1].ToolCallStates[0]
		if state.Status != "errored" {
			t.Fatalf("status = %q", state.Status)
		}
		if len(state.Output) == 0 || state.Output[0].Content != coresession.InterruptedToolResultContent {
			t.Fatalf("output = %+v", state.Output)
		}
		original := crashed.ToolCallStates[0].ToolCall
		if state.ToolCall != original {
			t.Fatalf("toolCall = %+v, want %+v", state.ToolCall, original)
		}
		calls, results := collectToolTraffic(requestMessages(t, repaired))
		if got := danglingOnly(calls, results); len(got) != 0 {
			t.Fatalf("dangling = %v", got)
		}
	})

	t.Run("returns the same array when nothing dangles", func(t *testing.T) {
		history := []core.ChatHistoryItem{repairUserItem("hello"), repairAssistantWithCalls("hi", []core.ToolCall{}, nil)}
		if &coresession.RepairDanglingToolCalls(history)[0] != &history[0] {
			t.Fatal("history was rewritten")
		}
	})

	t.Run("is idempotent", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			repairUserItem("run"),
			repairAssistantWithCalls("running", []core.ToolCall{repairToolCall("call_4", "Bash", `{"command":"ls"`)}, nil),
		}
		once := coresession.RepairDanglingToolCalls(history)
		twice := coresession.RepairDanglingToolCalls(once)
		if len(twice) != len(once) || twice[1].ToolCallStates[0].Status != once[1].ToolCallStates[0].Status {
			t.Fatalf("twice = %+v", twice)
		}
		if &twice[1] != &once[1] {
			t.Fatal("second repair copied an already repaired item")
		}
	})
}

func TestResumeRepairsATranscriptKilledMidToolCall(t *testing.T) {
	restore := func() {
		coresession.SessionStoreSingleton.ReleaseAll()
		coresession.SessionStoreSingleton.ClearAll()
		coresession.GetSessionManager().Clear()
	}
	t.Cleanup(restore)

	persist := func(t *testing.T, sessionID string, history []core.ChatHistoryItem) {
		t.Helper()
		created := coresession.CreateSession(history, sessionID, coresession.CreateSessionOptions{})
		if err := coresession.HistoryAdapterInstance.Save(created); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("sends no unanswered tool_calls in the first resumed request", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		sessionID := uuid.NewString()
		persist(t, sessionID, []core.ChatHistoryItem{
			repairUserItem("clean the build"),
			repairAssistantWithCalls("cleaning", []core.ToolCall{repairToolCall("call_kill", "Bash", `{"command":"rm -rf dist"}`)}, nil),
		})

		raw, err := coresession.HistoryAdapterInstance.Load(sessionID)
		if err != nil {
			t.Fatal(err)
		}
		rawCalls, rawResults := collectToolTraffic(requestMessages(t, raw.History))
		if got := danglingOnly(rawCalls, rawResults); len(got) != 1 || got[0] != "call_kill" {
			t.Fatalf("raw dangling = %v", got)
		}

		resumed := coresession.ResumeSession(sessionID)
		if resumed == nil {
			t.Fatal("ResumeSession = nil")
		}
		calls, results := collectToolTraffic(requestMessages(t, resumed.History))
		if len(calls) != 1 || calls[0].id != "call_kill" {
			t.Fatalf("calls = %+v", calls)
		}
		if got := danglingOnly(calls, results); len(got) != 0 {
			t.Fatalf("dangling = %v", got)
		}
		if len(results) != 1 || results[0].content != coresession.InterruptedToolResultContent {
			t.Fatalf("results = %+v", results)
		}
		if resumed.History[0].Message.Role != raw.History[0].Message.Role || resumed.History[0].Message.Content != raw.History[0].Message.Content {
			t.Fatalf("first message changed: %+v", resumed.History[0].Message)
		}
		callState := resumed.History[1].ToolCallStates[0]
		if callState.ToolCall.Function.Arguments != `{"command":"rm -rf dist"}` || callState.Status != "errored" {
			t.Fatalf("callState = %+v", callState)
		}
	})

	t.Run("upgrades a killed call whose state survived without an output", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		sessionID := uuid.NewString()
		call := repairToolCall("call_stuck", "Bash", `{"command":"rm -rf dist"}`)
		persist(t, sessionID, []core.ChatHistoryItem{
			repairUserItem("clean the build"),
			repairAssistantWithCalls("cleaning", []core.ToolCall{call}, []core.ToolCallState{{
				ToolCallID: "call_stuck",
				ToolCall:   call,
				Status:     "calling",
				ParsedArgs: map[string]any{"command": "rm -rf dist"},
			}}),
		})

		resumed := coresession.ResumeSession(sessionID)
		if resumed == nil {
			t.Fatal("ResumeSession = nil")
		}
		callState := resumed.History[1].ToolCallStates[0]
		if callState.Status != "errored" {
			t.Fatalf("status = %q", callState.Status)
		}
		if len(callState.Output) == 0 || callState.Output[0].Content != coresession.InterruptedToolResultContent {
			t.Fatalf("output = %+v", callState.Output)
		}
		calls, results := collectToolTraffic(requestMessages(t, resumed.History))
		if got := danglingOnly(calls, results); len(got) != 0 {
			t.Fatalf("dangling = %v", got)
		}
		if len(results) != 1 || results[0].content != coresession.InterruptedToolResultContent {
			t.Fatalf("results = %+v", results)
		}
	})

	t.Run("does not disturb a session whose transcript is already paired", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		sessionID := uuid.NewString()
		call := repairToolCall("call_ok", "Read", `{"filepath":"src/a.ts"}`)
		session := []core.ChatHistoryItem{
			repairUserItem("read it"),
			repairAssistantWithCalls("done", []core.ToolCall{call}, []core.ToolCallState{{
				ToolCallID: "call_ok",
				ToolCall:   call,
				Status:     "done",
				ParsedArgs: map[string]any{"filepath": "src/a.ts"},
				Output: []core.ContextItem{{
					Content:     "file body",
					Name:        "Tool Result: Read",
					Description: "Tool execution result",
				}},
			}}),
		}
		persist(t, sessionID, session)

		resumed := coresession.ResumeSession(sessionID)
		if resumed == nil {
			t.Fatal("ResumeSession = nil")
		}
		if len(resumed.History[1].ToolCallStates) == 0 || len(resumed.History[1].ToolCallStates[0].Output) == 0 || resumed.History[1].ToolCallStates[0].Output[0].Content != "file body" {
			t.Fatalf("output = %+v", resumed.History[1].ToolCallStates)
		}
		calls, results := collectToolTraffic(requestMessages(t, resumed.History))
		if got := danglingOnly(calls, results); len(got) != 0 {
			t.Fatalf("dangling = %v", got)
		}
	})
}
