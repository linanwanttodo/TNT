// 文件用途：ChatMessage 辅助判定（工具调用、空消息、角色判断、空消息补空格）。
// 来源：core/llm/messages.ts
package llm

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// messageParts 把消息内容归一为分片列表；字符串与非分片类型返回 false。
func messageParts(content core.MessageContent) ([]core.MessagePart, bool) {
	switch v := content.(type) {
	case []core.MessagePart:
		return v, true
	case []any:
		out := make([]core.MessagePart, 0, len(v))
		for _, item := range v {
			if part, ok := item.(core.MessagePart); ok {
				out = append(out, part)
			} else if m, ok := item.(map[string]any); ok {
				var part core.MessagePart
				if t, ok := m["type"].(string); ok {
					part.Type = t
				}
				if t, ok := m["text"].(string); ok {
					part.Text = t
				}
				out = append(out, part)
			}
		}
		return out, true
	case nil:
		return nil, false
	default:
		return nil, false
	}
}

// MessageHasToolCalls 判断消息是否是带工具调用的 assistant 消息。
func MessageHasToolCalls(msg core.ChatMessage) bool {
	return msg.Role == "assistant" && msg.ToolCalls != nil
}

// MessageIsEmpty 判断消息内容是否为空（字符串 trim 后为空，或所有分片都是空文本）。
func MessageIsEmpty(message core.ChatMessage) bool {
	if text, ok := message.Content.(string); ok {
		return strings.TrimSpace(text) == ""
	}
	if parts, ok := messageParts(message.Content); ok {
		for _, item := range parts {
			if !(item.Type == "text" && strings.TrimSpace(item.Text) == "") {
				return false
			}
		}
		return true
	}
	return false
}

// AddSpaceToAnyEmptyMessages 给空消息内容填一个空格（部分 provider 不接受空内容）。
func AddSpaceToAnyEmptyMessages(messages []core.ChatMessage) []core.ChatMessage {
	out := make([]core.ChatMessage, len(messages))
	for i, message := range messages {
		if MessageIsEmpty(message) {
			message.Content = " "
		}
		out[i] = message
	}
	return out
}

// IsUserOrToolMsg 判断消息是否存在且为 user 或 tool。
func IsUserOrToolMsg(msg *core.ChatMessage) bool {
	if msg == nil {
		return false
	}
	return msg.Role == "user" || msg.Role == "tool"
}

// IsToolMessageForID 判断消息是否为指定 toolCallId 的 tool 结果。
func IsToolMessageForID(msg *core.ChatMessage, toolCallID string) bool {
	return msg != nil && msg.Role == "tool" && msg.ToolCallID == toolCallID
}

// MessageHasToolCallID 判断 assistant 消息是否包含指定 id 的工具调用。
func MessageHasToolCallID(msg *core.ChatMessage, toolCallID string) bool {
	if msg == nil || msg.Role != "assistant" {
		return false
	}
	for _, call := range msg.ToolCalls {
		if call.ID == toolCallID {
			return true
		}
	}
	return false
}

// ChatMessageIsEmpty 按角色判断内容是否为空（system/user 空字符串、assistant 无内容且无工具调用）。
func ChatMessageIsEmpty(message core.ChatMessage) bool {
	switch message.Role {
	case "system", "user":
		text, ok := message.Content.(string)
		return ok && strings.TrimSpace(text) == ""
	case "assistant":
		text, ok := message.Content.(string)
		return ok && strings.TrimSpace(text) == "" && message.ToolCalls == nil
	case "thinking", "tool":
		return false
	default:
		return false
	}
}
