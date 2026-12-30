// Todo 工具：增删改状态载荷、错误输入、历史重放（含压缩携带与宿主注入历史）。
// 来源：extensions/cli/src/tools/todo.test.ts
package tools_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func todoAssistantItem(results ...tools.TodoDetails) core.ChatHistoryItem {
	states := make([]core.ToolCallState, 0, len(results))
	for i, result := range results {
		payload, _ := json.Marshal(result)
		content := "tnt-todo:" + string(payload)
		states = append(states, core.ToolCallState{
			ToolCallID: "call-" + itoa(i),
			ToolCall: core.ToolCall{
				ID:   "call-" + itoa(i),
				Type: "function",
				Function: core.ToolCallFunction{
					Name:      "Todo",
					Arguments: "{}",
				},
			},
			Status:     "done",
			ParsedArgs: map[string]any{},
			Output:     []core.ContextItem{{Content: content, Name: "Tool Result", Description: "Tool execution result"}},
		})
	}
	return core.ChatHistoryItem{
		Message:        core.ChatMessage{Role: "assistant", Content: ""},
		ToolCallStates: states,
	}
}

func runTodo(t *testing.T, args map[string]any) string {
	t.Helper()
	result, err := tools.TodoTool.Run(args, nil)
	if err != nil {
		t.Fatal(err)
	}
	return tools.ToolResultContent(result)
}

func TestTodoTool(t *testing.T) {
	previousProvider := tools.TodoHistoryProvider
	defer func() { tools.TodoHistoryProvider = previousProvider }()
	tools.TodoHistoryProvider = func() []core.ChatHistoryItem { return nil }

	t.Run("adds todos and assigns increasing ids", func(t *testing.T) {
		first := runTodo(t, map[string]any{"action": "add", "text": "write tests"})
		if !strings.Contains(first, "Added todo #1: write tests") {
			t.Fatalf("unexpected: %s", first)
		}
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem {
			return []core.ChatHistoryItem{assistantItemWithTodoContent(t, first)}
		}
		second := runTodo(t, map[string]any{"action": "add", "text": "ship it"})
		if !strings.Contains(second, "Added todo #2: ship it") {
			t.Fatalf("unexpected: %s", second)
		}
	})

	t.Run("toggles a todo and reports the new state", func(t *testing.T) {
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem { return nil }
		added := runTodo(t, map[string]any{"action": "add", "text": "write tests"})
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem {
			return []core.ChatHistoryItem{assistantItemWithTodoContent(t, added)}
		}
		toggled := runTodo(t, map[string]any{"action": "toggle", "id": float64(1)})
		if !strings.Contains(toggled, "Todo #1 completed") {
			t.Fatalf("unexpected: %s", toggled)
		}
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem {
			return []core.ChatHistoryItem{assistantItemWithTodoContent(t, toggled)}
		}
		toggledBack := runTodo(t, map[string]any{"action": "toggle", "id": float64(1)})
		if !strings.Contains(toggledBack, "Todo #1 uncompleted") {
			t.Fatalf("unexpected: %s", toggledBack)
		}
	})

	t.Run("clears every todo", func(t *testing.T) {
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem { return nil }
		added := runTodo(t, map[string]any{"action": "add", "text": "write tests"})
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem {
			return []core.ChatHistoryItem{assistantItemWithTodoContent(t, added)}
		}
		cleared := runTodo(t, map[string]any{"action": "clear"})
		if !strings.Contains(cleared, "Cleared 1 todos") {
			t.Fatalf("unexpected: %s", cleared)
		}
		todos, _ := tools.ReadTodoState([]core.ChatHistoryItem{assistantItemWithTodoContent(t, cleared)})
		if len(todos) != 0 {
			t.Fatalf("todos = %v, want empty", todos)
		}
	})

	t.Run("reports errors for invalid input", func(t *testing.T) {
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem { return nil }
		if got := runTodo(t, map[string]any{"action": "add"}); !strings.Contains(got, "text required for add") {
			t.Fatalf("unexpected: %s", got)
		}
		if got := runTodo(t, map[string]any{"action": "toggle"}); !strings.Contains(got, "id required for toggle") {
			t.Fatalf("unexpected: %s", got)
		}
		added := runTodo(t, map[string]any{"action": "add", "text": "write tests"})
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem {
			return []core.ChatHistoryItem{assistantItemWithTodoContent(t, added)}
		}
		if got := runTodo(t, map[string]any{"action": "toggle", "id": float64(99)}); !strings.Contains(got, "Todo #99 not found") {
			t.Fatalf("unexpected: %s", got)
		}
	})
}

func assistantItemWithTodoContent(t *testing.T, content string) core.ChatHistoryItem {
	t.Helper()
	return core.ChatHistoryItem{
		Message: core.ChatMessage{Role: "assistant", Content: ""},
		ToolCallStates: []core.ToolCallState{{
			ToolCallID: "call-0",
			ToolCall: core.ToolCall{
				ID:       "call-0",
				Type:     "function",
				Function: core.ToolCallFunction{Name: "Todo", Arguments: "{}"},
			},
			Status: "done",
			Output: []core.ContextItem{{Content: content, Name: "Tool Result", Description: "Tool execution result"}},
		}},
	}
}

func TestTodoStateReplay(t *testing.T) {
	t.Run("keeps only the latest payload when history has several todo calls", func(t *testing.T) {
		first := `{"action":"add","todos":[{"id":1,"text":"first","done":false}],"nextId":2}`
		second := `{"action":"add","todos":[{"id":1,"text":"first","done":false},{"id":2,"text":"second","done":true}],"nextId":3}`
		history := []core.ChatHistoryItem{{
			ToolCallStates: []core.ToolCallState{
				{
					ToolCall: core.ToolCall{Function: core.ToolCallFunction{Name: "Todo"}},
					Output:   []core.ContextItem{{Content: "Added todo #1: first\n\ntnt-todo:" + first}},
				},
				{
					ToolCall: core.ToolCall{Function: core.ToolCallFunction{Name: "Todo"}},
					Output:   []core.ContextItem{{Content: "Added todo #2: second\n\ntnt-todo:" + second}},
				},
			},
		}}
		todos, nextID := tools.ReadTodoState(history)
		if len(todos) != 2 || nextID != 3 {
			t.Fatalf("todos = %v nextId = %d", todos, nextID)
		}
	})

	t.Run("ignores payloads from other tools and malformed json", func(t *testing.T) {
		history := []core.ChatHistoryItem{{
			ToolCallStates: []core.ToolCallState{
				{
					ToolCall: core.ToolCall{Function: core.ToolCallFunction{Name: "Todo"}},
					Output:   []core.ContextItem{{Content: "Added todo #1: x\n\ntnt-todo:{not json"}},
				},
				{
					ToolCall: core.ToolCall{Function: core.ToolCallFunction{Name: "Bash"}},
					Output:   []core.ContextItem{{Content: `tnt-todo:{"action":"add","todos":[{"id":9,"text":"bad","done":false}],"nextId":10}`}},
				},
			},
		}}
		todos, _ := tools.ReadTodoState(history)
		if len(todos) != 0 {
			t.Fatalf("todos = %v, want empty", todos)
		}
	})

	t.Run("replays a state that a compaction carried forward", func(t *testing.T) {
		carried := tools.BuildTodoCarryContextItem([]tools.Todo{{ID: 1, Text: "carried work", Done: false}}, 2)
		if carried == nil {
			t.Fatal("expected carry context item")
		}
		history := []core.ChatHistoryItem{{
			Message:      core.ChatMessage{Role: "assistant", Content: "Summary of the conversation"},
			ContextItems: []core.ContextItemWithID{*carried},
		}}
		todos, nextID := tools.ReadTodoState(history)
		if len(todos) != 1 || todos[0].ID != 1 || todos[0].Text != "carried work" || todos[0].Done || nextID != 2 {
			t.Fatalf("got todos=%v nextId=%d", todos, nextID)
		}
	})

	t.Run("replays from the host's injected history, not the CLI singleton", func(t *testing.T) {
		previousProvider := tools.TodoHistoryProvider
		defer func() { tools.TodoHistoryProvider = previousProvider }()

		hosted := `{"action":"add","todos":[{"id":1,"text":"hosted session","done":false}],"nextId":2}`
		hostHistory := []core.ChatHistoryItem{assistantItemWithTodoContent(t, "x\n\ntnt-todo:"+hosted)}
		tools.TodoHistoryProvider = func() []core.ChatHistoryItem { return hostHistory }
		todos, _ := tools.ReadTodoState(nil)
		if len(todos) != 1 || todos[0].Text != "hosted session" {
			t.Fatalf("todos = %v", todos)
		}
		listed := runTodo(t, map[string]any{"action": "list"})
		if !strings.Contains(listed, "hosted session") || strings.Contains(listed, "cli singleton") {
			t.Fatalf("unexpected listed: %s", listed)
		}
	})

	t.Run("lets a todo call after the carry override it", func(t *testing.T) {
		carried := tools.BuildTodoCarryContextItem([]tools.Todo{{ID: 1, Text: "carried work", Done: false}}, 2)
		toggled := `{"action":"toggle","todos":[{"id":1,"text":"carried work","done":true}],"nextId":2}`
		history := []core.ChatHistoryItem{
			{
				Message:      core.ChatMessage{Role: "assistant", Content: "Summary of the conversation"},
				ContextItems: []core.ContextItemWithID{*carried},
			},
			assistantItemWithTodoContent(t, "Todo #1 completed\n\ntnt-todo:"+toggled),
		}
		todos, _ := tools.ReadTodoState(history)
		if len(todos) != 1 || !todos[0].Done {
			t.Fatalf("todos = %v", todos)
		}
	})
}
