// 对话历史压缩：把到指定下标为止的历史交给当前模型生成摘要，
// 摘要写到目标历史项的 conversationSummary 上并保存会话。
//
// 来源：core/util/conversationCompaction.ts
package util

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ChatModel 是压缩只需要的最小模型能力（core.ILLM 满足它）。
type ChatModel interface {
	Chat(ctx context.Context, messages []core.ChatMessage, options *core.LLMFullCompletionOptions) (core.ChatMessage, error)
}

// ConversationHistoryStore 是压缩需要的会话存取能力（HistoryManager 满足它）。
type ConversationHistoryStore interface {
	Load(sessionID string) (*core.Session, error)
	Save(session *core.Session) error
}

// CompactionParams 是压缩参数。
type CompactionParams struct {
	SessionID      string
	Index          int
	HistoryManager ConversationHistoryStore
	CurrentModel   ChatModel
}

var (
	analysisBlockRe = regexp.MustCompile(`(?is)<analysis>.*?</analysis>`)
	summaryBlockRe  = regexp.MustCompile(`(?is)<summary>(.*?)</summary>`)
)

// FormatCompactSummary 去掉旧摘要可能带的 <analysis> 标签，只留 <summary> 内容。
func FormatCompactSummary(content string) string {
	formatted := strings.TrimSpace(analysisBlockRe.ReplaceAllString(content, ""))
	if match := summaryBlockRe.FindStringSubmatch(formatted); match != nil {
		formatted = strings.TrimSpace(match[1])
	}
	return formatted
}

// CompactConversation 压缩指定下标之前的会话历史，生成摘要并写回目标历史项。
func CompactConversation(ctx context.Context, params CompactionParams) error {
	session, err := params.HistoryManager.Load(params.SessionID)
	if err != nil {
		return err
	}
	if session == nil || params.Index < 0 || params.Index >= len(session.History) {
		return errors.New("compaction target index out of range")
	}

	historyUpToIndex := session.History[:params.Index+1]
	summaryContent := ""
	filteredHistory := historyUpToIndex

	// 目标消息本身已有摘要（再次压缩）时忽略它，向前找最近一次摘要。
	searchHistory := historyUpToIndex
	if historyUpToIndex[params.Index].ConversationSummary != "" {
		searchHistory = historyUpToIndex[:params.Index]
	}
	for i := len(searchHistory) - 1; i >= 0; i-- {
		if summary := searchHistory[i].ConversationSummary; summary != "" {
			summaryContent = summary
			filteredHistory = historyUpToIndex[i+1:]
			break
		}
	}

	var messages []core.ChatMessage
	for _, item := range filteredHistory {
		if item.Message.Role == "user" && len(item.ContextItems) > 0 {
			messages = append(messages, core.ChatMessage{
				Role:    "user",
				Content: renderContextItemsInline(item.ContextItems) + "\n\n" + renderChatMessageInline(item.Message),
			})
		} else {
			messages = append(messages, item.Message)
		}
		// 工具调用只存在于 assistant 消息；缺失对应 tool 消息时补一条“已取消”。
		if item.Message.Role == "assistant" && len(item.Message.ToolCalls) > 0 {
			for _, toolCall := range item.Message.ToolCalls {
				found := false
				for _, candidate := range filteredHistory {
					if candidate.Message.Role == "tool" && candidate.Message.ToolCallID == toolCall.ID {
						found = true
						break
					}
				}
				if !found {
					messages = append(messages, core.ChatMessage{
						Role:       "tool",
						Content:    "Tool cancelled",
						ToolCallID: toolCall.ID,
					})
				}
			}
		}
	}

	if summaryContent != "" {
		messages = append([]core.ChatMessage{{
			Role:    "user",
			Content: "Previous conversation summary:\n\n" + summaryContent,
		}}, messages...)
	}
	messages = append(messages, core.ChatMessage{
		Role:    "user",
		Content: CompactionPromptTextOnly,
	})

	response, err := params.CurrentModel.Chat(ctx, messages, &core.LLMFullCompletionOptions{})
	if err != nil {
		return err
	}

	updatedHistory := append([]core.ChatHistoryItem(nil), session.History...)
	updatedHistory[params.Index].ConversationSummary = FormatCompactSummary(stripImagesInline(response.Content))

	updatedSession := *session
	updatedSession.History = updatedHistory
	return params.HistoryManager.Save(&updatedSession)
}

// shortcut: 以下三个渲染函数内联自 core/util/messageContent.ts；
// 待 batch 02.3 的 message_content.go 落盘后改为调用 RenderChatMessage /
// RenderContextItems / StripImages，并删掉这里。

func renderChatMessageInline(message core.ChatMessage) string {
	switch message.Role {
	case "user", "assistant", "thinking", "system":
		return stripImagesInline(message.Content)
	case "tool":
		if text, ok := message.Content.(string); ok {
			return text
		}
		return stripImagesInline(message.Content)
	default:
		return ""
	}
}

func stripImagesInline(messageContent any) string {
	switch value := messageContent.(type) {
	case nil:
		return ""
	case string:
		return value
	case []core.MessagePart:
		parts := make([]string, 0, len(value))
		for _, part := range value {
			if text, ok := renderMessagePart(part); ok {
				parts = append(parts, text)
			}
		}
		return strings.Join(parts, "\n")
	case []any:
		// 从 JSON 反序列化的历史里 part 是 map[string]any。
		parts := make([]string, 0, len(value))
		for _, raw := range value {
			partMap, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			switch partMap["type"] {
			case "text":
				text, _ := partMap["text"].(string)
				parts = append(parts, text)
			case "attachment":
				attachment, _ := partMap["attachment"].(map[string]any)
				label, _ := attachment["path"].(string)
				if label == "" {
					label, _ = attachment["name"].(string)
				}
				if label == "" {
					label, _ = attachment["ref"].(string)
				}
				if label == "" {
					label = "attachment"
				}
				kind, _ := attachment["kind"].(string)
				if kind == "image" {
					parts = append(parts, "[Image: "+label+"]")
				} else {
					parts = append(parts, "[File: "+label+"]")
				}
			}
		}
		return strings.Join(parts, "\n")
	default:
		return ""
	}
}

func renderMessagePart(part core.MessagePart) (string, bool) {
	switch part.Type {
	case "text":
		return part.Text, true
	case "attachment":
		if part.Attachment == nil {
			return "", false
		}
		label := part.Attachment.Path
		if label == "" {
			label = part.Attachment.Name
		}
		if label == "" {
			label = part.Attachment.Ref
		}
		if label == "" {
			label = "attachment"
		}
		if part.Attachment.Kind == "image" {
			return "[Image: " + label + "]", true
		}
		return "[File: " + label + "]", true
	}
	return "", false
}

func renderContextItemsInline(items []core.ContextItemWithID) string {
	parts := make([]string, 0, len(items))
	for _, item := range items {
		parts = append(parts, item.Content)
	}
	return strings.Join(parts, "\n\n")
}
