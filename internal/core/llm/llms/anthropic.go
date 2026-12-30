// 文件用途：Anthropic（Claude）provider：工具/消息转换、SSE 流式解析与非流式回复。
// 来源：core/llm/llms/Anthropic.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/fetch"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// Anthropic 是 Anthropic provider。
type Anthropic struct {
	llm.BaseLLM
}

// NewAnthropic 按默认参数创建 Anthropic provider。
func NewAnthropic(options llm.LLMOptions) *Anthropic {
	if options.Model == "" {
		options.Model = "claude-sonnet-4-6"
	}
	if options.CompletionOptions == nil {
		maxTokens := 8192
		options.CompletionOptions = &core.CompletionOptions{
			BaseCompletionOptions: core.BaseCompletionOptions{MaxTokens: &maxTokens},
		}
	}
	if options.APIBase == "" {
		options.APIBase = "https://api.anthropic.com/v1/"
	}
	a := &Anthropic{BaseLLM: llm.NewBaseLLM("anthropic", options)}
	a.StreamChatHook = a.streamChat
	a.StreamCompleteHook = a.streamComplete
	return a
}

func (a *Anthropic) convertToolToAnthropicTool(tool core.Tool) map[string]any {
	var schema any
	if tool.Function.Parameters != nil {
		schema = tool.Function.Parameters
	} else {
		schema = map[string]any{"type": "object"}
	}
	return map[string]any{
		"name":         tool.Function.Name,
		"description":  tool.Function.Description,
		"input_schema": schema,
	}
}

// supportsContextManagement 仅官方 Anthropic 端点支持 context_management。
func (a *Anthropic) supportsContextManagement(options core.CompletionOptions) bool {
	if options.ContextManagement == nil || !*options.ContextManagement || a.APIBase == "" {
		return false
	}
	parsed, err := url.Parse(a.APIBase)
	if err != nil {
		return false
	}
	return parsed.Host == "api.anthropic.com"
}

// ConvertArgs 把补全参数转成 Anthropic messages 请求参数（不含 messages）。
func (a *Anthropic) ConvertArgs(options core.CompletionOptions) map[string]any {
	out := map[string]any{
		"max_tokens": 2048,
		"model":      options.Model,
		"stream":     true,
	}
	// TS 侧 undefined 字段会被 JSON.stringify 丢弃；Go map 里的 nil 会变成 null，需显式跳过。
	if options.TopK != nil {
		out["top_k"] = *options.TopK
	}
	if options.TopP != nil {
		out["top_p"] = *options.TopP
	}
	if options.Temperature != nil {
		out["temperature"] = *options.Temperature
	}
	if options.MaxTokens != nil {
		out["max_tokens"] = *options.MaxTokens
	}
	if options.Stop != nil {
		stop := make([]string, 0, len(options.Stop))
		for _, s := range options.Stop {
			if strings.TrimSpace(s) != "" {
				stop = append(stop, s)
			}
		}
		out["stop_sequences"] = stop
	}
	if options.Stream != nil {
		out["stream"] = *options.Stream
	}
	if len(options.Tools) > 0 {
		tools := make([]map[string]any, 0, len(options.Tools))
		for _, tool := range options.Tools {
			tools = append(tools, a.convertToolToAnthropicTool(tool))
		}
		out["tools"] = tools
	}
	// 推理强度与结构化输出合并到 output_config。
	if (options.Reasoning != nil && *options.Reasoning) || options.ResponseFormat != nil {
		outputConfig := map[string]any{}
		if options.Reasoning != nil && *options.Reasoning {
			effort := options.ReasoningEffort
			if effort == "" {
				effort = "high"
			}
			outputConfig["effort"] = effort
		}
		if options.ResponseFormat != nil {
			if format, ok := options.ResponseFormat.(string); ok && format == "json" {
				outputConfig["format"] = map[string]any{"type": "json_object"}
			} else {
				outputConfig["format"] = map[string]any{"type": "json_schema", "schema": options.ResponseFormat}
			}
		}
		out["output_config"] = outputConfig
	}
	if a.supportsContextManagement(options) {
		out["context_management"] = map[string]any{
			"edits": []map[string]any{
				{"type": "clear_tool_uses_20250919"},
				{"type": "clear_thinking_20251015"},
			},
		}
	}
	if options.ToolChoice != nil && options.ToolChoice.Function.Name != "" {
		out["tool_choice"] = map[string]any{"type": "tool", "name": options.ToolChoice.Function.Name}
	}
	return out
}

func (a *Anthropic) convertMessageContentToBlocks(content any) []map[string]any {
	blocks := []map[string]any{}
	if text, ok := content.(string); ok {
		if text != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": text})
		}
		return blocks
	}
	parts, ok := llm.ContentParts(content)
	if !ok {
		return blocks
	}
	for _, part := range parts {
		switch part.Type {
		case "text":
			if part.Text != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": part.Text})
			}
		case "imageUrl":
			if part.ImageURL == nil {
				continue
			}
			base64Data, ok := util.ExtractBase64FromDataURL(part.ImageURL.URL)
			if !ok || base64Data == "" {
				util.GetLogger().Warn("Anthropic: skipping image with invalid data URL format", part.ImageURL.URL)
				continue
			}
			blocks = append(blocks, map[string]any{
				"type": "image",
				"source": map[string]any{
					"type":       "base64",
					"media_type": apis.GetAnthropicMediaTypeFromDataUrl(part.ImageURL.URL),
					"data":       base64Data,
				},
			})
		}
	}
	return blocks
}

func (a *Anthropic) convertToolCallsToBlocks(toolCall core.ToolCallDelta) map[string]any {
	if toolCall.ID == "" || toolCall.Function == nil || toolCall.Function.Name == "" {
		return nil
	}
	return map[string]any{
		"type":  "tool_use",
		"id":    toolCall.ID,
		"name":  toolCall.Function.Name,
		"input": safeParseToolCallArgs(toolCall),
	}
}

func (a *Anthropic) getContentBlocksFromChatMessage(message core.ChatMessage) []map[string]any {
	switch message.Role {
	case "tool":
		block := map[string]any{
			"type":        "tool_result",
			"tool_use_id": message.ToolCallID,
		}
		if rendered := util.RenderChatMessage(message); rendered != "" {
			block["content"] = rendered
		}
		return []map[string]any{block}
	case "user":
		return a.convertMessageContentToBlocks(message.Content)
	case "thinking":
		if message.RedactedThinking != "" {
			return []map[string]any{{"type": "redacted_thinking", "data": message.RedactedThinking}}
		}
		// 没有签名的 thinking 丢弃。
		if message.Signature == "" {
			return []map[string]any{}
		}
		if text, ok := message.Content.(string); ok {
			if text == "" {
				return []map[string]any{}
			}
			return []map[string]any{{"type": "thinking", "thinking": text, "signature": message.Signature}}
		}
		parts, _ := llm.ContentParts(message.Content)
		blocks := []map[string]any{}
		for _, part := range parts {
			if part.Type == "text" && part.Text != "" {
				blocks = append(blocks, map[string]any{"type": "thinking", "thinking": part.Text, "signature": message.Signature})
			}
		}
		return blocks
	case "assistant":
		blocks := a.convertMessageContentToBlocks(message.Content)
		for _, toolCall := range message.ToolCalls {
			if block := a.convertToolCallsToBlocks(toolCall); block != nil {
				blocks = append(blocks, block)
			}
		}
		return blocks
	default:
		return []map[string]any{}
	}
}

// ConvertMessages 把对话转成 Anthropic 消息（相邻同角色合并，system 过滤掉）。
func (a *Anthropic) ConvertMessages(msgs []core.ChatMessage, cachePrompt bool) []map[string]any {
	converted := []map[string]any{}
	currentRole := ""
	currentParts := []map[string]any{}

	flush := func() {
		if currentRole != "" && len(currentParts) > 0 {
			converted = append(converted, map[string]any{"role": currentRole, "content": currentParts})
			currentParts = []map[string]any{}
		}
	}
	for _, message := range msgs {
		if message.Role == "system" {
			continue
		}
		newRole := "assistant"
		if message.Role == "user" || message.Role == "tool" {
			newRole = "user"
		}
		if currentRole != newRole {
			flush()
			currentRole = newRole
		}
		currentParts = append(currentParts, a.getContentBlocksFromChatMessage(message)...)
	}
	flush()
	if cachePrompt {
		apis.AddCacheControlToLastTwoUserMessages(converted)
	}
	return converted
}

func (a *Anthropic) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	messages := []core.ChatMessage{{Role: "user", Content: prompt}}
	return core.PromptLog{}, a.streamChatMessages(ctx, messages, options, func(message core.ChatMessage) error {
		return emit(util.RenderChatMessage(message))
	})
}

func (a *Anthropic) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	return core.PromptLog{}, a.streamChatMessages(ctx, messages, options, emit)
}

func (a *Anthropic) streamChatMessages(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	if a.APIKey == "" {
		return errors.New("Request not sent. You have an Anthropic model configured in your config.yaml, but the API key is not set.")
	}

	systemContent := ""
	for _, m := range messages {
		if m.Role == "system" {
			systemContent = util.StripImages(m.Content)
			break
		}
	}
	shouldCacheSystemMessage := a.CacheBehavior != nil && a.CacheBehavior.CacheSystemMessage != nil && *a.CacheBehavior.CacheSystemMessage && systemContent != ""
	shouldCachePrompt := (a.CacheBehavior != nil && a.CacheBehavior.CacheConversation != nil && *a.CacheBehavior.CacheConversation) ||
		(a.CompletionOptions.PromptCaching != nil && *a.CompletionOptions.PromptCaching)

	msgs := a.ConvertMessages(messages, shouldCachePrompt)
	headers := apis.GetAnthropicHeaders(a.APIKey, shouldCacheSystemMessage || shouldCachePrompt, a.APIBase, a.supportsContextManagement(options))

	args := a.ConvertArgs(options)
	if (shouldCacheSystemMessage || shouldCachePrompt) && args["tools"] != nil {
		if tools, ok := args["tools"].([]map[string]any); ok && len(tools) > 0 {
			// 在最后一个工具定义上打缓存断点，覆盖整个工具列表前缀。
			tools[len(tools)-1]["cache_control"] = map[string]any{"type": "ephemeral"}
			args["tools"] = tools
		}
	}

	body := map[string]any{}
	for key, value := range args {
		body[key] = value
	}
	body["messages"] = msgs
	if shouldCacheSystemMessage {
		body["system"] = []map[string]any{{
			"type":          "text",
			"text":          systemContent,
			"cache_control": map[string]any{"type": "ephemeral"},
		}}
	} else {
		body["system"] = systemContent
	}

	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	resp, err := a.Fetch(ctx, http.MethodPost, strings.TrimSuffix(a.APIBase, "/")+"/messages", payload, headers)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	return a.HandleResponse(ctx, &fetch.Response{Response: resp}, options.Stream, emit)
}

// HandleResponse 解析 Anthropic 响应（SSE 流或非流式 JSON）。
func (a *Anthropic) HandleResponse(ctx context.Context, response *fetch.Response, stream *bool, emit func(core.ChatMessage) error) error {
	if response.StatusCode == 499 {
		return nil // 用户中止
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var jsonBody map[string]any
		_ = json.NewDecoder(response.Body).Decode(&jsonBody)
		if jsonBody["type"] == "error" {
			errorType, _ := jsonBody["error"].(map[string]any)
			typeName, _ := errorType["type"].(string)
			message, _ := errorType["message"].(string)
			return errors.New(apis.GetAnthropicErrorMessage(typeName, message))
		}
		raw, _ := json.Marshal(jsonBody)
		return fmt.Errorf("Anthropic API sent back %d: %s", response.StatusCode, string(raw))
	}

	if stream != nil && !*stream {
		var jsonBody struct {
			Usage struct {
				InputTokens  int `json:"input_tokens"`
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.NewDecoder(response.Body).Decode(&jsonBody); err != nil {
			return err
		}
		text := ""
		if len(jsonBody.Content) > 0 {
			text = jsonBody.Content[0].Text
		}
		return emit(core.ChatMessage{Role: "assistant", Content: text})
	}

	lastToolUseID := ""
	lastToolUseName := ""
	usage := core.Usage{PromptTokens: 0, CompletionTokens: 0, PromptTokensDetails: &core.PromptTokensDetail{}}

	for event, err := range fetch.StreamSse(response) {
		if err != nil {
			return err
		}
		eventMap, ok := event.(map[string]any)
		if !ok {
			continue
		}
		eventType, _ := eventMap["type"].(string)
		switch eventType {
		case "message_start":
			if message, ok := eventMap["message"].(map[string]any); ok {
				if u, ok := message["usage"].(map[string]any); ok {
					usage.PromptTokens = intOf(u["input_tokens"])
					if cached, present := u["cache_read_input_tokens"]; present {
						usage.PromptTokensDetails.CachedTokens = intOf(cached)
					}
					if created, present := u["cache_creation_input_tokens"]; present {
						usage.PromptTokensDetails.CacheWriteTokens = intOf(created)
					}
				}
			}
		case "message_delta":
			if u, ok := eventMap["usage"].(map[string]any); ok {
				usage.CompletionTokens = intOf(u["output_tokens"])
			}
		case "content_block_start":
			block, _ := eventMap["content_block"].(map[string]any)
			if block == nil {
				continue
			}
			if block["type"] == "tool_use" {
				lastToolUseID, _ = block["id"].(string)
				lastToolUseName, _ = block["name"].(string)
			}
			if block["type"] == "redacted_thinking" {
				data, _ := block["data"].(string)
				if err := emit(core.ChatMessage{Role: "thinking", Content: "", RedactedThinking: data}); err != nil {
					return err
				}
			}
		case "content_block_delta":
			delta, _ := eventMap["delta"].(map[string]any)
			if delta == nil {
				continue
			}
			switch delta["type"] {
			case "text_delta":
				text, _ := delta["text"].(string)
				if err := emit(core.ChatMessage{Role: "assistant", Content: text}); err != nil {
					return err
				}
			case "thinking_delta":
				thinking, _ := delta["thinking"].(string)
				if err := emit(core.ChatMessage{Role: "thinking", Content: thinking}); err != nil {
					return err
				}
			case "signature_delta":
				signature, _ := delta["signature"].(string)
				if err := emit(core.ChatMessage{Role: "thinking", Content: "", Signature: signature}); err != nil {
					return err
				}
			case "input_json_delta":
				if lastToolUseID == "" || lastToolUseName == "" {
					return errors.New("No tool use found")
				}
				partial, _ := delta["partial_json"].(string)
				if err := emit(core.ChatMessage{
					Role:    "assistant",
					Content: "",
					ToolCalls: []core.ToolCallDelta{{
						ID:   lastToolUseID,
						Type: "function",
						Function: &core.ToolCallFunction{
							Name:      lastToolUseName,
							Arguments: partial,
						},
					}},
				}); err != nil {
					return err
				}
			}
		case "content_block_stop":
			lastToolUseID = ""
			lastToolUseName = ""
		}
	}

	return emit(core.ChatMessage{Role: "assistant", Content: "", Usage: &usage})
}

func intOf(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	}
	return 0
}

// safeParseToolCallArgs 解析工具调用参数；非法 JSON 视为空对象（对应 core/tools/parseArgs.safeParseToolCallArgs）。
func safeParseToolCallArgs(toolCall core.ToolCallDelta) map[string]any {
	if toolCall.Function == nil {
		return map[string]any{}
	}
	raw := strings.TrimSpace(toolCall.Function.Arguments)
	if raw == "" {
		raw = "{}"
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || parsed == nil {
		return map[string]any{}
	}
	return parsed
}
