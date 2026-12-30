// 文件用途：core ChatMessage/CompletionOptions 与 OpenAI Chat Completions / Responses API 线协议之间的类型转换。
// 来源：core/llm/openaiTypeConverters.ts
package llm

import (
	"encoding/json"
	"log"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ProviderFlags 是各 provider 在转换时使用的开关（对应 TS 的 providerFlags）。
type ProviderFlags struct {
	IncludeReasoningField        bool
	IncludeReasoningDetailsField bool
	IncludeReasoningContentField bool
	IncludeReasoningEffortField  bool
	InlineImages                 bool
}

// 附件内联读取钩子（供测试替换；正式路径由 attachments 包接管）。
// shortcut: attachments/materialize（batch 08）未落盘，这里内联最小实现。
var attachmentReadAsDataURL func(ref core.AttachmentRef) string

const readToolInlineImageLimitBytes = 3 * 1024 * 1024

func attachmentDisplayName(ref core.AttachmentRef) string {
	if ref.Name != "" {
		return ref.Name
	}
	if ref.Path != "" {
		parts := strings.FieldsFunc(ref.Path, func(r rune) bool { return r == '/' || r == '\\' })
		if len(parts) > 0 {
			return parts[len(parts)-1]
		}
	}
	if ref.Ref != "" {
		return ref.Ref
	}
	return "attachment"
}

func materializeAttachmentPart(part core.MessagePart, inlineImages bool) core.MessagePart {
	if part.Type != "attachment" || part.Attachment == nil {
		return part
	}
	ref := *part.Attachment
	if ref.Kind == "image" {
		shouldInline := inlineImages || ref.Size > readToolInlineImageLimitBytes
		if shouldInline {
			dataURL := ""
			if attachmentReadAsDataURL != nil {
				dataURL = attachmentReadAsDataURL(ref)
			}
			if dataURL == "" {
				return core.MessagePart{Type: "text", Text: "[Image attachment unavailable: " + attachmentDisplayName(ref) + "]"}
			}
			return core.MessagePart{Type: "imageUrl", ImageURL: &core.ImageURLPart{URL: dataURL}}
		}
		if ref.Path == "" {
			return core.MessagePart{Type: "text", Text: "[Image attachment unavailable: " + attachmentDisplayName(ref) + "]"}
		}
		return core.MessagePart{Type: "text", Text: "[Image: " + ref.Path + "]"}
	}
	if ref.Path == "" {
		return core.MessagePart{Type: "text", Text: "[File attachment unavailable: " + attachmentDisplayName(ref) + "]"}
	}
	return core.MessagePart{Type: "text", Text: "[File: " + ref.Path + "]"}
}

func materializeMessageParts(messages []core.ChatMessage, inlineImages bool) []core.ChatMessage {
	needs := false
	for _, message := range messages {
		if parts, ok := messageParts(message.Content); ok {
			for _, part := range parts {
				if part.Type == "attachment" {
					needs = true
					break
				}
			}
		}
		if needs {
			break
		}
	}
	if !needs {
		return messages
	}
	out := make([]core.ChatMessage, len(messages))
	for i, message := range messages {
		parts, ok := messageParts(message.Content)
		if !ok {
			out[i] = message
			continue
		}
		converted := make([]core.MessagePart, len(parts))
		for j, part := range parts {
			converted[j] = materializeAttachmentPart(part, inlineImages)
		}
		message.Content = converted
		out[i] = message
	}
	return out
}

func appendReasoningFieldsIfSupported(msg map[string]any, options core.CompletionOptions, prevMessage *core.ChatMessage, flags *ProviderFlags) {
	if flags == nil {
		return
	}
	includeReasoning := flags.IncludeReasoningField
	includeReasoningDetails := flags.IncludeReasoningDetailsField
	includeReasoningContent := flags.IncludeReasoningContentField
	if !includeReasoning && !includeReasoningDetails && !includeReasoningContent {
		return
	}

	hasThinkingContent := prevMessage != nil && prevMessage.Role == "thinking"

	// DeepSeek Reasoner 要求每条 assistant 消息都带 reasoning_content，缺失会 400。
	if includeReasoningContent {
		if hasThinkingContent {
			msg["reasoning_content"] = util.StripImages(prevMessage.Content)
		} else {
			msg["reasoning_content"] = ""
		}
	}

	if !hasThinkingContent {
		return
	}

	var reasoningDetailsValue any
	if len(prevMessage.ReasoningDetails) > 0 {
		reasoningDetailsValue = prevMessage.ReasoningDetails
	} else if prevMessage.Signature != "" {
		reasoningDetailsValue = []map[string]any{{"signature": prevMessage.Signature}}
	}

	// Claude 要求带签名的 reasoning_details；缺少签名时两个字段都不发。
	if includeReasoningDetails && strings.Contains(options.Model, "claude") {
		hasSignature := false
		if details, ok := reasoningDetailsValue.([]map[string]any); ok {
			for _, d := range details {
				if d != nil && d["signature"] != nil && d["signature"] != "" {
					hasSignature = true
					break
				}
			}
		}
		if !hasSignature {
			log.Printf("Omitting reasoning fields for Claude: no signature present in reasoning_details")
			return
		}
	}

	if includeReasoningDetails && reasoningDetailsValue != nil {
		msg["reasoning_details"] = reasoningDetailsValue
	}
	if includeReasoning {
		msg["reasoning"] = util.StripImages(prevMessage.Content)
	}
}

// ToChatMessage 把一条 core.ChatMessage 转成 OpenAI chat 请求消息；thinking 返回 nil。
func ToChatMessage(message core.ChatMessage, options core.CompletionOptions, prevMessage *core.ChatMessage, flags *ProviderFlags) map[string]any {
	inlineImages := flags != nil && flags.InlineImages
	message = materializeMessageParts([]core.ChatMessage{message}, inlineImages)[0]

	switch message.Role {
	case "tool":
		return map[string]any{
			"role":         "tool",
			"content":      message.Content,
			"tool_call_id": message.ToolCallID,
		}
	case "system":
		return map[string]any{
			"role":    "system",
			"content": message.Content,
		}
	case "thinking":
		return nil
	case "assistant":
		var content any
		if text, ok := message.Content.(string); ok {
			if text == "" {
				content = " "
			} else {
				content = text
			}
		} else {
			parts, _ := messageParts(message.Content)
			textParts := make([]any, 0, len(parts))
			for _, part := range parts {
				if part.Type == "text" {
					textParts = append(textParts, part)
				} else if part.Type == "imageUrl" && part.ImageURL != nil {
					textParts = append(textParts, part)
				}
			}
			content = textParts
		}
		msg := map[string]any{"role": "assistant", "content": content}
		if message.ToolCalls != nil {
			toolCalls := make([]any, 0, len(message.ToolCalls))
			for _, toolCall := range message.ToolCalls {
				name := ""
				arguments := "{}"
				if toolCall.Function != nil {
					name = toolCall.Function.Name
					if toolCall.Function.Arguments != "" {
						arguments = toolCall.Function.Arguments
					}
				}
				toolCalls = append(toolCalls, map[string]any{
					"id":   toolCall.ID,
					"type": toolCall.Type,
					"function": map[string]any{
						"name":      name,
						"arguments": arguments,
					},
				})
			}
			msg["tool_calls"] = toolCalls
		}
		appendReasoningFieldsIfSupported(msg, options, prevMessage, flags)
		return msg
	}

	if text, ok := message.Content.(string); ok {
		return map[string]any{"role": "user", "content": text}
	}

	parts, _ := messageParts(message.Content)
	hasNonText := false
	for _, item := range parts {
		if item.Type != "text" {
			hasNonText = true
			break
		}
	}
	if hasNonText {
		converted := make([]any, 0, len(parts))
		for _, part := range parts {
			switch part.Type {
			case "imageUrl":
				url := ""
				if part.ImageURL != nil {
					url = part.ImageURL.URL
				}
				converted = append(converted, map[string]any{
					"type": "image_url",
					"image_url": map[string]any{
						"url":    url,
						"detail": "auto",
					},
				})
			case "audio":
				data, format := "", ""
				if part.Audio != nil {
					data, format = part.Audio.Data, part.Audio.Format
				}
				converted = append(converted, map[string]any{
					"type": "input_audio",
					"input_audio": map[string]any{
						"data":   data,
						"format": format,
					},
				})
			case "attachment":
				kind := "File"
				path := ""
				if part.Attachment != nil {
					if part.Attachment.Kind == "image" {
						kind = "Image"
					}
					path = part.Attachment.Path
					if path == "" {
						path = part.Attachment.Name
					}
					if path == "" {
						path = part.Attachment.Ref
					}
				}
				if path == "" {
					path = "attachment"
				}
				converted = append(converted, map[string]any{
					"type": "text",
					"text": "[" + kind + ": " + path + "]",
				})
			default:
				converted = append(converted, part)
			}
		}
		return map[string]any{"role": "user", "content": converted}
	}

	var b strings.Builder
	for _, item := range parts {
		b.WriteString(item.Text)
	}
	text := b.String()
	if text == "" {
		text = " "
	}
	return map[string]any{"role": "user", "content": text}
}

// ToOpenAIResponseFormat 把配置里的 responseFormat 映射为 OpenAI response_format。
func ToOpenAIResponseFormat(responseFormat any) map[string]any {
	if responseFormat == nil {
		return nil
	}
	if s, ok := responseFormat.(string); ok {
		if s == "" {
			return nil
		}
		if s == "json" {
			return map[string]any{"type": "json_object"}
		}
	}
	return map[string]any{
		"type": "json_schema",
		"json_schema": map[string]any{
			"name":   "response",
			"strict": true,
			"schema": responseFormat,
		},
	}
}

// ChatCompletionBody 是 ToChatBody 产出的 Chat Completions 请求体（保留 reasoning_details 等扩展字段）。
type ChatCompletionBody struct {
	Messages         []any            `json:"messages"`
	Model            string           `json:"model"`
	MaxTokens        *int             `json:"max_tokens,omitempty"`
	Temperature      *float64         `json:"temperature,omitempty"`
	TopP             *float64         `json:"top_p,omitempty"`
	FrequencyPenalty *float64         `json:"frequency_penalty,omitempty"`
	PresencePenalty  *float64         `json:"presence_penalty,omitempty"`
	Stream           bool             `json:"stream"`
	Stop             []string         `json:"stop,omitempty"`
	Prediction       any              `json:"prediction,omitempty"`
	ToolChoice       any              `json:"tool_choice,omitempty"`
	ReasoningEffort  string           `json:"reasoning_effort,omitempty"`
	ResponseFormat   map[string]any   `json:"response_format,omitempty"`
	Tools            []map[string]any `json:"tools,omitempty"`
}

// ToChatBody 把消息与补全选项转换成 Chat Completions 请求体。
func ToChatBody(messages []core.ChatMessage, options core.CompletionOptions, flags *ProviderFlags) ChatCompletionBody {
	chatMessages := make([]any, 0, len(messages))
	for index, message := range messages {
		var prev *core.ChatMessage
		if index > 0 {
			prev = &messages[index-1]
		}
		if converted := ToChatMessage(message, options, prev, flags); converted != nil {
			chatMessages = append(chatMessages, converted)
		}
	}

	stream := true
	if options.Stream != nil {
		stream = *options.Stream
	}

	params := ChatCompletionBody{
		Messages:         chatMessages,
		Model:            options.Model,
		MaxTokens:        options.MaxTokens,
		Temperature:      options.Temperature,
		TopP:             options.TopP,
		FrequencyPenalty: options.FrequencyPenalty,
		PresencePenalty:  options.PresencePenalty,
		Stream:           stream,
		Stop:             options.Stop,
		Prediction:       options.Prediction,
	}
	if options.ToolChoice != nil {
		params.ToolChoice = map[string]any{
			"type":     options.ToolChoice.Type,
			"function": map[string]any{"name": options.ToolChoice.Function.Name},
		}
	}

	if options.ReasoningEffort != "" && flags != nil && flags.IncludeReasoningEffortField {
		params.ReasoningEffort = options.ReasoningEffort
	}

	if responseFormat := ToOpenAIResponseFormat(options.ResponseFormat); responseFormat != nil {
		params.ResponseFormat = responseFormat
	}

	if len(options.Tools) > 0 {
		tools := make([]map[string]any, 0, len(options.Tools))
		for _, tool := range options.Tools {
			if tool.Type != "" && tool.Type != "function" {
				continue
			}
			fn := map[string]any{
				"name":        tool.Function.Name,
				"description": tool.Function.Description,
				"parameters":  tool.Function.Parameters,
			}
			if tool.Function.Strict != nil {
				fn["strict"] = *tool.Function.Strict
			}
			tools = append(tools, map[string]any{
				"type":     tool.Type,
				"function": fn,
			})
		}
		params.Tools = tools
	}

	return params
}

// ToCompleteBody 构造文本补全请求体。
func ToCompleteBody(prompt string, options core.CompletionOptions) apis.CompletionCreateParams {
	stream := true
	if options.Stream != nil {
		stream = *options.Stream
	}
	return apis.CompletionCreateParams{
		Prompt:           prompt,
		Model:            options.Model,
		MaxTokens:        options.MaxTokens,
		Temperature:      options.Temperature,
		TopP:             options.TopP,
		FrequencyPenalty: options.FrequencyPenalty,
		PresencePenalty:  options.PresencePenalty,
		Stream:           stream,
		Stop:             options.Stop,
	}
}

// ToFimBody 构造 FIM 流式请求体。
func ToFimBody(prefix, suffix string, options core.CompletionOptions) apis.FimCreateParamsStreaming {
	base := ToCompleteBody(prefix, options)
	base.Stream = true
	return apis.FimCreateParamsStreaming{
		CompletionCreateParams: base,
		Suffix:                 suffix,
	}
}

// FromChatResponse 把非流式 chat 响应转换成 ChatMessage 列表（thinking + assistant）。
func FromChatResponse(response apis.ChatCompletion) []core.ChatMessage {
	messages := make([]core.ChatMessage, 0, 2)
	if len(response.Choices) == 0 {
		messages = append(messages, core.ChatMessage{Role: "assistant", Content: ""})
		return messages
	}
	message := response.Choices[0].Message

	reasoningContent := ""
	if message.ReasoningContent != nil {
		reasoningContent = *message.ReasoningContent
	}
	if reasoningContent != "" {
		messages = append(messages, core.ChatMessage{
			Role:    "thinking",
			Content: reasoningContent,
		})
	}

	if len(message.ToolCalls) > 0 {
		toolCalls := make([]core.ToolCallDelta, 0, len(message.ToolCalls))
		for _, tc := range message.ToolCalls {
			if tc.Type != "" && tc.Type != "function" {
				continue
			}
			toolCalls = append(toolCalls, core.ToolCallDelta{
				ID:   tc.ID,
				Type: "function",
				Function: &core.ToolCallFunction{
					Name:      tc.Function.Name,
					Arguments: tc.Function.Arguments,
				},
			})
		}
		messages = append(messages, core.ChatMessage{
			Role:      "assistant",
			Content:   "",
			ToolCalls: toolCalls,
		})
	} else {
		content := ""
		if message.Content != nil {
			content = *message.Content
		}
		messages = append(messages, core.ChatMessage{Role: "assistant", Content: content})
	}

	return messages
}

// FromChatCompletionChunk 把 chat 流式增量块转换成 ChatMessage；无有效增量时返回 nil。
func FromChatCompletionChunk(chunk apis.ChatCompletionChunk) *core.ChatMessage {
	if len(chunk.Choices) == 0 {
		return nil
	}
	delta := chunk.Choices[0].Delta

	if delta.Content != nil && *delta.Content != "" {
		return &core.ChatMessage{Role: "assistant", Content: *delta.Content}
	}
	if len(delta.ToolCalls) > 0 {
		toolCalls := make([]core.ToolCallDelta, 0, len(delta.ToolCalls))
		for _, toolCall := range delta.ToolCalls {
			if toolCall.Type != "" && toolCall.Type != "function" {
				continue
			}
			toolCalls = append(toolCalls, core.ToolCallDelta{
				ID:   toolCall.ID,
				Type: "function",
				Function: &core.ToolCallFunction{
					Name:      toolCall.Function.Name,
					Arguments: toolCall.Function.Arguments,
				},
				Index: toolCall.Index,
			})
		}
		if len(toolCalls) > 0 {
			return &core.ChatMessage{Role: "assistant", Content: "", ToolCalls: toolCalls}
		}
	}
	if delta.ReasoningContent != nil && *delta.ReasoningContent != "" {
		return &core.ChatMessage{Role: "thinking", Content: *delta.ReasoningContent}
	}
	return nil
}

func mapString(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key].(string); ok {
		return v
	}
	return ""
}

func mapObject(m map[string]any, key string) map[string]any {
	if m == nil {
		return nil
	}
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return nil
}

func mapSlice(m map[string]any, key string) []any {
	if m == nil {
		return nil
	}
	switch v := m[key].(type) {
	case []any:
		return v
	case []map[string]any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = item
		}
		return out
	default:
		return nil
	}
}

func handleTextDeltaEvent(e map[string]any) *core.ChatMessage {
	if delta := mapString(e, "delta"); delta != "" {
		return &core.ChatMessage{Role: "assistant", Content: delta}
	}
	return nil
}

func handleFunctionCallArgsDelta(e map[string]any) *core.ChatMessage {
	item := mapObject(e, "item")
	name := ""
	if item != nil {
		name = mapString(item, "name")
	}
	var argDelta string
	if deltaStr, ok := e["delta"].(string); ok {
		argDelta = deltaStr
	} else if deltaObj, ok := e["delta"].(map[string]any); ok {
		argDelta = mapString(deltaObj, "arguments")
	} else {
		argDelta = mapString(e, "arguments")
	}
	if argDelta == "" {
		return nil
	}
	callID := ""
	if item != nil {
		callID = mapString(item, "call_id")
		if callID == "" {
			callID = mapString(item, "id")
		}
	}
	toolCalls := []core.ToolCallDelta{{
		ID:       callID,
		Type:     "function",
		Function: &core.ToolCallFunction{Name: name, Arguments: argDelta},
	}}
	return &core.ChatMessage{Role: "assistant", Content: "", ToolCalls: toolCalls}
}

func handleOutputItemAdded(e map[string]any) *core.ChatMessage {
	item := mapObject(e, "item")
	if item == nil {
		return nil
	}
	switch mapString(item, "type") {
	case "reasoning":
		details := make([]map[string]any, 0)
		id := mapString(item, "id")
		if id != "" {
			details = append(details, map[string]any{"type": "reasoning_id", "id": id})
		}
		encrypted := mapString(item, "encrypted_content")
		if encrypted != "" {
			details = append(details, map[string]any{"type": "encrypted_content", "encrypted_content": encrypted})
		}
		for _, part := range mapSlice(item, "summary") {
			partMap, _ := part.(map[string]any)
			if mapString(partMap, "type") == "summary_text" {
				if text, ok := partMap["text"].(string); ok {
					details = append(details, map[string]any{"type": "summary_text", "text": text})
				}
			}
		}
		metadata := map[string]any{"reasoningId": id}
		if encrypted != "" {
			metadata["encrypted_content"] = encrypted
		}
		return &core.ChatMessage{
			Role:             "thinking",
			Content:          "",
			ReasoningDetails: details,
			Metadata:         metadata,
		}
	case "message":
		return &core.ChatMessage{
			Role:     "assistant",
			Content:  "",
			Metadata: map[string]any{"responsesOutputItemId": mapString(item, "id")},
		}
	case "function_call":
		toolCalls := make([]core.ToolCallDelta, 0, 1)
		if name := mapString(item, "name"); name != "" {
			callID := mapString(item, "call_id")
			if callID == "" {
				callID = mapString(item, "id")
			}
			toolCalls = append(toolCalls, core.ToolCallDelta{
				ID:       callID,
				Type:     "function",
				Function: &core.ToolCallFunction{Name: name, Arguments: mapString(item, "arguments")},
			})
		}
		return &core.ChatMessage{
			Role:      "assistant",
			Content:   "",
			ToolCalls: toolCalls,
			Metadata:  map[string]any{"responsesOutputItemId": mapString(item, "id")},
		}
	}
	return nil
}

func handleOutputItemDone(e map[string]any) *core.ChatMessage {
	item := mapObject(e, "item")
	if item == nil {
		return nil
	}
	encrypted := mapString(item, "encrypted_content")
	if mapString(item, "type") != "reasoning" || encrypted == "" {
		return nil
	}
	id := mapString(item, "id")
	details := make([]map[string]any, 0, 2)
	if id != "" {
		details = append(details, map[string]any{"type": "reasoning_id", "id": id})
	}
	details = append(details, map[string]any{"type": "encrypted_content", "encrypted_content": encrypted})
	return &core.ChatMessage{
		Role:             "thinking",
		Content:          "",
		ReasoningDetails: details,
		Metadata: map[string]any{
			"reasoningId":       id,
			"encrypted_content": encrypted,
		},
	}
}

func handleReasoningDelta(e map[string]any, detailType, valueKey string) *core.ChatMessage {
	value := mapString(e, valueKey)
	details := []map[string]any{{"type": detailType, "text": value}}
	if itemID := mapString(e, "item_id"); itemID != "" {
		details = append(details, map[string]any{"type": "reasoning_id", "id": itemID})
	}
	return &core.ChatMessage{
		Role:             "thinking",
		Content:          value,
		ReasoningDetails: details,
	}
}

func handleReasoningDone(e map[string]any, detailType, valueKey string) *core.ChatMessage {
	value := mapString(e, valueKey)
	details := make([]map[string]any, 0, 2)
	if value != "" {
		details = append(details, map[string]any{"type": detailType, "text": value})
	}
	if itemID := mapString(e, "item_id"); itemID != "" {
		details = append(details, map[string]any{"type": "reasoning_id", "id": itemID})
	}
	return &core.ChatMessage{
		Role:             "thinking",
		Content:          value,
		ReasoningDetails: details,
	}
}

func handleResponsesStreamEvent(e map[string]any) any {
	switch mapString(e, "type") {
	case "response.output_text.delta":
		return handleTextDeltaEvent(e)
	case "response.output_text.done":
		return nil
	case "response.function_call_arguments.delta":
		return handleFunctionCallArgsDelta(e)
	case "response.function_call_arguments.done":
		return nil
	case "response.output_item.added":
		return handleOutputItemAdded(e)
	case "response.output_item.done":
		return handleOutputItemDone(e)
	case "response.reasoning_summary_text.delta":
		return handleReasoningDelta(e, "summary_text", "delta")
	case "response.reasoning_summary_text.done":
		return handleReasoningDone(e, "summary_text", "text")
	case "response.reasoning_text.delta":
		return handleReasoningDelta(e, "reasoning_text", "delta")
	case "response.reasoning_text.done":
		return handleReasoningDone(e, "reasoning_text", "text")
	}
	return nil
}

func handleResponsesFinal(resp map[string]any) any {
	output := mapSlice(resp, "output")
	if len(output) > 0 {
		result := make([]core.ChatMessage, 0, len(output))
		for _, raw := range output {
			item, ok := raw.(map[string]any)
			if !ok || item == nil {
				continue
			}
			switch mapString(item, "type") {
			case "reasoning":
				details := make([]map[string]any, 0)
				id := mapString(item, "id")
				if id != "" {
					details = append(details, map[string]any{"type": "reasoning_id", "id": id})
				}
				for _, s := range mapSlice(item, "summary") {
					sMap, _ := s.(map[string]any)
					if mapString(sMap, "type") == "summary_text" {
						if text, ok := sMap["text"].(string); ok {
							details = append(details, map[string]any{"type": "summary_text", "text": text})
						}
					}
				}
				for _, c := range mapSlice(item, "content") {
					cMap, _ := c.(map[string]any)
					if mapString(cMap, "type") == "reasoning_text" {
						if text, ok := cMap["text"].(string); ok {
							details = append(details, map[string]any{"type": "reasoning_text", "text": text})
						}
					}
				}
				encrypted := mapString(item, "encrypted_content")
				if encrypted != "" {
					details = append(details, map[string]any{"type": "encrypted_content", "encrypted_content": encrypted})
				}
				metadata := map[string]any{"reasoningId": id}
				if encrypted != "" {
					metadata["encrypted_content"] = encrypted
				}
				result = append(result, core.ChatMessage{
					Role:             "thinking",
					Content:          "",
					ReasoningDetails: details,
					Metadata:         metadata,
				})
			case "message":
				text := ""
				if contentSlice := mapSlice(item, "content"); len(contentSlice) > 0 {
					var b strings.Builder
					for _, c := range contentSlice {
						if cMap, ok := c.(map[string]any); ok {
							if t, ok := cMap["text"].(string); ok {
								b.WriteString(t)
							}
						}
					}
					text = b.String()
				} else if s, ok := item["content"].(string); ok {
					text = s
				}
				var metadata map[string]any
				if id := mapString(item, "id"); id != "" {
					metadata = map[string]any{"responsesOutputItemId": id}
				}
				result = append(result, core.ChatMessage{Role: "assistant", Content: text, Metadata: metadata})
			case "function_call":
				name := mapString(item, "name")
				args := ""
				if s, ok := item["arguments"].(string); ok {
					args = s
				} else if rawArgs, exists := item["arguments"]; exists && rawArgs != nil {
					data, _ := json.Marshal(rawArgs)
					args = strings.Trim(string(data), `"`)
				}
				callID := mapString(item, "call_id")
				if callID == "" {
					callID = mapString(item, "id")
				}
				var toolCalls []core.ToolCallDelta
				if name != "" {
					toolCalls = []core.ToolCallDelta{{
						ID:       callID,
						Type:     "function",
						Function: &core.ToolCallFunction{Name: name, Arguments: args},
					}}
				} else {
					toolCalls = []core.ToolCallDelta{}
				}
				var metadata map[string]any
				if id := mapString(item, "id"); id != "" {
					metadata = map[string]any{"responsesOutputItemId": id}
				}
				result = append(result, core.ChatMessage{
					Role:      "assistant",
					Content:   "",
					ToolCalls: toolCalls,
					Metadata:  metadata,
				})
			}
		}
		if len(result) > 0 {
			return result
		}
	}

	if outputText := mapString(resp, "output_text"); outputText != "" {
		return &core.ChatMessage{Role: "assistant", Content: outputText}
	}
	return nil
}

// FromResponsesChunk 把 Responses API 的流事件或最终响应转换成 ChatMessage（或消息列表）。
func FromResponsesChunk(event any) any {
	switch e := event.(type) {
	case map[string]any:
		if _, ok := e["type"].(string); ok {
			return handleResponsesStreamEvent(e)
		}
		return handleResponsesFinal(e)
	case *map[string]any:
		if e == nil {
			return nil
		}
		return FromResponsesChunk(*e)
	}
	return nil
}

// MergeReasoningDetails 按 type 合并 reasoning_details 分片（text/signature/summary 拼接，其余覆盖）。
func MergeReasoningDetails(existing, delta []map[string]any) []map[string]any {
	if delta == nil {
		return existing
	}
	if existing == nil {
		return delta
	}
	result := append([]map[string]any{}, existing...)
	for _, deltaItem := range delta {
		if deltaItem == nil {
			continue
		}
		itemType, _ := deltaItem["type"].(string)
		if itemType == "" {
			continue
		}
		existingIndex := -1
		for i, item := range result {
			if item != nil && item["type"] == itemType {
				existingIndex = i
				break
			}
		}
		if existingIndex == -1 {
			copyItem := map[string]any{}
			for k, v := range deltaItem {
				copyItem[k] = v
			}
			result = append(result, copyItem)
			continue
		}
		existingItem := result[existingIndex]
		for key, value := range deltaItem {
			if value == nil {
				continue
			}
			switch key {
			case "text", "signature", "summary":
				prev := ""
				if existingItem[key] != nil {
					prev = toStringValue(existingItem[key])
				}
				existingItem[key] = prev + toStringValue(value)
			case "type":
			default:
				existingItem[key] = value
			}
		}
	}
	return result
}

func toStringValue(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	data, _ := json.Marshal(v)
	return strings.Trim(string(data), `"`)
}

func getTextFromMessageContent(content core.MessageContent) string {
	if text, ok := content.(string); ok {
		return text
	}
	parts, _ := messageParts(content)
	var b strings.Builder
	for _, part := range parts {
		if part.Type == "text" {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

func toResponseInputContentList(parts []core.MessagePart, opts *ResponsesInputOptions) []any {
	inlineImages := opts != nil && opts.InlineImages
	materialized := materializeMessageParts([]core.ChatMessage{{Role: "user", Content: parts}}, inlineImages)[0]
	partList, _ := messageParts(materialized.Content)
	list := make([]any, 0, len(partList))
	for _, part := range partList {
		switch part.Type {
		case "text":
			list = append(list, map[string]any{"type": "input_text", "text": part.Text})
		case "imageUrl":
			url := ""
			if part.ImageURL != nil {
				url = part.ImageURL.URL
			}
			list = append(list, map[string]any{"type": "input_image", "image_url": url, "detail": "auto"})
		case "audio":
			data, format := "", ""
			if part.Audio != nil {
				data, format = part.Audio.Data, part.Audio.Format
			}
			list = append(list, map[string]any{
				"type": "input_audio",
				"input_audio": map[string]any{
					"data":   data,
					"format": format,
				},
			})
		}
	}
	return list
}

func emitFunctionCallsFromToolCalls(toolCalls []core.ToolCallDelta, fcIDs []string, input *[]any) {
	for i := 0; i < len(toolCalls); i++ {
		tc := toolCalls[i]
		fcID := ""
		if i < len(fcIDs) {
			fcID = fcIDs[i]
		}
		name := ""
		args := ""
		hasArgs := false
		if tc.Function != nil {
			name = tc.Function.Name
			if tc.Function.Arguments != "" {
				args = tc.Function.Arguments
				hasArgs = true
			}
		}
		callID := tc.ID
		if name != "" && callID != "" {
			if !hasArgs {
				args = "{}"
			}
			item := map[string]any{
				"type":      "function_call",
				"name":      name,
				"arguments": args,
				"call_id":   callID,
			}
			if fcID != "" {
				item["id"] = fcID
			}
			*input = append(*input, item)
		}
	}
}

func convertThinkingMessageToReasoningItem(msg core.ChatMessage) map[string]any {
	details := msg.ReasoningDetails
	if len(details) == 0 {
		return nil
	}
	id := ""
	summaryText := ""
	encrypted := ""
	reasoningText := ""
	for _, d := range details {
		itemType, _ := d["type"].(string)
		switch itemType {
		case "reasoning_id":
			if v, ok := d["id"].(string); ok && v != "" {
				id = v
			}
		case "encrypted_content":
			if v, ok := d["encrypted_content"].(string); ok && v != "" {
				encrypted = v
			}
		case "summary_text":
			if v, ok := d["text"].(string); ok {
				summaryText += v
			}
		case "reasoning_text":
			if v, ok := d["text"].(string); ok {
				reasoningText += v
			}
		}
	}
	if id == "" {
		if v, ok := msg.Metadata["reasoningId"].(string); ok {
			id = v
		}
	}
	if encrypted == "" {
		if v, ok := msg.Metadata["encrypted_content"].(string); ok && v != "" {
			encrypted = v
		}
	}
	if id == "" {
		return nil
	}
	reasoningItem := map[string]any{
		"id":      id,
		"type":    "reasoning",
		"summary": []any{},
	}
	if summaryText != "" {
		reasoningItem["summary"] = []any{map[string]any{"type": "summary_text", "text": summaryText}}
	}
	if reasoningText != "" {
		reasoningItem["content"] = []any{map[string]any{"type": "reasoning_text", "text": reasoningText}}
	}
	if encrypted != "" {
		reasoningItem["encrypted_content"] = encrypted
	}
	return reasoningItem
}

// IsItemType 判断 Responses 输入项是否为指定 type。
func IsItemType(item any, itemType string) bool {
	m, ok := item.(map[string]any)
	if !ok || m == nil {
		return false
	}
	got, ok := m["type"].(string)
	return ok && got == itemType
}

func isValidResponsesSuccessor(item any) bool {
	if item == nil {
		return false
	}
	m, ok := item.(map[string]any)
	if !ok || m == nil {
		return false
	}
	if IsItemType(m, "function_call") {
		return true
	}
	if t, ok := m["type"].(string); ok && t == "message" {
		return true
	}
	if role, ok := m["role"].(string); ok && role == "assistant" {
		return true
	}
	return false
}

func sanitizeResponsesInput(input []any) []any {
	skipIndices := map[int]bool{}
	stripIDIndices := map[int]bool{}

	for i := 0; i < len(input); i++ {
		if !IsItemType(input[i], "reasoning") {
			continue
		}
		reasoning, _ := input[i].(map[string]any)
		encrypted := mapString(reasoning, "encrypted_content")
		if encrypted == "" {
			skipIndices[i] = true
			for j := i + 1; j < len(input); j++ {
				if IsItemType(input[j], "function_call") {
					stripIDIndices[j] = true
				} else if m, ok := input[j].(map[string]any); ok && mapString(m, "type") == "message" {
					stripIDIndices[j] = true
				} else {
					break
				}
			}
			continue
		}
		if i+1 >= len(input) || !isValidResponsesSuccessor(input[i+1]) {
			skipIndices[i] = true
		}
	}

	result := make([]any, 0, len(input))
	for i := 0; i < len(input); i++ {
		if skipIndices[i] {
			continue
		}
		if stripIDIndices[i] {
			if m, ok := input[i].(map[string]any); ok {
				rest := map[string]any{}
				for k, v := range m {
					if k != "id" {
						rest[k] = v
					}
				}
				result = append(result, rest)
			} else {
				result = append(result, input[i])
			}
		} else {
			result = append(result, input[i])
		}
	}

	validCallIDs := map[string]bool{}
	for _, item := range result {
		if IsItemType(item, "function_call") {
			m, _ := item.(map[string]any)
			validCallIDs[mapString(m, "call_id")] = true
		}
	}
	filtered := make([]any, 0, len(result))
	for _, item := range result {
		if IsItemType(item, "function_call_output") {
			m, _ := item.(map[string]any)
			if !validCallIDs[mapString(m, "call_id")] {
				continue
			}
		}
		filtered = append(filtered, item)
	}
	return filtered
}

// ResponsesInputOptions 是 ToResponsesInput 的选项。
type ResponsesInputOptions struct {
	InlineImages bool
}

// ToResponsesInput 把 ChatMessage 列表转换成 OpenAI Responses API 的 input 数组。
func ToResponsesInput(messages []core.ChatMessage, opts *ResponsesInputOptions) []any {
	input := make([]any, 0, len(messages))

	pushMessage := func(role string, content any) {
		normalizedRole := role
		if role == "system" {
			normalizedRole = "developer"
		}
		input = append(input, map[string]any{
			"role":    normalizedRole,
			"content": content,
			"type":    "message",
		})
	}

	for _, msg := range messages {
		switch msg.Role {
		case "system":
			text := getTextFromMessageContent(msg.Content)
			pushMessage("developer", text)
		case "user":
			if text, ok := msg.Content.(string); ok {
				pushMessage("user", text)
			} else if parts, ok := messageParts(msg.Content); ok {
				converted := toResponseInputContentList(parts, opts)
				if len(converted) > 0 {
					pushMessage("user", converted)
				} else {
					pushMessage("user", "")
				}
			}
		case "assistant":
			text := getTextFromMessageContent(msg.Content)
			toolCalls := msg.ToolCalls

			var allRespIDs []string
			if ids, ok := msg.Metadata["responsesOutputItemIds"].([]any); ok {
				for _, id := range ids {
					if s, ok := id.(string); ok {
						allRespIDs = append(allRespIDs, s)
					}
				}
			} else if ids, ok := msg.Metadata["responsesOutputItemIds"].([]string); ok {
				allRespIDs = ids
			}
			respID, _ := msg.Metadata["responsesOutputItemId"].(string)

			fcIDs := make([]string, 0, len(allRespIDs))
			for _, id := range allRespIDs {
				if strings.HasPrefix(id, "fc_") {
					fcIDs = append(fcIDs, id)
				}
			}
			if len(fcIDs) == 0 && strings.HasPrefix(respID, "fc_") {
				fcIDs = append(fcIDs, respID)
			}
			msgID := ""
			for _, id := range allRespIDs {
				if strings.HasPrefix(id, "msg_") {
					msgID = id
					break
				}
			}
			if msgID == "" && strings.HasPrefix(respID, "msg_") {
				msgID = respID
			}

			if len(toolCalls) > 0 {
				emitFunctionCallsFromToolCalls(toolCalls, fcIDs, &input)
				if strings.TrimSpace(text) != "" {
					if msgID != "" {
						input = append(input, map[string]any{
							"id":     msgID,
							"role":   "assistant",
							"type":   "message",
							"status": "completed",
							"content": []any{
								map[string]any{"type": "output_text", "text": text, "annotations": []any{}},
							},
						})
					} else {
						pushMessage("assistant", text)
					}
				}
			} else if msgID != "" {
				input = append(input, map[string]any{
					"id":     msgID,
					"role":   "assistant",
					"type":   "message",
					"status": "completed",
					"content": []any{
						map[string]any{"type": "output_text", "text": text, "annotations": []any{}},
					},
				})
			} else {
				pushMessage("assistant", text)
			}
		case "tool":
			callID := msg.ToolCallID
			var output string
			if text, ok := msg.Content.(string); ok {
				output = text
			} else {
				data, _ := json.Marshal(msg.Content)
				output = string(data)
			}
			input = append(input, map[string]any{
				"type":    "function_call_output",
				"call_id": callID,
				"output":  output,
			})
		case "thinking":
			if reasoningItem := convertThinkingMessageToReasoningItem(msg); reasoningItem != nil {
				input = append(input, reasoningItem)
			}
		}
	}

	return sanitizeResponsesInput(input)
}

// LlmApiRequestType 是经 OpenAI 适配器的请求路径类型。
type LlmApiRequestType = string

const (
	LlmApiRequestChat           LlmApiRequestType = "chat"
	LlmApiRequestStreamChat     LlmApiRequestType = "streamChat"
	LlmApiRequestComplete       LlmApiRequestType = "complete"
	LlmApiRequestStreamComplete LlmApiRequestType = "streamComplete"
	LlmApiRequestStreamFim      LlmApiRequestType = "streamFim"
	LlmApiRequestEmbed          LlmApiRequestType = "embed"
	LlmApiRequestRerank         LlmApiRequestType = "rerank"
	LlmApiRequestList           LlmApiRequestType = "list"
)
