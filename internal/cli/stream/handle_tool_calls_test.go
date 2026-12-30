// handleToolCalls 的重复 tool_result 防护测试：预处理错误进 toolCallStates 而不是独立历史项。
//
// 来源：extensions/cli/src/stream/handleToolCalls.test.ts
package stream

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

type handleAssistantCall struct {
	content   string
	toolCalls any
	usage     any
	reasoning string
}

type handleToolResultCall struct {
	toolCallID string
	result     string
	status     string
}

// fakeHandleChatHistory 记录 handleToolCalls 对会话历史服务的调用。
type fakeHandleChatHistory struct {
	ready             bool
	history           []core.ChatHistoryItem
	assistantCalls    []handleAssistantCall
	toolResults       []handleToolResultCall
	addedHistoryItems []core.ChatHistoryItem
}

func (h *fakeHandleChatHistory) IsReady() bool { return h.ready }
func (h *fakeHandleChatHistory) GetHistory() []core.ChatHistoryItem {
	return h.history
}
func (h *fakeHandleChatHistory) GetHistoryForLLM(compactionIndex *int) []core.ChatHistoryItem {
	return h.history
}
func (h *fakeHandleChatHistory) AddUserMessage(content core.MessageContent, contextItems ...any) core.ChatHistoryItem {
	return core.ChatHistoryItem{}
}
func (h *fakeHandleChatHistory) AddAssistantMessage(content string, toolCalls any, usage any, reasoning string) core.ChatHistoryItem {
	h.assistantCalls = append(h.assistantCalls, handleAssistantCall{
		content: content, toolCalls: toolCalls, usage: usage, reasoning: reasoning,
	})
	return core.ChatHistoryItem{}
}
func (h *fakeHandleChatHistory) AddToolResult(toolCallID string, result string, status string) {
	h.toolResults = append(h.toolResults, handleToolResultCall{
		toolCallID: toolCallID, result: result, status: status,
	})
}
func (h *fakeHandleChatHistory) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	h.addedHistoryItems = append(h.addedHistoryItems, item)
	return item
}
func (h *fakeHandleChatHistory) SetHistory(history []core.ChatHistoryItem)         { h.history = history }
func (h *fakeHandleChatHistory) UpdateToolStatus(toolCallID string, status string) {}
func (h *fakeHandleChatHistory) GetSessionID() string                              { return "" }

func TestHandleToolCallsDuplicateToolResultPrevention(t *testing.T) {
	t.Run("stores assistant content when the stream is aborted without tool calls", func(t *testing.T) {
		// Go 把切片按值传入；预留容量让追加落在共享底层数组上，便于观察调用方的本地历史。
		chatHistory := make([]core.ChatHistoryItem, 1, 2)
		chatHistory[0] = core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "user", Content: "Test prompt"},
			ContextItems: []core.ContextItemWithID{},
		}
		service := &fakeHandleChatHistory{ready: false}
		services := &engine.EngineServices{ChatHistory: service}
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			corestream.HandleToolCalls(ctx, corestream.HandleToolCallsOptions{
				ToolCalls:   []corestream.ToolCall{},
				ChatHistory: chatHistory,
				Content:     "partial answer",
				Callbacks:   nil,
				IsHeadless:  false,
			})
		})

		extended := chatHistory[:2]
		last := extended[len(extended)-1]
		if last.Message.Role != "assistant" || last.Message.Content != "partial answer" {
			t.Fatalf("last message = %+v, want assistant partial answer", last.Message)
		}
	})

	t.Run("passes the reasoning channel to the assistant message", func(t *testing.T) {
		chatHistory := []core.ChatHistoryItem{{
			Message:      core.ChatMessage{Role: "user", Content: "Test prompt"},
			ContextItems: []core.ContextItemWithID{},
		}}
		service := &fakeHandleChatHistory{ready: true}
		services := &engine.EngineServices{ChatHistory: service}
		reasoning := "checking the parser"
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			corestream.HandleToolCalls(ctx, corestream.HandleToolCallsOptions{
				ToolCalls: []corestream.ToolCall{{
					ID:           "tool-call-1",
					Name:         "Read",
					Arguments:    map[string]any{},
					ArgumentsStr: "{}",
				}},
				ChatHistory: chatHistory,
				Content:     "Reading now",
				Callbacks:   nil,
				IsHeadless:  false,
				Reasoning:   &reasoning,
			})
		})

		if len(service.assistantCalls) != 1 {
			t.Fatalf("addAssistantMessage called %d times, want 1", len(service.assistantCalls))
		}
		call := service.assistantCalls[0]
		if call.content != "Reading now" {
			t.Fatalf("content = %q, want Reading now", call.content)
		}
		if _, ok := call.toolCalls.([]core.ToolCallDelta); !ok {
			t.Fatalf("toolCalls = %T, want []core.ToolCallDelta", call.toolCalls)
		}
		if call.usage != nil {
			t.Fatalf("usage = %+v, want nil", call.usage)
		}
		if call.reasoning != "checking the parser" {
			t.Fatalf("reasoning = %q, want checking the parser", call.reasoning)
		}
	})

	t.Run("should store preprocessing errors in toolCallStates, not as separate history items", func(t *testing.T) {
		chatHistory := []core.ChatHistoryItem{{
			Message:      core.ChatMessage{Role: "user", Content: "Test prompt"},
			ContextItems: []core.ContextItemWithID{},
		}}
		service := &fakeHandleChatHistory{ready: true}
		services := &engine.EngineServices{ChatHistory: service}
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			corestream.HandleToolCalls(ctx, corestream.HandleToolCallsOptions{
				ToolCalls: []corestream.ToolCall{{
					ID:           "tool-call-1",
					Name:         "invalid_tool",
					Arguments:    map[string]any{},
					ArgumentsStr: "{}",
				}},
				ChatHistory: chatHistory,
				Content:     "Let me try that tool",
				Callbacks:   nil,
				IsHeadless:  false,
			})
		})

		// 关键：应调用 addToolResult 更新 toolCallState。
		if len(service.toolResults) != 1 {
			t.Fatalf("addToolResult called %d times, want 1", len(service.toolResults))
		}
		result := service.toolResults[0]
		if result.toolCallID != "tool-call-1" || result.status != "errored" {
			t.Fatalf("addToolResult = %+v, want tool-call-1/errored", result)
		}
		if !strings.Contains(result.result, "Tool invalid_tool not found") {
			t.Fatalf("addToolResult content = %q, want tool-not-found message", result.result)
		}
		// 关键：不应单独 addHistoryItem（否则会出现重复 tool_result）。
		if len(service.addedHistoryItems) != 0 {
			t.Fatalf("addHistoryItem called %d times, want 0", len(service.addedHistoryItems))
		}
	})

	t.Run("should produce exactly one tool_result per tool call when converting to API format", func(t *testing.T) {
		historyWithToolResults := []core.ChatHistoryItem{
			{
				Message:      core.ChatMessage{Role: "user", Content: "Run a command"},
				ContextItems: []core.ContextItemWithID{},
			},
			{
				Message: core.ChatMessage{
					Role:    "assistant",
					Content: "I'll run that for you",
					ToolCalls: []core.ToolCallDelta{{
						ID:   "tool-call-1",
						Type: "function",
						Function: &core.ToolCallFunction{
							Name:      "run_command",
							Arguments: `{"cmd":"ls"}`,
						},
					}},
				},
				ContextItems: []core.ContextItemWithID{},
				ToolCallStates: []core.ToolCallState{{
					ToolCallID: "tool-call-1",
					ToolCall: core.ToolCall{
						ID:   "tool-call-1",
						Type: "function",
						Function: core.ToolCallFunction{
							Name:      "run_command",
							Arguments: `{"cmd":"ls"}`,
						},
					},
					Status:     "done",
					ParsedArgs: map[string]any{"cmd": "ls"},
					Output: []core.ContextItem{{
						Content:     "file1.txt\nfile2.txt",
						Name:        "Tool Result",
						Description: "Tool execution result",
					}},
				}},
			},
		}

		messages, err := coreutil.ConvertFromUnifiedHistory(historyWithToolResults)
		if err != nil {
			t.Fatalf("ConvertFromUnifiedHistory: %v", err)
		}
		toolMessages := []coreutil.ChatCompletionMessageParam{}
		for _, message := range messages {
			if message.Role == "tool" {
				toolMessages = append(toolMessages, message)
			}
		}
		if len(toolMessages) != 1 {
			t.Fatalf("tool messages = %d, want 1", len(toolMessages))
		}
		if toolMessages[0].Content != "file1.txt\nfile2.txt" || toolMessages[0].ToolCallID != "tool-call-1" || toolMessages[0].Role != "tool" {
			t.Fatalf("tool message = %+v", toolMessages[0])
		}
	})

	t.Run("should NOT produce duplicate tool_results even with errored tool calls", func(t *testing.T) {
		historyWithErroredTool := []core.ChatHistoryItem{
			{
				Message:      core.ChatMessage{Role: "user", Content: "Use invalid tool"},
				ContextItems: []core.ContextItemWithID{},
			},
			{
				Message: core.ChatMessage{
					Role:    "assistant",
					Content: "",
					ToolCalls: []core.ToolCallDelta{{
						ID:   "tool-call-error",
						Type: "function",
						Function: &core.ToolCallFunction{
							Name:      "nonexistent",
							Arguments: "{}",
						},
					}},
				},
				ContextItems: []core.ContextItemWithID{},
				ToolCallStates: []core.ToolCallState{{
					ToolCallID: "tool-call-error",
					ToolCall: core.ToolCall{
						ID:   "tool-call-error",
						Type: "function",
						Function: core.ToolCallFunction{
							Name:      "nonexistent",
							Arguments: "{}",
						},
					},
					Status:     "errored",
					ParsedArgs: map[string]any{},
					Output: []core.ContextItem{{
						Content:     "Tool nonexistent not found",
						Name:        "Tool Result",
						Description: "Tool execution result",
					}},
				}},
			},
		}

		messages, err := coreutil.ConvertFromUnifiedHistory(historyWithErroredTool)
		if err != nil {
			t.Fatalf("ConvertFromUnifiedHistory: %v", err)
		}
		toolMessagesForCall := []coreutil.ChatCompletionMessageParam{}
		for _, message := range messages {
			if message.Role == "tool" && message.ToolCallID == "tool-call-error" {
				toolMessagesForCall = append(toolMessagesForCall, message)
			}
		}
		if len(toolMessagesForCall) != 1 {
			t.Fatalf("tool messages = %d, want 1", len(toolMessagesForCall))
		}
		if toolMessagesForCall[0].Content != "Tool nonexistent not found" || toolMessagesForCall[0].ToolCallID != "tool-call-error" {
			t.Fatalf("tool message = %+v", toolMessagesForCall[0])
		}
	})

	t.Run("demonstrates the duplicate bug when tool messages are stored separately", func(t *testing.T) {
		// 坏模式：独立 tool 消息与 toolCallStates 同时存在——旧实现会这样，导致重复 tool_result。
		badHistoryWithDuplicates := []core.ChatHistoryItem{
			{
				Message:      core.ChatMessage{Role: "user", Content: "Run command"},
				ContextItems: []core.ContextItemWithID{},
			},
			{
				Message: core.ChatMessage{
					Role:    "assistant",
					Content: "",
					ToolCalls: []core.ToolCallDelta{{
						ID:   "duplicate-call",
						Type: "function",
						Function: &core.ToolCallFunction{
							Name:      "run_command",
							Arguments: `{"cmd":"ls"}`,
						},
					}},
				},
				ContextItems: []core.ContextItemWithID{},
				ToolCallStates: []core.ToolCallState{{
					ToolCallID: "duplicate-call",
					ToolCall: core.ToolCall{
						ID:   "duplicate-call",
						Type: "function",
						Function: core.ToolCallFunction{
							Name:      "run_command",
							Arguments: `{"cmd":"ls"}`,
						},
					},
					Status:     "done",
					ParsedArgs: map[string]any{"cmd": "ls"},
					Output: []core.ContextItem{{
						Content:     "Result from toolCallStates",
						Name:        "Tool Result",
						Description: "Tool execution result",
					}},
				}},
			},
			{
				Message: core.ChatMessage{
					Role:       "tool",
					Content:    "Result from standalone message",
					ToolCallID: "duplicate-call",
				},
				ContextItems: []core.ContextItemWithID{},
			},
		}

		messages, err := coreutil.ConvertFromUnifiedHistory(badHistoryWithDuplicates)
		if err != nil {
			t.Fatalf("ConvertFromUnifiedHistory: %v", err)
		}
		toolMessagesForCall := 0
		for _, message := range messages {
			if message.Role == "tool" && message.ToolCallID == "duplicate-call" {
				toolMessagesForCall++
			}
		}
		// 坏模式下会出现两条 tool 消息（bug）；修复保证不会产生这种模式。
		if toolMessagesForCall != 2 {
			t.Fatalf("tool messages = %d, want 2", toolMessagesForCall)
		}
	})

	t.Run("should update toolCallStates in fallback mode for preprocessing errors", func(t *testing.T) {
		chatHistory := make([]core.ChatHistoryItem, 1, 2)
		chatHistory[0] = core.ChatHistoryItem{
			Message:      core.ChatMessage{Role: "user", Content: "Test prompt"},
			ContextItems: []core.ContextItemWithID{},
		}
		service := &fakeHandleChatHistory{ready: false}
		services := &engine.EngineServices{ChatHistory: service}
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			corestream.HandleToolCalls(ctx, corestream.HandleToolCallsOptions{
				ToolCalls: []corestream.ToolCall{{
					ID:           "fallback-tool-1",
					Name:         "broken_tool",
					Arguments:    map[string]any{"arg": "value"},
					ArgumentsStr: `{"arg":"value"}`,
				}},
				ChatHistory: chatHistory,
				Content:     "",
				Callbacks:   nil,
				IsHeadless:  false,
			})
		})

		// 回退模式下不应调用服务方法写结果。
		if len(service.toolResults) != 0 {
			t.Fatalf("addToolResult called %d times, want 0", len(service.toolResults))
		}
		if len(service.addedHistoryItems) != 0 {
			t.Fatalf("addHistoryItem called %d times, want 0", len(service.addedHistoryItems))
		}

		extended := chatHistory[:2]
		var assistantItem *core.ChatHistoryItem
		for i := range extended {
			if extended[i].Message.Role == "assistant" && len(extended[i].ToolCallStates) > 0 {
				assistantItem = &extended[i]
				break
			}
		}
		if assistantItem == nil {
			t.Fatalf("no assistant item with toolCallStates in local history")
		}
		var toolState *core.ToolCallState
		for i := range assistantItem.ToolCallStates {
			if assistantItem.ToolCallStates[i].ToolCallID == "fallback-tool-1" {
				toolState = &assistantItem.ToolCallStates[i]
				break
			}
		}
		if toolState == nil {
			t.Fatalf("toolState for fallback-tool-1 missing")
		}
		if toolState.Status != "errored" {
			t.Fatalf("status = %q, want errored", toolState.Status)
		}
		if len(toolState.Output) != 1 {
			t.Fatalf("output = %+v, want 1 entry", toolState.Output)
		}
		output := toolState.Output[0]
		if output.Name != "Tool Result" || output.Description != "Tool execution result" ||
			!strings.Contains(output.Content, "Tool broken_tool not found") {
			t.Fatalf("output = %+v", output)
		}

		// 关键：本地历史不应出现独立的 tool 消息。
		separateToolMessages := 0
		for _, item := range extended {
			if item.Message.Role == "tool" {
				separateToolMessages++
			}
		}
		if separateToolMessages != 0 {
			t.Fatalf("separate tool messages = %d, want 0", separateToolMessages)
		}
	})
}
