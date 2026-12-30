// 修复悬空工具调用：助手消息声明了工具调用但结果从未落盘时，用固定占位结果补齐，
// 否则 provider 拒绝 history（tool_calls 未被应答）。
// 来源：core/session/repairDanglingToolCalls.ts
package session

import (
	"encoding/json"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// InterruptedToolResultContent 是修复后记录的工具结果占位文案。
const InterruptedToolResultContent = "Tool execution was interrupted before a result was recorded."

// interruptedStatus 与 services.chatHistory.addToolResult(id, content, "errored") 写的终态一致。
const interruptedStatus core.ToolStatus = "errored"

func interruptedOutput() []core.ContextItem {
	return []core.ContextItem{{
		Content:     InterruptedToolResultContent,
		Name:        "Tool Result",
		Description: "Tool execution result",
	}}
}

func hasRecordedResult(state core.ToolCallState) bool {
	return len(state.Output) > 0
}

func tryParseArguments(raw string) any {
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err == nil {
		return parsed
	}
	// 截断的调用带未闭合 JSON：保留原文本，解析结果留空而不猜测参数。
	return map[string]any{}
}

// declaredCallIDs 返回助手消息声明的全部工具调用 id（声明顺序）。
func declaredCallIDs(message core.ChatMessage, states []core.ToolCallState) []string {
	ids := []string{}
	seen := map[string]bool{}
	for _, delta := range message.ToolCalls {
		if delta.ID != "" && !seen[delta.ID] {
			seen[delta.ID] = true
			ids = append(ids, delta.ID)
		}
	}
	for _, state := range states {
		if state.ToolCallID != "" && !seen[state.ToolCallID] {
			seen[state.ToolCallID] = true
			ids = append(ids, state.ToolCallID)
		}
	}
	return ids
}

func interruptedState(message core.ChatMessage, toolCallID string) core.ToolCallState {
	name := ""
	argumentsText := ""
	for _, candidate := range message.ToolCalls {
		if candidate.ID == toolCallID {
			if candidate.Function != nil {
				name = candidate.Function.Name
				argumentsText = candidate.Function.Arguments
			}
			break
		}
	}
	return core.ToolCallState{
		ToolCallID: toolCallID,
		ToolCall: core.ToolCall{
			ID:       toolCallID,
			Type:     "function",
			Function: core.ToolCallFunction{Name: name, Arguments: argumentsText},
		},
		Status:     interruptedStatus,
		ParsedArgs: tryParseArguments(argumentsText),
		Output:     interruptedOutput(),
	}
}

func withInterruptedResults(item core.ChatHistoryItem, danglingIDs []string) core.ChatHistoryItem {
	states := make([]core.ToolCallState, len(item.ToolCallStates))
	copy(states, item.ToolCallStates)
	for _, toolCallID := range danglingIDs {
		index := -1
		for i, state := range states {
			if state.ToolCallID == toolCallID {
				index = i
				break
			}
		}
		if index >= 0 {
			// 调用本身（名称、原始参数、附加内容）保持原样，只补上缺失结果。
			updated := states[index]
			updated.Status = interruptedStatus
			updated.Output = interruptedOutput()
			states[index] = updated
		} else {
			states = append(states, interruptedState(item.Message, toolCallID))
		}
	}
	item.ToolCallStates = states
	return item
}

// RepairDanglingToolCalls 为同一进程中未完成记录结果的助手工具调用补占位结果；
// 已有结果的调用保持原样；无需修复时返回原切片（保持调用方可依赖的同一性）。
func RepairDanglingToolCalls(history []core.ChatHistoryItem) []core.ChatHistoryItem {
	answered := map[string]bool{}
	for _, item := range history {
		if item.Message.Role == "tool" && item.Message.ToolCallID != "" {
			answered[item.Message.ToolCallID] = true
		}
		for _, state := range item.ToolCallStates {
			if hasRecordedResult(state) {
				answered[state.ToolCallID] = true
			}
		}
	}
	changed := false
	repaired := make([]core.ChatHistoryItem, len(history))
	for index, item := range history {
		if item.Message.Role != "assistant" {
			repaired[index] = item
			continue
		}
		declared := declaredCallIDs(item.Message, item.ToolCallStates)
		dangling := []string{}
		for _, id := range declared {
			if !answered[id] {
				dangling = append(dangling, id)
			}
		}
		if len(dangling) == 0 {
			repaired[index] = item
			continue
		}
		changed = true
		repaired[index] = withInterruptedResults(item, dangling)
	}
	if !changed {
		return history
	}
	return repaired
}

// MessageContentText 提取消息内容的纯文本（字符串或分片数组）。
func MessageContentText(content any) string {
	switch typed := content.(type) {
	case string:
		return typed
	case []core.MessagePart:
		parts := make([]string, 0, len(typed))
		for _, part := range typed {
			parts = append(parts, part.Text)
		}
		return strings.Join(parts, "\n")
	case []any:
		parts := make([]string, 0, len(typed))
		for _, raw := range typed {
			switch part := raw.(type) {
			case string:
				parts = append(parts, part)
			case map[string]any:
				if text, ok := part["text"].(string); ok {
					parts = append(parts, text)
				}
			case core.MessagePart:
				parts = append(parts, part.Text)
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}
