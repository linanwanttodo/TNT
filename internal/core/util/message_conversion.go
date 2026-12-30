// 消息格式转换：OpenAI ChatCompletionMessageParam 与统一 ChatHistoryItem 互转。
//
// 来源：core/util/messageConversion.ts
package util

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

const readToolInlineImageLimitBytes = 3 * 1024 * 1024

// ConvertOptions 是消息转换选项。
type ConvertOptions struct {
	InlineImages bool
}

// ChatCompletionToolCallFunction 是 OpenAI 工具调用函数体。
type ChatCompletionToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ChatCompletionToolCall 是 OpenAI assistant 消息里的工具调用。
type ChatCompletionToolCall struct {
	ID           string                         `json:"id"`
	Type         string                         `json:"type,omitempty"`
	Function     ChatCompletionToolCallFunction `json:"function"`
	ExtraContent any                            `json:"extra_content,omitempty"`
}

// ChatCompletionMessageParam 是 OpenAI 聊天消息参数（对应 openai 包的联合类型）。
type ChatCompletionMessageParam struct {
	Role       string                   `json:"role"`
	Content    any                      `json:"content,omitempty"`
	ToolCalls  []ChatCompletionToolCall `json:"tool_calls,omitempty"`
	ToolCallID string                   `json:"tool_call_id,omitempty"`
}

// messageConversionAttachmentBackend 是附件物化的宿主后端；
// 真实后端由 core/attachments 注册，这里保留同名注入点供消息转换使用。
type MessageConversionAttachmentBackend interface {
	FilePathIfExists(ref core.AttachmentRef) *string
	ReadAsDataURL(ref core.AttachmentRef) *string
	PutDataURL(dataURL string) *core.AttachmentRef
}

type messageConversionAttachmentBackend = MessageConversionAttachmentBackend

var messageConversionBackend messageConversionAttachmentBackend

// SetMessageConversionAttachmentBackend 供宿主接入真实附件存储。
func SetMessageConversionAttachmentBackend(backend MessageConversionAttachmentBackend) {
	messageConversionBackend = backend
}

// setMessageConversionAttachmentBackend 供测试注入附件后端。
func setMessageConversionAttachmentBackend(backend messageConversionAttachmentBackend) {
	messageConversionBackend = backend
}

func attachmentDisplayName(ref core.AttachmentRef) string {
	if ref.Name != "" {
		return ref.Name
	}
	if ref.Path != "" {
		return filepath.Base(ref.Path)
	}
	if ref.Ref != "" {
		return ref.Ref
	}
	return "attachment"
}

func attachmentResolveFilePath(ref core.AttachmentRef) *string {
	if messageConversionBackend != nil {
		return messageConversionBackend.FilePathIfExists(ref)
	}
	if ref.Path != "" {
		path := ref.Path
		return &path
	}
	return nil
}

func formatAttachmentSize(bytes int) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	}
	if bytes < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(bytes)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(bytes)/(1024*1024))
}

func materializeAttachmentPart(part core.MessagePart, inlineImages bool) core.MessagePart {
	if part.Type != "attachment" || part.Attachment == nil {
		return part
	}
	ref := *part.Attachment

	if ref.Kind == "image" {
		shouldInline := inlineImages || ref.Size > readToolInlineImageLimitBytes
		if shouldInline {
			var dataURL *string
			if messageConversionBackend != nil {
				dataURL = messageConversionBackend.ReadAsDataURL(ref)
			}
			if dataURL == nil || *dataURL == "" {
				return core.MessagePart{
					Type: "text",
					Text: fmt.Sprintf("[Image attachment unavailable: %s]", attachmentDisplayName(ref)),
				}
			}
			return core.MessagePart{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: *dataURL}}
		}
		filePath := attachmentResolveFilePath(ref)
		if filePath == nil {
			return core.MessagePart{
				Type: "text",
				Text: fmt.Sprintf("[Image attachment unavailable: %s]", attachmentDisplayName(ref)),
			}
		}
		return core.MessagePart{Type: "text", Text: fmt.Sprintf("[Image: %s]", *filePath)}
	}

	filePath := attachmentResolveFilePath(ref)
	if filePath == nil {
		return core.MessagePart{
			Type: "text",
			Text: fmt.Sprintf("[File attachment unavailable: %s]", attachmentDisplayName(ref)),
		}
	}
	name := attachmentDisplayName(ref)
	if name != "" && name != filepath.Base(*filePath) {
		return core.MessagePart{
			Type: "text",
			Text: fmt.Sprintf("[File: %s (%s, %s)]", name, *filePath, formatAttachmentSize(ref.Size)),
		}
	}
	return core.MessagePart{Type: "text", Text: fmt.Sprintf("[File: %s]", *filePath)}
}

// ConvertToUnifiedMessage 把 OpenAI 消息转换为统一 ChatMessage。
func ConvertToUnifiedMessage(message ChatCompletionMessageParam) (core.ChatMessage, error) {
	switch message.Role {
	case "system":
		content, _ := message.Content.(string)
		return core.ChatMessage{Role: "system", Content: content}, nil
	case "user":
		content, err := convertMessageContent(message.Content)
		if err != nil {
			return core.ChatMessage{}, err
		}
		return core.ChatMessage{Role: "user", Content: content}, nil
	case "assistant":
		rawContent := message.Content
		if rawContent == nil {
			rawContent = ""
		}
		content, err := convertMessageContent(rawContent)
		if err != nil {
			return core.ChatMessage{}, err
		}
		assistant := core.ChatMessage{Role: "assistant", Content: content}
		if len(message.ToolCalls) > 0 {
			for _, toolCall := range message.ToolCalls {
				assistant.ToolCalls = append(assistant.ToolCalls, core.ToolCallDelta{
					ID:   toolCall.ID,
					Type: "function",
					Function: &core.ToolCallFunction{
						Name:      toolCall.Function.Name,
						Arguments: toolCall.Function.Arguments,
					},
				})
			}
		}
		return assistant, nil
	case "tool":
		content, _ := message.Content.(string)
		return core.ChatMessage{Role: "tool", Content: content, ToolCallID: message.ToolCallID}, nil
	default:
		return core.ChatMessage{}, fmt.Errorf("Unsupported message role: %s", message.Role)
	}
}

// ConvertFromUnifiedMessage 把统一 ChatMessage 转回 OpenAI 消息。
func ConvertFromUnifiedMessage(message core.ChatMessage, opts *ConvertOptions) (ChatCompletionMessageParam, error) {
	switch message.Role {
	case "system":
		return ChatCompletionMessageParam{Role: "system", Content: message.Content}, nil
	case "user":
		content, err := convertFromMessageContent(message.Content, opts)
		if err != nil {
			return ChatCompletionMessageParam{}, err
		}
		return ChatCompletionMessageParam{Role: "user", Content: content}, nil
	case "assistant":
		content, err := convertFromMessageContent(message.Content, opts)
		if err != nil {
			return ChatCompletionMessageParam{}, err
		}
		result := ChatCompletionMessageParam{Role: "assistant", Content: content}
		if len(message.ToolCalls) > 0 {
			for _, toolCall := range message.ToolCalls {
				fn := ChatCompletionToolCallFunction{}
				if toolCall.Function != nil {
					fn = ChatCompletionToolCallFunction{
						Name:      toolCall.Function.Name,
						Arguments: toolCall.Function.Arguments,
					}
				}
				result.ToolCalls = append(result.ToolCalls, ChatCompletionToolCall{
					ID:       toolCall.ID,
					Type:     "function",
					Function: fn,
				})
			}
		}
		return result, nil
	case "tool":
		content, _ := message.Content.(string)
		return ChatCompletionMessageParam{
			Role:       "tool",
			Content:    content,
			ToolCallID: message.ToolCallID,
		}, nil
	case "thinking":
		// thinking 消息没有直接对应，转为 assistant 内容。
		content, err := convertFromMessageContent(message.Content, opts)
		if err != nil {
			return ChatCompletionMessageParam{}, err
		}
		return ChatCompletionMessageParam{Role: "assistant", Content: content}, nil
	default:
		return ChatCompletionMessageParam{}, fmt.Errorf("Unsupported message role: %s", message.Role)
	}
}

func convertMessageContent(content any) (any, error) {
	if content == nil {
		return "", nil
	}
	if text, ok := content.(string); ok {
		return text, nil
	}
	var rawParts []any
	switch typed := content.(type) {
	case []any:
		rawParts = typed
	case []map[string]any:
		for _, item := range typed {
			rawParts = append(rawParts, item)
		}
	case []core.MessagePart:
		parts := make([]core.MessagePart, len(typed))
		copy(parts, typed)
		return parts, nil
	default:
		return nil, fmt.Errorf("Unsupported content type: %T", content)
	}

	parts := make([]core.MessagePart, 0, len(rawParts))
	for _, item := range rawParts {
		part, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("Unsupported content part type: %v", item)
		}
		partType, _ := part["type"].(string)
		switch partType {
		case "text":
			text, _ := part["text"].(string)
			parts = append(parts, core.MessagePart{Type: "text", Text: text})
		case "image_url":
			url := ""
			if imageURL, ok := part["image_url"].(map[string]any); ok {
				url, _ = imageURL["url"].(string)
			}
			parts = append(parts, core.MessagePart{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: url}})
		case "input_audio":
			data, format := "", ""
			if audio, ok := part["input_audio"].(map[string]any); ok {
				data, _ = audio["data"].(string)
				format, _ = audio["format"].(string)
			}
			parts = append(parts, core.MessagePart{Type: "audio", Audio: &core.AudioPart{Data: data, Format: format}})
		default:
			return nil, fmt.Errorf("Unsupported content part type: %s", partType)
		}
	}
	return parts, nil
}

func convertFromMessageContent(content any, opts *ConvertOptions) (any, error) {
	if text, ok := content.(string); ok {
		return text, nil
	}
	parts, ok := messagePartsFromContent(content)
	if !ok {
		return nil, fmt.Errorf("Unsupported content type: %T", content)
	}
	inlineImages := opts != nil && opts.InlineImages
	result := make([]any, 0, len(parts))
	for _, part := range parts {
		if part.Type == "attachment" {
			materialized := materializeAttachmentPart(part, inlineImages)
			converted, err := convertFromMessageContent([]core.MessagePart{materialized}, opts)
			if err != nil {
				return nil, err
			}
			if list, ok := converted.([]any); ok {
				result = append(result, list...)
			} else {
				result = append(result, converted)
			}
			continue
		}
		switch part.Type {
		case "text":
			result = append(result, map[string]any{"type": "text", "text": part.Text})
		case "imageUrl":
			url := ""
			if part.ImageURL != nil {
				url = part.ImageURL.URL
			}
			result = append(result, map[string]any{
				"type":      "image_url",
				"image_url": map[string]any{"url": url},
			})
		case "audio":
			data, format := "", ""
			if part.Audio != nil {
				data = part.Audio.Data
				format = part.Audio.Format
			}
			result = append(result, map[string]any{
				"type":        "input_audio",
				"input_audio": map[string]any{"data": data, "format": format},
			})
		default:
			return nil, fmt.Errorf("Unsupported content part type: %s", part.Type)
		}
	}
	return result, nil
}

// CreateHistoryItem 创建带上下文与工具状态的 ChatHistoryItem。
func CreateHistoryItem(
	message core.ChatMessage,
	contextItems []core.ContextItemWithID,
	toolCallStates ...[]core.ToolCallState,
) core.ChatHistoryItem {
	item := core.ChatHistoryItem{Message: message, ContextItems: contextItems}
	if len(toolCallStates) > 0 && toolCallStates[0] != nil {
		item.ToolCallStates = toolCallStates[0]
	}
	return item
}

func handleToolResult(
	unifiedMessage core.ChatMessage,
	pendingToolCalls map[string]core.ToolCall,
	historyItems []core.ChatHistoryItem,
) {
	toolCall, ok := pendingToolCalls[unifiedMessage.ToolCallID]
	if !ok {
		return
	}
	lastAssistantIndex := -1
	for i := len(historyItems) - 1; i >= 0; i-- {
		if historyItems[i].Message.Role == "assistant" {
			lastAssistantIndex = i
			break
		}
	}
	if lastAssistantIndex < 0 || len(historyItems[lastAssistantIndex].ToolCallStates) == 0 {
		return
	}
	states := historyItems[lastAssistantIndex].ToolCallStates
	for i := range states {
		if states[i].ToolCallID != unifiedMessage.ToolCallID {
			continue
		}
		content, _ := unifiedMessage.Content.(string)
		states[i].Output = []core.ContextItem{{
			Content:     content,
			Name:        "Tool Result: " + toolCall.Function.Name,
			Description: "Tool execution result",
		}}
		return
	}
}

// ConvertToUnifiedHistory 把 OpenAI 消息数组转换为 ChatHistoryItem 数组；
// 工具结果不会单独成条，而是挂到上一条 assistant 的工具状态里。
func ConvertToUnifiedHistory(messages []ChatCompletionMessageParam) ([]core.ChatHistoryItem, error) {
	historyItems := make([]core.ChatHistoryItem, 0, len(messages))
	pendingToolCalls := map[string]core.ToolCall{}

	for _, message := range messages {
		unifiedMessage, err := ConvertToUnifiedMessage(message)
		if err != nil {
			return nil, err
		}

		if unifiedMessage.Role == "assistant" && len(unifiedMessage.ToolCalls) > 0 {
			toolCallStates := make([]core.ToolCallState, 0, len(unifiedMessage.ToolCalls))
			for _, tc := range unifiedMessage.ToolCalls {
				function := core.ToolCallFunction{}
				if tc.Function != nil {
					function = core.ToolCallFunction{Name: tc.Function.Name, Arguments: tc.Function.Arguments}
				}
				toolCall := core.ToolCall{ID: tc.ID, Type: "function", Function: function}
				pendingToolCalls[toolCall.ID] = toolCall
				toolCallStates = append(toolCallStates, core.ToolCallState{
					ToolCallID: toolCall.ID,
					ToolCall:   toolCall,
					Status:     "done",
					ParsedArgs: tryParseJSON(toolCall.Function.Arguments),
				})
			}
			historyItems = append(historyItems, CreateHistoryItem(unifiedMessage, []core.ContextItemWithID{}, toolCallStates))
		} else if unifiedMessage.Role == "tool" {
			handleToolResult(unifiedMessage, pendingToolCalls, historyItems)
		} else {
			historyItems = append(historyItems, CreateHistoryItem(unifiedMessage, []core.ContextItemWithID{}))
		}
	}
	return historyItems, nil
}

// ConvertFromUnifiedHistory 把 ChatHistoryItem 数组转回 OpenAI 消息数组：
// 用户消息的 contextItems 展开为 `<context>` 前缀，工具状态转为 tool 消息。
func ConvertFromUnifiedHistory(historyItems []core.ChatHistoryItem, opts ...*ConvertOptions) ([]ChatCompletionMessageParam, error) {
	var convertOpts *ConvertOptions
	if len(opts) > 0 {
		convertOpts = opts[0]
	}
	messages := make([]ChatCompletionMessageParam, 0, len(historyItems))
	for _, item := range historyItems {
		baseMessage, err := ConvertFromUnifiedMessage(item.Message, convertOpts)
		if err != nil {
			return nil, err
		}

		if item.Message.Role == "user" && len(item.ContextItems) > 0 {
			var contextContent strings.Builder
			for _, contextItem := range item.ContextItems {
				contextContent.WriteString(fmt.Sprintf("<context name=\"%s\">\n%s\n</context>\n\n", contextItem.Name, contextItem.Content))
			}
			if contentText, ok := baseMessage.Content.(string); ok {
				baseMessage.Content = contextContent.String() + contentText
			}
		}

		messages = append(messages, baseMessage)

		for _, toolState := range item.ToolCallStates {
			if len(toolState.Output) > 0 {
				contents := make([]string, len(toolState.Output))
				for i, output := range toolState.Output {
					contents[i] = output.Content
				}
				messages = append(messages, ChatCompletionMessageParam{
					Role:       "tool",
					Content:    strings.Join(contents, "\n"),
					ToolCallID: toolState.ToolCallID,
				})
			} else {
				messages = append(messages, ChatCompletionMessageParam{
					Role:       "tool",
					Content:    "Tool cancelled",
					ToolCallID: toolState.ToolCallID,
				})
			}
		}
	}
	return messages, nil
}

// ConvertFromUnifiedHistoryWithSystemMessage 在历史消息前面注入一条 system 消息。
func ConvertFromUnifiedHistoryWithSystemMessage(historyItems []core.ChatHistoryItem, systemMessage string) ([]ChatCompletionMessageParam, error) {
	converted, err := ConvertFromUnifiedHistory(historyItems)
	if err != nil {
		return nil, err
	}
	messages := make([]ChatCompletionMessageParam, 0, len(converted)+1)
	messages = append(messages, ChatCompletionMessageParam{Role: "system", Content: systemMessage})
	messages = append(messages, converted...)
	return messages, nil
}

// ToolCallInfo 是一条历史里的工具调用摘要。
type ToolCallInfo struct {
	HasToolCalls bool
	ToolCalls    []core.ToolCall
	ToolStates   []core.ToolCallState
}

// ExtractToolCallInfo 提取历史条目里的工具调用与状态。
func ExtractToolCallInfo(historyItem core.ChatHistoryItem) ToolCallInfo {
	hasToolCalls := len(historyItem.ToolCallStates) > 0
	var toolCalls []core.ToolCall
	for _, state := range historyItem.ToolCallStates {
		toolCalls = append(toolCalls, state.ToolCall)
	}
	return ToolCallInfo{
		HasToolCalls: hasToolCalls,
		ToolCalls:    toolCalls,
		ToolStates:   historyItem.ToolCallStates,
	}
}

func tryParseJSON(raw string) any {
	var parsed any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil {
		return raw
	}
	return parsed
}
