// 文件用途：Todo 工具：在工具结果文本里以固定 payload 保存待办列表状态，
// 分支重放/压缩携带都能从历史还原出当时的最新清单；另提供压缩时携带状态的上下文条目。
//
// 来源：core/tools/todo.ts
package tools

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// Todo 是一条待办。
type Todo struct {
	ID   int    `json:"id"`
	Text string `json:"text"`
	Done bool   `json:"done"`
}

// TodoDetails 是序列化到结果文本里的状态载荷。
type TodoDetails struct {
	Action string `json:"action"`
	Todos  []Todo `json:"todos"`
	NextID int    `json:"nextId"`
	Error  string `json:"error,omitempty"`
}

const (
	todoDetailsPrefix = "tnt-todo:"
	todoToolName      = "Todo"
)

// TodoHistoryProvider 提供默认重放历史，对应 engineServices().todoHistory ?? chatHistory。
// shortcut: core/engine/context.ts（batch 07）尚未落盘；落盘后默认取 engine 的 todoHistory/chatHistory。
var TodoHistoryProvider func() []core.ChatHistoryItem

func defaultTodoHistory() []core.ChatHistoryItem {
	if TodoHistoryProvider == nil {
		return nil
	}
	return TodoHistoryProvider()
}

// ReadTodoState 从历史重放待办状态。状态保存在每次 todo 调用的工具结果里而非旁路文件，
// 重放分支并应用最新载荷即可重建该历史点的清单，分叉与恢复会话保持一致；
// 压缩把状态以相同 payload 作为上下文条目携带，工具调用被摘要后仍能找回。
func ReadTodoState(history []core.ChatHistoryItem) ([]Todo, int) {
	if history == nil {
		history = defaultTodoHistory()
	}
	todos := []Todo{}
	nextID := 1

	applyPayload := func(content string) {
		markerIndex := strings.Index(content, todoDetailsPrefix)
		if markerIndex == -1 {
			return
		}
		payload := content[markerIndex+len(todoDetailsPrefix):]
		var details struct {
			Todos  []Todo `json:"todos"`
			NextID *int   `json:"nextId"`
		}
		if err := json.Unmarshal([]byte(payload), &details); err != nil {
			// 畸形 payload 不应打断其余历史的重放。
			return
		}
		if details.Todos != nil {
			todos = details.Todos
			if details.NextID != nil {
				nextID = *details.NextID
			}
		}
	}

	for _, item := range history {
		for _, contextItem := range item.ContextItems {
			applyPayload(contextItem.Content)
		}
		for _, state := range item.ToolCallStates {
			if state.ToolCall.Function.Name != todoToolName {
				continue
			}
			for _, output := range state.Output {
				applyPayload(output.Content)
			}
		}
	}
	return todos, nextID
}

func formatTodos(todos []Todo) string {
	if len(todos) == 0 {
		return "No todos"
	}
	lines := make([]string, len(todos))
	for i, todo := range todos {
		mark := " "
		if todo.Done {
			mark = "x"
		}
		lines[i] = fmt.Sprintf("[%s] #%d: %s", mark, todo.ID, todo.Text)
	}
	return strings.Join(lines, "\n")
}

func serializeTodo(action string, todos []Todo, nextID int, text string, errorMessage string) string {
	details := TodoDetails{Action: action, Todos: todos, NextID: nextID}
	if errorMessage != "" {
		details.Error = errorMessage
	}
	encoded, _ := json.Marshal(details)
	return text + "\n\n" + todoDetailsPrefix + string(encoded)
}

// BuildTodoCarryContextItem 以 Todo 调用的相同 payload 格式返回待办列表，
// 供即将丢弃历史的调用方（压缩时挂在摘要消息上）携带；为空列表则不携带。
func BuildTodoCarryContextItem(todos []Todo, nextID int) *core.ContextItemWithID {
	if len(todos) == 0 {
		return nil
	}
	return &core.ContextItemWithID{
		ID: core.ContextItemID{ProviderTitle: "todo", ItemID: "todo-state"},
		ContextItem: core.ContextItem{
			Name:        "todo-state",
			Description: "The todo list as it stood when the conversation was compacted",
			Content: serializeTodo(
				"list",
				todos,
				nextID,
				"Current todo list:\n"+formatTodos(todos),
				"",
			),
		},
	}
}

func todoArgNumber(value any) *int {
	switch v := value.(type) {
	case float64:
		if v == float64(int(v)) {
			n := int(v)
			return &n
		}
	case float32:
		if float64(v) == float64(int(v)) {
			n := int(v)
			return &n
		}
	case int:
		return &v
	case int64:
		n := int(v)
		return &n
	}
	return nil
}

// todoTool 是 Todo 工具定义。
var todoTool = &Tool{
	Name:        todoToolName,
	DisplayName: "Todo",
	Description: `Manage the todo list for the current task. Actions: list, add (text), toggle (id), clear.
Use this to plan multi-step work and to keep the user informed about progress.
In plan mode, use it to record the implementation plan as todos.
Write each item's text in the language the user is speaking in this conversation; the list is user-facing UI.
WHEN TO USE IT: work with three or more steps. A single trivial task does not need a list, and neither does a question you can just answer.
WHEN TO UPDATE IT: keep exactly one item in_progress - two means the list is not telling the truth. Do not mark an item completed while its test still fails, its implementation is partial, or you have not verified the result; fix that item or reopen it instead.`,
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"action"},
		Properties: map[string]ParameterSchema{
			"action": {
				Type:        "string",
				Enum:        []string{"list", "add", "toggle", "clear"},
				Description: "The operation to perform",
			},
			"text": {
				Type:        "string",
				Description: "Todo text (required for add)",
			},
			"id": {
				Type:        "number",
				Description: "Todo id (required for toggle)",
			},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		todos, nextID := ReadTodoState(nil)
		action, _ := args["action"].(string)
		text, _ := args["text"].(string)

		switch action {
		case "add":
			if text == "" {
				return serializeTodo(
					"add",
					todos,
					nextID,
					`Error: text required for add. Next step: pass text as a string describing the todo item, for example { action: "add", text: "Run the tests" }.`,
					"text required",
				), nil
			}
			created := Todo{ID: nextID, Text: text, Done: false}
			updated := append(append([]Todo{}, todos...), created)
			return serializeTodo("add", updated, nextID+1, fmt.Sprintf("Added todo #%d: %s", created.ID, created.Text), ""), nil

		case "toggle":
			id := todoArgNumber(args["id"])
			if id == nil {
				return serializeTodo(
					"toggle",
					todos,
					nextID,
					`Error: id required for toggle. Next step: pass id as the number shown by { action: "list" }.`,
					"id required",
				), nil
			}
			found := false
			for _, todo := range todos {
				if todo.ID == *id {
					found = true
					break
				}
			}
			if !found {
				return serializeTodo(
					"toggle",
					todos,
					nextID,
					fmt.Sprintf(`Todo #%d not found. Next step: call { action: "list" } to see the current ids, then toggle one of them.`, *id),
					fmt.Sprintf("#%d not found", *id),
				), nil
			}
			updated := make([]Todo, len(todos))
			var target Todo
			for i, todo := range todos {
				if todo.ID == *id {
					todo.Done = !todo.Done
					target = todo
				}
				updated[i] = todo
			}
			state := "uncompleted"
			if target.Done {
				state = "completed"
			}
			return serializeTodo("toggle", updated, nextID, fmt.Sprintf("Todo #%d %s", target.ID, state), ""), nil

		case "clear":
			return serializeTodo("clear", []Todo{}, 1, fmt.Sprintf("Cleared %d todos", len(todos)), ""), nil

		case "list":
			fallthrough
		default:
			return serializeTodo("list", todos, nextID, formatTodos(todos), ""), nil
		}
	},
}

// TodoTool 导出 Todo 工具（对应 TS 的 todoTool）。
var TodoTool = todoTool
