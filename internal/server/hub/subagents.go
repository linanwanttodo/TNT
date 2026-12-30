package hub

// 子代理（子会话）事件转发：把子会话的增量、推理与工具调用映射为带 subagent 字段的 chat 事件。

import (
	"github.com/linanwanttodo/TNT/internal/server/acp"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// handleSubagentUpdate 将子会话更新广播给客户端，subagent 字段区分所属子代理。
func (h *Hub) handleSubagentUpdate(chatID, turnID, subID string, u acp.Update) {
	partID := turnID + "-" + subID + "-part-1"
	reasoningID := turnID + "-" + subID + "-reasoning-1"
	switch u.Kind {
	case "delta":
		h.broadcast(protocol.EventMessage("chat/responsePart", map[string]any{
			"chat": chatID, "turnId": turnID, "subagent": subID,
			"part": map[string]any{"kind": "markdown", "id": partID},
		}))
		h.broadcast(protocol.EventMessage("chat/delta", map[string]any{
			"chat": chatID, "turnId": turnID, "subagent": subID, "partId": partID, "content": u.Text,
		}))
	case "reasoning":
		h.broadcast(protocol.EventMessage("chat/responsePart", map[string]any{
			"chat": chatID, "turnId": turnID, "subagent": subID,
			"part": map[string]any{"kind": "reasoning", "id": reasoningID},
		}))
		h.broadcast(protocol.EventMessage("chat/reasoning", map[string]any{
			"chat": chatID, "turnId": turnID, "subagent": subID, "partId": reasoningID, "content": u.Text,
		}))
	case "toolCallStart", "toolCallComplete":
		if u.ToolCallID == "" {
			return
		}
		id := subID + ":" + u.ToolCallID
		h.broadcast(protocol.EventMessage("chat/responsePart", map[string]any{
			"chat": chatID, "turnId": turnID, "subagent": subID,
			"part": map[string]any{"kind": "toolCall", "id": id, "toolCall": map[string]any{
				"toolCallId": id, "toolName": u.ToolName,
				"displayName": u.Title, "invocationMessage": u.Title, "status": u.Status,
			}},
		}))
		h.broadcast(protocol.EventMessage("chat/toolCallStart", map[string]any{
			"chat": chatID, "turnId": turnID, "subagent": subID, "toolCallId": id,
			"toolName": u.ToolName, "displayName": u.Title, "title": u.Title, "status": u.Status,
		}))
	case "plan":
		h.broadcast(protocol.EventMessage("chat/responsePart", map[string]any{
			"chat": chatID, "turnId": turnID, "subagent": subID,
			"part": map[string]any{"kind": "plan", "id": turnID + "-" + subID + "-plan", "entries": u.Content},
		}))
	}
}
