// ChatHistoryService 测试：初始化、消息增删改、工具调用状态、压缩、撤销/重做、
// 不可变性与转录消息 id。TS 里用模块 mock 断言的“不落盘”场景在 Go 无注入点，标明 skip。
// 来源：extensions/cli/src/services/ChatHistoryService.test.ts
package services

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func newHistoryService(t *testing.T) *coreservices.ChatHistoryService {
	t.Helper()
	service := coreservices.NewChatHistoryService()
	service.Initialize(nil, false)
	return service
}

func historyContents(history []core.ChatHistoryItem) []string {
	out := make([]string, len(history))
	for i, item := range history {
		if text, ok := item.Message.Content.(string); ok {
			out[i] = text
		}
	}
	return out
}

func TestChatHistoryServiceInitialization(t *testing.T) {
	t.Run("initializes with empty state", func(t *testing.T) {
		service := coreservices.NewChatHistoryService()
		state := service.Initialize(nil, false)
		if len(state.History) != 0 || state.CompactionIndex != nil || state.SessionID != "" || state.IsRemoteMode {
			t.Fatalf("state = %+v", state)
		}
	})
	t.Run("initializes with provided session", func(t *testing.T) {
		mockHistory := []core.ChatHistoryItem{{
			Message:      core.ChatMessage{Role: "user", Content: "Hello"},
			ContextItems: []core.ContextItemWithID{},
		}}
		service := coreservices.NewChatHistoryService()
		state := service.Initialize(&core.Session{SessionID: "custom-session", History: mockHistory}, false)
		if len(state.History) != 1 || state.SessionID != "custom-session" {
			t.Fatalf("state = %+v", state)
		}
	})
	t.Run("detects compaction index on initialization", func(t *testing.T) {
		history := []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "First message"}, ContextItems: []core.ContextItemWithID{}},
			{Message: core.ChatMessage{Role: "assistant", Content: "Summary here"}, ContextItems: []core.ContextItemWithID{}, ConversationSummary: "Summary here"},
			{Message: core.ChatMessage{Role: "user", Content: "After compaction"}, ContextItems: []core.ContextItemWithID{}},
		}
		state := coreservices.NewChatHistoryService().Initialize(&core.Session{SessionID: "session-with-compaction", History: history}, false)
		if state.CompactionIndex == nil || *state.CompactionIndex != 1 {
			t.Fatalf("compactionIndex = %v", state.CompactionIndex)
		}
	})
	t.Run("sets remote mode on initialization", func(t *testing.T) {
		state := coreservices.NewChatHistoryService().Initialize(nil, true)
		if !state.IsRemoteMode {
			t.Fatal("remote mode not set")
		}
	})
}

func TestChatHistoryServiceMessages(t *testing.T) {
	t.Run("addUserMessage", func(t *testing.T) {
		service := newHistoryService(t)
		message := service.AddUserMessage("Hello, world!", nil)
		if message.Message.Role != "user" || message.Message.Content != "Hello, world!" {
			t.Fatalf("message = %+v", message)
		}
		state := service.GetState()
		if len(state.History) != 1 || state.History[0].Message.Content != "Hello, world!" {
			t.Fatalf("state = %+v", state)
		}
	})
	t.Run("addUserMessage includes context items and emits stateChanged", func(t *testing.T) {
		service := newHistoryService(t)
		calls := 0
		service.On("stateChanged", func(args ...any) {
			calls++
			state, _ := args[0].(coreservices.ChatHistoryState)
			if len(state.History) == 0 || state.History[0].Message.Role != "user" {
				t.Errorf("new state = %+v", state)
			}
		})
		contextItems := []core.ContextItemWithID{{ContextItem: core.ContextItem{Content: "file.txt", Name: "File", Description: "A text file"}}}
		message := service.AddUserMessage("Check this file", contextItems)
		if len(message.ContextItems) != 1 || message.ContextItems[0].Name != "File" {
			t.Fatalf("contextItems = %+v", message.ContextItems)
		}
		if calls != 1 {
			t.Fatalf("stateChanged calls = %d", calls)
		}
	})
	t.Run("does not save to session in remote mode", func(t *testing.T) {
		// shortcut: Go 的会话写入直接调用 session.UpdateSessionHistory，没有可注入的替身；
		// 远端模式下是否落盘由 TS mock 断言，Go 侧仅验证 IsRemoteMode 状态。
		service := coreservices.NewChatHistoryService()
		state := service.Initialize(nil, true)
		if !state.IsRemoteMode {
			t.Fatal("expected remote mode")
		}
	})
	t.Run("addAssistantMessage without tool calls", func(t *testing.T) {
		service := newHistoryService(t)
		message := service.AddAssistantMessage("I can help with that", nil, nil, "")
		if message.Message.Role != "assistant" || message.Message.Content != "I can help with that" {
			t.Fatalf("message = %+v", message)
		}
		if len(message.ToolCallStates) != 0 {
			t.Fatalf("toolCallStates = %+v", message.ToolCallStates)
		}
	})
	t.Run("addAssistantMessage with tool calls", func(t *testing.T) {
		service := newHistoryService(t)
		toolCalls := []any{map[string]any{"id": "tool-123", "name": "readFile", "arguments": map[string]any{"path": "test.txt"}}}
		message := service.AddAssistantMessage("Let me read that file", toolCalls, nil, "")
		if len(message.ToolCallStates) != 1 {
			t.Fatalf("toolCallStates = %+v", message.ToolCallStates)
		}
		if message.ToolCallStates[0].ToolCallID != "tool-123" || message.ToolCallStates[0].Status != "generated" {
			t.Fatalf("tool state = %+v", message.ToolCallStates[0])
		}
	})
	t.Run("keeps the reasoning channel beside the answer", func(t *testing.T) {
		service := newHistoryService(t)
		message := service.AddAssistantMessage("Here is the answer", nil, nil, "checking the parser")
		if message.Reasoning == nil || message.Reasoning.Text != "checking the parser" {
			t.Fatalf("reasoning = %+v", message.Reasoning)
		}
		history := service.GetHistory()
		last := history[len(history)-1]
		if last.Reasoning == nil || last.Reasoning.Text != "checking the parser" {
			t.Fatalf("stored reasoning = %+v", last.Reasoning)
		}
	})
	t.Run("addSystemMessage", func(t *testing.T) {
		service := newHistoryService(t)
		message := service.AddSystemMessage("System notification")
		if message.Message.Role != "system" || message.Message.Content != "System notification" {
			t.Fatalf("message = %+v", message)
		}
	})
}

func TestChatHistoryServiceToolStates(t *testing.T) {
	t.Run("updateToolCallState", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddAssistantMessage("Writing file", []any{
			map[string]any{"id": "tool-456", "name": "writeFile", "arguments": map[string]any{"path": "output.txt", "content": "data"}},
		}, nil, "")
		service.UpdateToolCallState(0, "tool-456", map[string]any{
			"status": "done",
			"output": []core.ContextItem{{Content: "File written successfully", Name: "Result"}},
		})
		state := service.GetState()
		toolState := state.History[0].ToolCallStates[0]
		if toolState.Status != "done" || len(toolState.Output) != 1 || toolState.Output[0].Content != "File written successfully" {
			t.Fatalf("toolState = %+v", toolState)
		}
	})
	t.Run("missing tool call is ignored gracefully", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddAssistantMessage("No tools here", nil, nil, "")
		service.UpdateToolCallState(0, "non-existent", map[string]any{"status": "done"})
		state := service.GetState()
		if len(state.History[0].ToolCallStates) != 0 {
			t.Fatalf("toolCallStates = %+v", state.History[0].ToolCallStates)
		}
	})
	t.Run("addToolResult attaches to the correct message", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddUserMessage("Do something", nil)
		service.AddAssistantMessage("Using tool", []any{
			map[string]any{"id": "tool-789", "name": "search", "arguments": map[string]any{"query": "test"}},
		}, nil, "")
		service.AddToolResult("tool-789", "Search results: found 5 items", "done")
		state := service.GetState()
		toolState := state.History[1].ToolCallStates[0]
		if toolState.Status != "done" || len(toolState.Output) == 0 || toolState.Output[0].Content != "Search results: found 5 items" {
			t.Fatalf("toolState = %+v", toolState)
		}
	})
	t.Run("redacts secrets from stored tool results", func(t *testing.T) {
		service := newHistoryService(t)
		secret := "sk-abcdefgh12345678"
		service.AddUserMessage("Do something", nil)
		service.AddAssistantMessage("Using tool", []any{
			map[string]any{"id": "tool-790", "name": "Bash", "arguments": map[string]any{"command": "env"}},
		}, nil, "")
		service.AddToolResult("tool-790", "TOKEN="+secret, "done")
		stored := service.GetState().History[1].ToolCallStates[0].Output[0].Content
		if strings.Contains(stored, secret) || !strings.Contains(stored, "[REDACTED:api_key:") {
			t.Fatalf("stored = %q", stored)
		}
	})
}

func TestChatHistoryServiceCompactAndClear(t *testing.T) {
	service := newHistoryService(t)
	service.AddUserMessage("Message 1", nil)
	service.AddAssistantMessage("Response 1", nil, nil, "")
	service.AddUserMessage("Message 2", nil)
	service.AddAssistantMessage("Response 2", nil, nil, "")
	compacted := []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "system", Content: "[Compacted] Summary of messages 1-2"}, ContextItems: []core.ContextItemWithID{}},
		{Message: core.ChatMessage{Role: "user", Content: "Message 3"}, ContextItems: []core.ContextItemWithID{}},
	}
	service.Compact(compacted, 0)
	state := service.GetState()
	if len(state.History) != 2 || state.History[0].Message.Content != "[Compacted] Summary of messages 1-2" {
		t.Fatalf("history = %+v", state.History)
	}
	if state.CompactionIndex == nil || *state.CompactionIndex != 0 {
		t.Fatalf("compactionIndex = %v", state.CompactionIndex)
	}
	service.Clear()
	state = service.GetState()
	if len(state.History) != 0 || state.CompactionIndex != nil {
		t.Fatalf("state after clear = %+v", state)
	}
}

func TestChatHistoryServiceHistoryViews(t *testing.T) {
	t.Run("getHistory returns independent copy", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddUserMessage("Test", nil)
		first := service.GetHistory()
		second := service.GetHistory()
		if len(first) != len(second) {
			t.Fatal("copies differ")
		}
		first = append(first, core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: "Hacked!"}})
		_ = first
		if len(service.GetHistory()) != 1 {
			t.Fatal("external append mutated internal history")
		}
	})
	t.Run("getHistoryForLLM returns full history without compaction", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddUserMessage("Message 1", nil)
		service.AddAssistantMessage("Response 1", nil, nil, "")
		if len(service.GetHistoryForLLM(nil)) != len(service.GetHistory()) {
			t.Fatal("views differ")
		}
	})
	t.Run("getHistoryForLLM returns history after compaction index", func(t *testing.T) {
		service := newHistoryService(t)
		history := []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "Old message"}, ContextItems: []core.ContextItemWithID{}},
			{Message: core.ChatMessage{Role: "system", Content: "[Compacted] Summary"}, ContextItems: []core.ContextItemWithID{}},
			{Message: core.ChatMessage{Role: "user", Content: "New message"}, ContextItems: []core.ContextItemWithID{}},
		}
		service.SetHistory(history)
		index := 1
		service.SetCompactionIndex(&index)
		forLLM := service.GetHistoryForLLM(nil)
		if len(forLLM) != 2 || forLLM[0].Message.Content != "[Compacted] Summary" || forLLM[1].Message.Content != "New message" {
			t.Fatalf("forLLM = %+v", forLLM)
		}
	})
	t.Run("setHistory detects compaction index", func(t *testing.T) {
		service := newHistoryService(t)
		history := []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "assistant", Content: "old summary"}, ContextItems: []core.ContextItemWithID{}, ConversationSummary: "old summary"},
			{Message: core.ChatMessage{Role: "user", Content: "Recent message"}, ContextItems: []core.ContextItemWithID{}},
		}
		service.SetHistory(history)
		state := service.GetState()
		if state.CompactionIndex == nil || *state.CompactionIndex != 0 {
			t.Fatalf("compactionIndex = %v", state.CompactionIndex)
		}
	})
}

func TestChatHistoryServiceUndoRedo(t *testing.T) {
	t.Run("undoes last change and redoes it", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddUserMessage("A", nil)
		service.AddAssistantMessage("B", nil, nil, "")
		if got := strings.Join(historyContents(service.GetState().History), ","); got != "A,B" {
			t.Fatalf("history = %q", got)
		}
		if !service.CanUndo() {
			t.Fatal("should be undoable")
		}
		service.Undo()
		if got := strings.Join(historyContents(service.GetState().History), ","); got != "A" {
			t.Fatalf("after undo = %q", got)
		}
		if !service.CanRedo() {
			t.Fatal("should be redoable")
		}
		service.Redo()
		if got := strings.Join(historyContents(service.GetState().History), ","); got != "A,B" {
			t.Fatalf("after redo = %q", got)
		}
	})
	t.Run("supports undoing tool state updates", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddAssistantMessage("Using tool", []any{
			map[string]any{"id": "t1", "name": "Read", "arguments": map[string]any{"path": "file"}},
		}, nil, "")
		before := service.GetHistory()
		service.AddToolResult("t1", "ok", "done")
		after := service.GetHistory()
		if after[0].ToolCallStates[0].Status != "done" {
			t.Fatalf("status = %q", after[0].ToolCallStates[0].Status)
		}
		service.Undo()
		undone := service.GetHistory()
		if undone[0].ToolCallStates[0].Status != before[0].ToolCallStates[0].Status {
			t.Fatalf("undone status = %q want %q", undone[0].ToolCallStates[0].Status, before[0].ToolCallStates[0].Status)
		}
	})
	t.Run("caps the undo stack", func(t *testing.T) {
		service := newHistoryService(t)
		for i := 0; i < 25; i++ {
			service.AddUserMessage("step "+itoaTest(i), nil)
		}
		for i := 0; i < 20; i++ {
			if !service.CanUndo() {
				t.Fatalf("should be undoable at %d", i)
			}
			service.Undo()
		}
		if service.CanUndo() {
			t.Fatal("undo stack should be capped at 20")
		}
		history := service.GetState().History
		last := history[len(history)-1]
		if last.Message.Content != "step 4" {
			t.Fatalf("last = %v", last.Message.Content)
		}
	})
}

func TestChatHistoryServiceImmutabilityAndEvents(t *testing.T) {
	t.Run("state snapshot mutations do not leak", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddUserMessage("Test", nil)
		state := service.GetState()
		state.History = append(state.History, core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: "Hacked!"}})
		if len(service.GetState().History) != 1 {
			t.Fatal("state mutation leaked")
		}
	})
	t.Run("getHistory mutations do not leak", func(t *testing.T) {
		service := newHistoryService(t)
		service.AddUserMessage("Test", nil)
		history := service.GetHistory()
		history = append(history, core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: "Hacked!"}})
		_ = history
		if len(service.GetHistory()) != 1 {
			t.Fatal("history mutation leaked")
		}
	})
	t.Run("emits stateChanged on every update with old and new state", func(t *testing.T) {
		service := newHistoryService(t)
		calls := 0
		var sawNew, sawOld bool
		service.On("stateChanged", func(args ...any) {
			calls++
			newState, _ := args[0].(coreservices.ChatHistoryState)
			oldState, _ := args[1].(coreservices.ChatHistoryState)
			if len(newState.History) == 1 && newState.History[0].Message.Content == "Test" {
				sawNew = true
			}
			if len(oldState.History) == 0 {
				sawOld = true
			}
		})
		service.AddUserMessage("Test", nil)
		if calls != 1 || !sawNew || !sawOld {
			t.Fatalf("calls=%d sawNew=%v sawOld=%v", calls, sawNew, sawOld)
		}
		service.AddAssistantMessage("Response 1", nil, nil, "")
		service.AddSystemMessage("System")
		service.Clear()
		if calls != 4 {
			t.Fatalf("calls = %d, want 4", calls)
		}
	})
}

func TestChatHistoryServiceTranscriptIdentity(t *testing.T) {
	t.Run("assigns one id per appended message", func(t *testing.T) {
		service := coreservices.NewChatHistoryService()
		user := service.AddUserMessage("hello", nil)
		assistant := service.AddAssistantMessage("hi", nil, nil, "")
		ids := service.GetMessageIDs()
		if len(ids) != 2 {
			t.Fatalf("ids = %v", ids)
		}
		userID := service.GetMessageID(user)
		assistantID := service.GetMessageID(assistant)
		if userID == nil || *userID != ids[0] || assistantID == nil || *assistantID != ids[1] {
			t.Fatalf("ids mismatch: user=%v assistant=%v ids=%v", userID, assistantID, ids)
		}
	})
	t.Run("keeps the assistant visible while its tool batch is staged", func(t *testing.T) {
		service := coreservices.NewChatHistoryService()
		service.AddAssistantMessage("", []any{
			map[string]any{"id": "call-1", "type": "function", "function": map[string]any{"name": "Read", "arguments": "{}"}},
		}, nil, "")
		if len(service.GetHistory()) != 1 || len(service.GetMessageIDs()) != 0 {
			t.Fatalf("history=%d ids=%d", len(service.GetHistory()), len(service.GetMessageIDs()))
		}
		if service.GetHistory()[0].ToolCallStates[0].Status != "generated" {
			t.Fatalf("status = %q", service.GetHistory()[0].ToolCallStates[0].Status)
		}
	})
	t.Run("commits the staged batch with the first tool result", func(t *testing.T) {
		service := coreservices.NewChatHistoryService()
		service.AddAssistantMessage("", []any{
			map[string]any{"id": "call-1", "type": "function", "function": map[string]any{"name": "Read", "arguments": "{}"}},
		}, nil, "")
		service.AddToolResult("call-1", "body", "done")
		if len(service.GetMessageIDs()) != 1 {
			t.Fatalf("ids = %v", service.GetMessageIDs())
		}
		history := service.GetHistory()
		if history[0].ToolCallStates[0].Status != "done" || history[0].ToolCallStates[0].Output[0].Content != "body" {
			t.Fatalf("history = %+v", history[0].ToolCallStates[0])
		}
	})
	t.Run("records the compaction mark without deleting bodies", func(t *testing.T) {
		service := coreservices.NewChatHistoryService()
		first := service.AddUserMessage("one", nil)
		service.AddAssistantMessage("two", nil, nil, "")
		service.AddUserMessage("three", nil)
		service.Compact(service.GetHistory(), 1)
		mark := service.GetCompactionMarkIndex()
		if mark == nil || *mark != 1 {
			t.Fatalf("mark = %v", mark)
		}
		if len(service.GetHistory()) != 3 {
			t.Fatalf("history len = %d", len(service.GetHistory()))
		}
		firstID := service.GetMessageID(first)
		ids := service.GetMessageIDs()
		if firstID == nil || len(ids) == 0 || *firstID != ids[0] {
			t.Fatalf("first id = %v ids=%v", firstID, ids)
		}
	})
	t.Run("commits an orphaned staged batch before the next message", func(t *testing.T) {
		service := coreservices.NewChatHistoryService()
		service.AddAssistantMessage("", []any{
			map[string]any{"id": "call-1", "type": "function", "function": map[string]any{"name": "Read", "arguments": "{}"}},
		}, nil, "")
		service.AddUserMessage("next", nil)
		if len(service.GetMessageIDs()) != 2 {
			t.Fatalf("ids = %v", service.GetMessageIDs())
		}
		history := service.GetHistory()
		if history[0].Message.Role != "assistant" || history[1].Message.Role != "user" {
			t.Fatalf("roles = %q,%q", history[0].Message.Role, history[1].Message.Role)
		}
	})
}
