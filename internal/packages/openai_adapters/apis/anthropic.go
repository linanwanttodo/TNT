// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：Anthropic 适配器——OpenAI 线协议 ↔ Anthropic Messages API 的双向转换、
// 提示缓存策略落地、SSE 流解析与思考（extended thinking）配置。
// 来源：packages/openai-adapters/src/apis/Anthropic.ts
package apis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// AnthropicConfig 是 Anthropic 适配器配置，额外带缓存策略与端点能力声明。
type AnthropicConfig struct {
	LlmConfig
	// CachingStrategy 为空时按 systemAndTools 处理。
	CachingStrategy    CachingStrategyName
	CacheControlFormat *CacheControlFormat
}

// AnthropicApi 实现 BaseLlmApi，直连 Anthropic Messages API。
type AnthropicApi struct {
	Config  AnthropicConfig
	APIBase string
}

// NewAnthropicApi 构造 Anthropic 适配器；apiBase 默认官方端点并保证以 / 结尾。
func NewAnthropicApi(config AnthropicConfig) *AnthropicApi {
	base := config.APIBase
	if base == "" {
		base = "https://api.anthropic.com/v1/"
	}
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	return &AnthropicApi{Config: config, APIBase: base}
}

// anthropicPositive 只接受正数（含 JSON 解出的 float64），其余按 0。
func anthropicPositive(value any) float64 {
	switch v := value.(type) {
	case float64:
		if v > 0 {
			return v
		}
	case int:
		if v > 0 {
			return float64(v)
		}
	case int64:
		if v > 0 {
			return float64(v)
		}
	}
	return 0
}

// AnthropicThinkingConfig 按请求的思考深度算出 thinking 预算，且绝不挤占回答的 max_tokens。
func AnthropicThinkingConfig(oaiBody ChatCompletionCreateParams) map[string]any {
	extra := oaiBody.Extra
	if extra == nil {
		extra = map[string]any{}
	}
	effort := ""
	if raw, ok := extra["reasoning_effort"].(string); ok {
		effort = raw
	} else if oaiBody.ReasoningEffort != nil {
		effort = *oaiBody.ReasoningEffort
	}
	if reasoning, ok := extra["reasoning"]; ok {
		if b, isBool := reasoning.(bool); isBool && !b {
			return map[string]any{}
		}
	}
	if effort == "" {
		return map[string]any{}
	}

	maxTokens := 32000
	if oaiBody.MaxTokens != nil {
		maxTokens = *oaiBody.MaxTokens
	}
	budgetByEffort := map[string]int{
		"minimal": 1024,
		"low":     2048,
		"medium":  8192,
		"high":    16384,
		// SDK 类型只到 high；配置可能带 xhigh/max。
		"xhigh": 32768,
		"max":   65536,
	}
	budget, ok := budgetByEffort[effort]
	if !ok {
		budget = 16384
	}
	if rawBudget, ok := extra["reasoning_budget_tokens"]; ok && anthropicPositive(rawBudget) > 0 {
		budget = int(anthropicPositive(rawBudget))
	}

	lower := budget
	if lower < 1024 {
		lower = 1024
	}
	upper := maxTokens - 1024
	if upper < 1024 {
		upper = 1024
	}
	if lower > upper {
		lower = upper
	}
	return map[string]any{
		"thinking": map[string]any{
			"type":          "enabled",
			"budget_tokens": lower,
		},
	}
}

// AnthropicUsage 把 Anthropic 的三个输入计数（新鲜/缓存读/缓存写）合并成 prompt_tokens。
func AnthropicUsage(raw any) *CompletionUsage {
	source, ok := raw.(map[string]any)
	if !ok || source == nil {
		return nil
	}
	usage := make(map[string]any, len(source))
	for k, v := range source {
		usage[k] = v
	}
	promptTokens := anthropicPositive(usage["input_tokens"]) +
		anthropicPositive(usage["cache_read_input_tokens"]) +
		anthropicPositive(usage["cache_creation_input_tokens"])
	if promptTokens > 0 {
		usage["prompt_tokens"] = promptTokens
	}
	return NormalizeUsage(usage)
}

// mergeUsage 合并流式事件里的用量补丁：0 不覆盖已有值（多个事件会回显 0）。
func mergeUsage(target map[string]any, patch any) {
	source, ok := patch.(map[string]any)
	if !ok || source == nil {
		return
	}
	for key, value := range source {
		if value == nil {
			continue
		}
		switch value.(type) {
		case map[string]any, []any:
			continue
		}
		if isZeroNumber(value) {
			if _, exists := target[key]; exists {
				continue
			}
		}
		target[key] = value
	}
}

func isZeroNumber(value any) bool {
	switch v := value.(type) {
	case float64:
		return v == 0
	case int:
		return v == 0
	case int64:
		return v == 0
	}
	return false
}

// safeParseArgs 解析工具调用参数 JSON；失败时记录并回退为空对象。
func safeParseArgs(args, errorID string) map[string]any {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return map[string]any{}
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(trimmed), &parsed); err != nil {
		identifier := ""
		if errorID != "" {
			identifier = fmt.Sprintf("Call: %s\nArgs:%s\n", errorID, args)
		}
		anthropicWarn(fmt.Sprintf("Failed to parse tool call arguments\n%sError: %v", identifier, err))
		return map[string]any{}
	}
	if parsed == nil {
		return map[string]any{}
	}
	return parsed
}

// extractBase64FromDataURL 取 data URL 第一个逗号之后的 base64 数据。
// shortcut: 不 import openai_adapters/util —— 该包当前 import apis 形成环，
// 待各线程合入后改回复用 util.ExtractBase64FromDataURL。
func extractBase64FromDataURL(dataURL string) string {
	parts := strings.SplitN(dataURL, ",", 2)
	if len(parts) < 2 {
		return ""
	}
	return parts[1]
}

// chunkFromDelta 构造带任意增量（推理内容/工具调用）的流式块。
func chunkFromDelta(model string, delta ChatCompletionDelta) ChatCompletionChunk {
	return ChatCompletionChunk{
		Object:  "chat.completion.chunk",
		Created: time.Now().UnixMilli(),
		Model:   model,
		Choices: []ChatCompletionChunkChoice{{Index: 0, Delta: delta}},
	}
}

// convertBody 把 OpenAI 请求转成 Anthropic 请求，并按缓存策略加上断点/收窄。
func (a *AnthropicApi) convertBody(oaiBody ChatCompletionCreateParams) (map[string]any, error) {
	cleanBody, err := a.convertToCleanAnthropicBody(oaiBody)
	if err != nil {
		return nil, err
	}
	policy := ResolveCachePolicy("anthropic", oaiBody.Model, a.APIBase, CachePolicyOptions{})
	if policy.Retention == CacheRetentionNone {
		return cleanBody, nil
	}

	strategyName := a.Config.CachingStrategy
	if strategyName == "" {
		strategyName = CachingStrategySystemAndTools
	}
	strategy := CachingStrategies[string(strategyName)]
	if strategy == nil {
		strategy = CachingStrategies[string(CachingStrategySystemAndTools)]
	}
	result := strategy(cleanBody)

	if strategyName != CachingStrategyNone {
		if messages, ok := result["messages"].([]any); ok {
			AddCacheControlToLastTwoUserMessages(messages)
		}
	}

	pruned := shallowCopyBody(result)
	if messages, ok := result["messages"].([]any); ok {
		typed := make([]map[string]any, 0, len(messages))
		for _, raw := range messages {
			if m, isMap := raw.(map[string]any); isMap {
				typed = append(typed, m)
			}
		}
		sanitized := SanitizeReasoningBlocks(typed)
		prunedMessages := make([]any, len(sanitized))
		for i, m := range sanitized {
			prunedMessages[i] = m
		}
		pruned["messages"] = prunedMessages
	}

	format := a.Config.CacheControlFormat
	if format == nil && IsDeepSeekEndpoint(a.APIBase, oaiBody.Model) {
		format = DeepSeekAcceptsNoBreakpoints
	}
	var capped map[string]any
	if format != nil {
		capped = ApplyCacheControlFormat(pruned, format)
	} else {
		capped = CapBreakpointsForAnthropic(pruned, AnthropicBreakpointBudgetFromEnv())
	}
	if policy.Mode == CacheModeExplicit && policy.TtlMs >= 60*60*1000 {
		return ApplyCacheTtl(capped, "1h"), nil
	}
	return capped, nil
}

func (a *AnthropicApi) maxTokensForModel(model string) int {
	if strings.Contains(model, "haiku") {
		return 8192
	}
	return 32000
}

// convertToCleanAnthropicBody 生成不带缓存标记的 Anthropic 请求体。
func (a *AnthropicApi) convertToCleanAnthropicBody(oaiBody ChatCompletionCreateParams) (map[string]any, error) {
	var stop any
	switch s := oaiBody.Stop.(type) {
	case []any:
		var stops []string
		for _, item := range s {
			if str, ok := item.(string); ok && strings.TrimSpace(str) != "" {
				stops = append(stops, str)
			}
		}
		if len(stops) > 0 {
			stop = stops
		}
	case []string:
		var stops []string
		for _, str := range s {
			if strings.TrimSpace(str) != "" {
				stops = append(stops, str)
			}
		}
		if len(stops) > 0 {
			stop = stops
		}
	case string:
		if strings.TrimSpace(s) != "" {
			stop = []string{s}
		}
	}

	var systemMessage any
	for _, msg := range oaiBody.Messages {
		if msg.Role == "system" {
			systemMessage = msg.Content
			break
		}
	}

	var functionTools []ChatCompletionTool
	for _, t := range oaiBody.Tools {
		if t.Type == "function" {
			functionTools = append(functionTools, t)
		}
	}

	var tools []any
	choiceIsNone := false
	if s, ok := oaiBody.ToolChoice.(string); ok && s == "none" {
		choiceIsNone = true
	}
	if !choiceIsNone && len(functionTools) > 0 {
		selected := functionTools
		if choiceMap, ok := oaiBody.ToolChoice.(map[string]any); ok && choiceMap["type"] == "allowed_tools" {
			allowedNames := map[string]bool{}
			if allowed, ok := choiceMap["allowed_tools"].(map[string]any); ok {
				if items, ok := allowed["tools"].([]any); ok {
					for _, item := range items {
						if m, ok := item.(map[string]any); ok {
							if name, ok := m["name"].(string); ok {
								allowedNames[name] = true
							}
						}
					}
				}
			}
			var filtered []ChatCompletionTool
			for _, t := range functionTools {
				if allowedNames[t.Function.Name] {
					filtered = append(filtered, t)
				}
			}
			selected = filtered
		}
		for _, t := range selected {
			converted := OpenAIToolToAnthropicTool(t)
			if converted == nil {
				return nil, fmt.Errorf("Unsupported tool type in Anthropic: %s", t.Type)
			}
			tools = append(tools, converted)
		}
	}

	nonSystem := make([]ChatCompletionMessageParam, 0, len(oaiBody.Messages))
	for _, msg := range oaiBody.Messages {
		if msg.Role != "system" {
			nonSystem = append(nonSystem, msg)
		}
	}

	body := map[string]any{
		"messages":   a.convertMessages(nonSystem),
		"model":      oaiBody.Model,
		"max_tokens": a.maxTokensForModel(oaiBody.Model),
	}
	if oaiBody.MaxTokens != nil {
		body["max_tokens"] = *oaiBody.MaxTokens
	}
	if stop != nil {
		body["stop_sequences"] = stop
	}
	if systemMessage != nil {
		if text, ok := systemMessage.(string); ok {
			body["system"] = []any{map[string]any{"type": "text", "text": text}}
		} else {
			body["system"] = systemMessage
		}
	}
	if oaiBody.TopP != nil {
		body["top_p"] = *oaiBody.TopP
	}
	if oaiBody.Temperature != nil {
		body["temperature"] = *oaiBody.Temperature
	}
	if oaiBody.Stream {
		body["stream"] = true
	}
	if len(tools) > 0 {
		body["tools"] = tools
	}
	if toolChoice := OpenAIToolChoiceToAnthropicToolChoice(oaiBody.ToolChoice); toolChoice != nil {
		body["tool_choice"] = toolChoice
	}
	for k, v := range AnthropicThinkingConfig(oaiBody) {
		body[k] = v
	}
	return body, nil
}

// convertToolCallsToBlocks 把一个 OpenAI 工具调用转成 Anthropic tool_use 块。
func (a *AnthropicApi) convertToolCallsToBlocks(toolCall ChatCompletionMessageToolCall) map[string]any {
	if toolCall.ID != "" && toolCall.Function.Name != "" {
		return map[string]any{
			"type":  "tool_use",
			"id":    toolCall.ID,
			"name":  toolCall.Function.Name,
			"input": safeParseArgs(toolCall.Function.Arguments, toolCall.Function.Name+" "+toolCall.ID),
		}
	}
	return nil
}

// convertMessageContentToBlocks 把消息内容转成文本/图片块，忽略空内容。
func (a *AnthropicApi) convertMessageContentToBlocks(content any) []any {
	blocks := []any{}
	switch c := content.(type) {
	case string:
		if c != "" {
			blocks = append(blocks, map[string]any{"type": "text", "text": c})
		}
	case []any:
		for _, raw := range c {
			part, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			partType, _ := part["type"].(string)
			switch partType {
			case "image_url":
				imageURL, _ := part["image_url"].(map[string]any)
				dataURL, _ := imageURL["url"].(string)
				if !strings.HasPrefix(dataURL, "data:") {
					continue
				}
				base64Data := extractBase64FromDataURL(dataURL)
				if base64Data != "" {
					blocks = append(blocks, map[string]any{
						"type": "image",
						"source": map[string]any{
							"type":       "base64",
							"media_type": GetAnthropicMediaTypeFromDataUrl(dataURL),
							"data":       base64Data,
						},
					})
				} else {
					anthropicWarn("Anthropic: skipping image with invalid data URL format " + dataURL)
				}
			case "text", "refusal":
				var text string
				if partType == "text" {
					text, _ = part["text"].(string)
				} else {
					text, _ = part["refusal"].(string)
				}
				if text != "" {
					blocks = append(blocks, map[string]any{"type": "text", "text": text})
				}
			}
		}
	}
	return blocks
}

// getContentBlocksFromChatMessage 按消息角色生成 Anthropic 内容块。
func (a *AnthropicApi) getContentBlocksFromChatMessage(message ChatCompletionMessageParam) []any {
	switch message.Role {
	case "tool":
		return []any{map[string]any{
			"type":        "tool_result",
			"tool_use_id": message.ToolCallID,
			"content":     message.Content,
		}}
	case "user":
		return a.convertMessageContentToBlocks(message.Content)
	case "assistant":
		var blocks []any
		if message.Content != nil {
			blocks = a.convertMessageContentToBlocks(message.Content)
		} else {
			blocks = []any{}
		}
		// 工具调用统一放最后（顺序可能与原始发送略有不同，但通常本就在尾部）。
		for _, toolCall := range message.ToolCalls {
			if toolCall.Type != "function" {
				continue
			}
			if block := a.convertToolCallsToBlocks(toolCall); block != nil {
				blocks = append(blocks, block)
			}
		}
		return blocks
	default:
		return []any{}
	}
}

// convertMessages 把连续同角色的消息合并成 Anthropic 的消息（user/tool 归一为 user）。
func (a *AnthropicApi) convertMessages(msgs []ChatCompletionMessageParam) []any {
	converted := []any{}
	currentRole := ""
	currentParts := []any{}

	flush := func() {
		if currentRole != "" && len(currentParts) > 0 {
			converted = append(converted, map[string]any{
				"role":    currentRole,
				"content": currentParts,
			})
			currentParts = []any{}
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
	return converted
}

func (a *AnthropicApi) getHeaders() map[string]string {
	enableCaching := a.Config.CachingStrategy != CachingStrategyNone && CacheRetentionFromEnv() != CacheRetentionNone
	return GetAnthropicHeaders(a.Config.APIKey, enableCaching, a.APIBase)
}

// ChatCompletionNonStream 非流式对话补全；499（客户端关闭）返回空补全。
func (a *AnthropicApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	payload, err := a.convertBody(body)
	if err != nil {
		return nil, err
	}
	resp, err := doRequest(ctx, http.MethodPost, a.APIBase+"messages", a.getHeaders(), payload, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == 499 {
		resp.Body.Close()
		return EmptyChatCompletion(), nil
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var completion struct {
		ID      string `json:"id"`
		Content []struct {
			Text string `json:"text"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      any    `json:"usage"`
	}
	if err := json.Unmarshal(raw, &completion); err != nil {
		return nil, err
	}
	text := ""
	if len(completion.Content) > 0 {
		text = completion.Content[0].Text
	}
	finishReason := FinishReasonFromProvider(completion.StopReason, false)
	if finishReason == nil {
		finishReason = stringPtr("stop")
	}
	created := time.Now().Unix()
	return &ChatCompletion{
		ID:      completion.ID,
		Object:  "chat.completion",
		Model:   body.Model,
		Created: created,
		Usage:   AnthropicUsage(completion.Usage),
		Choices: []ChatCompletionChoice{{
			Index:        0,
			FinishReason: finishReason,
			Message: ChatCompletionMessage{
				Role:    "assistant",
				Content: &text,
			},
		}},
	}, nil
}

// handleStreamResponse 解析 Anthropic SSE 事件流并转成 OpenAI 流式块。
func (a *AnthropicApi) handleStreamResponse(ctx context.Context, resp *http.Response, model string) Stream[ChatCompletionChunk] {
	raw := streamSSE(ctx, resp)
	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		emit := func(chunk ChatCompletionChunk) bool {
			select {
			case out <- chunk:
				return true
			case <-ctx.Done():
				sendErr = ctx.Err()
				return false
			}
		}

		lastToolUseID := ""
		lastToolUseName := ""
		stopReason := ""
		sawToolUse := false
		usage := map[string]any{}

		for event := range raw.Ch {
			eventType, _ := event["type"].(string)
			switch eventType {
			case "content_block_start":
				if block, ok := event["content_block"].(map[string]any); ok && block["type"] == "tool_use" {
					sawToolUse = true
					lastToolUseID, _ = block["id"].(string)
					lastToolUseName, _ = block["name"].(string)
				}
			case "message_start":
				if message, ok := event["message"].(map[string]any); ok {
					mergeUsage(usage, message["usage"])
				}
			case "message_delta":
				mergeUsage(usage, event["usage"])
				if delta, ok := event["delta"].(map[string]any); ok {
					if reason, ok := delta["stop_reason"].(string); ok && reason != "" {
						stopReason = reason
					}
				}
			case "content_block_delta":
				delta, ok := event["delta"].(map[string]any)
				if !ok {
					continue
				}
				switch delta["type"] {
				case "text_delta":
					text, _ := delta["text"].(string)
					if !emit(ChatChunk(ChatChunkOptions{Content: &text, Model: model})) {
						break
					}
				case "thinking_delta":
					thinking, _ := delta["thinking"].(string)
					if !emit(chunkFromDelta(model, ChatCompletionDelta{ReasoningContent: &thinking})) {
						break
					}
				case "signature_delta":
					// 签名不进入 OpenAI 流。
				case "input_json_delta":
					if lastToolUseID == "" || lastToolUseName == "" {
						sendErr = errors.New("No tool use found")
						break
					}
					partial, _ := delta["partial_json"].(string)
					index := 0
					chunk := chunkFromDelta(model, ChatCompletionDelta{
						ToolCalls: []ChatCompletionMessageToolCall{{
							ID:    lastToolUseID,
							Type:  "function",
							Index: &index,
							Function: ToolCallFunction{
								Name:      lastToolUseName,
								Arguments: partial,
							},
						}},
					})
					if !emit(chunk) {
						break
					}
				}
			case "content_block_stop":
				lastToolUseID = ""
				lastToolUseName = ""
			}
			if sendErr != nil {
				break
			}
		}
		if raw.Err != nil {
			if err := <-raw.Err; err != nil && sendErr == nil {
				sendErr = err
			}
		}
		if sendErr == nil {
			finishReason := FinishReasonFromProvider(stopReason, sawToolUse)
			if finishReason == nil {
				if sawToolUse {
					finishReason = stringPtr("tool_calls")
				} else {
					finishReason = stringPtr("stop")
				}
			}
			emit(ChatChunk(ChatChunkOptions{Content: nil, Model: model, FinishReason: finishReason}))
			emit(UsageChatChunk(UsageChatChunkOptions{Model: model, Usage: AnthropicUsage(usage)}))
		}
		errCh <- sendErr
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}

// ChatCompletionStream 流式对话补全。
func (a *AnthropicApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	payload, err := a.convertBody(body)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	resp, err := doRequest(ctx, http.MethodPost, a.APIBase+"messages", a.getHeaders(), payload, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	return a.handleStreamResponse(ctx, resp, body.Model)
}

func methodNotImplemented[T any]() Stream[T] {
	return errorStream[T](errors.New("Method not implemented."))
}

// CompletionNonStream 未实现（Anthropic 无补全接口）。
func (a *AnthropicApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errors.New("Method not implemented.")
}

// CompletionStream 未实现。
func (a *AnthropicApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	return methodNotImplemented[Completion]()
}

// FimStream 未实现。
func (a *AnthropicApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return methodNotImplemented[ChatCompletionChunk]()
}

// Embed 未实现。
func (a *AnthropicApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	return nil, errors.New("Method not implemented.")
}

// Rerank 未实现。
func (a *AnthropicApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	return nil, errors.New("Method not implemented.")
}

// List 未实现。
func (a *AnthropicApi) List(ctx context.Context) ([]Model, error) {
	return nil, errors.New("Method not implemented.")
}
