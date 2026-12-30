// 消息内容渲染工具：把多媒体 MessageContent 压成纯文本、统一成 MessagePart 列表。
//
// 来源：core/util/messageContent.ts
package util

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// messagePartsFromContent 把 string / []MessagePart / 泛型切片统一成 []MessagePart。
func messagePartsFromContent(messageContent any) ([]core.MessagePart, bool) {
	switch typed := messageContent.(type) {
	case []core.MessagePart:
		return typed, true
	case []any:
		parts := make([]core.MessagePart, 0, len(typed))
		for _, item := range typed {
			switch part := item.(type) {
			case core.MessagePart:
				parts = append(parts, part)
			case *core.MessagePart:
				if part != nil {
					parts = append(parts, *part)
				}
			case map[string]any:
				parts = append(parts, messagePartFromMap(part))
			}
		}
		return parts, true
	default:
		return nil, false
	}
}

// messagePartFromMap 兼容从 JSON 解码出来的 map 形态分片。
func messagePartFromMap(part map[string]any) core.MessagePart {
	result := core.MessagePart{}
	if value, ok := part["type"].(string); ok {
		result.Type = value
	}
	if value, ok := part["text"].(string); ok {
		result.Text = value
	}
	if imageURL, ok := part["imageUrl"].(map[string]any); ok {
		if u, ok := imageURL["url"].(string); ok {
			result.ImageURL = &core.ImageURLPart{URL: u}
		}
	}
	if audio, ok := part["audio"].(map[string]any); ok {
		data, _ := audio["data"].(string)
		format, _ := audio["format"].(string)
		result.Audio = &core.AudioPart{Data: data, Format: format}
	}
	if attachment, ok := part["attachment"].(map[string]any); ok {
		ref := &core.AttachmentRef{}
		if value, ok := attachment["kind"].(string); ok {
			ref.Kind = value
		}
		if value, ok := attachment["ref"].(string); ok {
			ref.Ref = value
		}
		if value, ok := attachment["path"].(string); ok {
			ref.Path = value
		}
		if value, ok := attachment["mime"].(string); ok {
			ref.Mime = value
		}
		if value, ok := attachment["name"].(string); ok {
			ref.Name = value
		}
		if value, ok := attachment["size"].(float64); ok {
			ref.Size = int(value)
		}
		result.Attachment = ref
	}
	return result
}

// StripImages 去掉图片/音频等非文本分片；附件替换为 `[Image: ...]` / `[File: ...]` 标签。
// 分片之间用换行连接，与 TS 的 flatMap(...).join("\n") 一致。
func StripImages(messageContent any) string {
	if text, ok := messageContent.(string); ok {
		return text
	}
	parts, ok := messagePartsFromContent(messageContent)
	if !ok {
		return ""
	}
	pieces := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part.Type {
		case "text":
			pieces = append(pieces, part.Text)
		case "attachment":
			if part.Attachment == nil {
				pieces = append(pieces, "[File: attachment]")
				continue
			}
			ref := part.Attachment
			label := ref.Path
			if label == "" {
				label = ref.Name
			}
			if label == "" {
				label = ref.Ref
			}
			if label == "" {
				label = "attachment"
			}
			if ref.Kind == "image" {
				pieces = append(pieces, fmt.Sprintf("[Image: %s]", label))
			} else {
				pieces = append(pieces, fmt.Sprintf("[File: %s]", label))
			}
		}
	}
	return strings.Join(pieces, "\n")
}

// RenderChatMessage 按角色渲染消息文本；thinking 按内容渲染，tool 原样返回。
func RenderChatMessage(message core.ChatMessage) string {
	switch message.Role {
	case "user", "assistant", "thinking", "system":
		return StripImages(message.Content)
	case "tool":
		if text, ok := message.Content.(string); ok {
			return text
		}
		return ""
	default:
		return ""
	}
}

// RenderContextItems 把上下文条目内容用空行拼接。
func RenderContextItems(contextItems []core.ContextItem) string {
	contents := make([]string, len(contextItems))
	for i, item := range contextItems {
		contents[i] = item.Content
	}
	return strings.Join(contents, "\n\n")
}

// RenderContextItemsWithStatus 与 RenderContextItems 相同，但为带状态的条目追加 `[Status: ...]`。
func RenderContextItemsWithStatus(contextItems []core.ContextItem) string {
	contents := make([]string, len(contextItems))
	for i, item := range contextItems {
		result := item.Content
		if item.Status != "" {
			result += fmt.Sprintf("\n[Status: %s]", item.Status)
		}
		contents[i] = result
	}
	return strings.Join(contents, "\n\n")
}

// NormalizeToMessageParts 把消息内容统一成 MessagePart 数组；
// user/assistant/thinking/system 保留数组内容，tool 包成一个文本分片。
func NormalizeToMessageParts(message core.ChatMessage) []core.MessagePart {
	switch message.Role {
	case "user", "assistant", "thinking", "system":
		if parts, ok := messagePartsFromContent(message.Content); ok {
			return parts
		}
		text, _ := message.Content.(string)
		return []core.MessagePart{{Type: "text", Text: text}}
	case "tool":
		text, _ := message.Content.(string)
		return []core.MessagePart{{Type: "text", Text: text}}
	default:
		return nil
	}
}
