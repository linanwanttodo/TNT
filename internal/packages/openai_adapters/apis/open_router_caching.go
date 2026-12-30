// 本文件：把 Anthropic 提示缓存策略应用到 OpenRouter 的请求体上——
// 将 OpenAI 形状的 messages 临时映射成 Anthropic 形状，跑缓存策略后再写回。
// 来源：packages/openai-adapters/src/apis/OpenRouterCaching.ts
package apis

import "strconv"

// SystemMapping 记录一条 system 消息在 Anthropic 系统块序列中的位置。
type SystemMapping struct {
	OpenAIIndex     int
	Start           int
	Length          int
	WasString       bool
	OriginalContent any
	TextPartIndices []*int
}

// MessageMapping 记录一条非 system 消息的映射。
type MessageMapping struct {
	OpenAIIndex     int
	AnthropicIndex  int
	Role            string
	WasString       bool
	OriginalContent any
	TextPartIndices []*int
}

// ConversionResult 是 OpenAI 请求体转成 Anthropic 形状的结果。
type ConversionResult struct {
	AnthropicBody   map[string]any
	SystemMappings  []SystemMapping
	MessageMappings []MessageMapping
}

func convertContentToBlocks(content any) (blocks []any, textPartIndices []*int, wasString bool) {
	switch v := content.(type) {
	case string:
		return []any{map[string]any{"type": "text", "text": v}}, []*int{nil}, true
	case float64:
		return []any{map[string]any{"type": "text", "text": numberString(v)}}, []*int{nil}, true
	}
	parts, ok := content.([]any)
	if !ok {
		return nil, nil, false
	}
	for idx, raw := range parts {
		part, _ := raw.(map[string]any)
		if part != nil && part["type"] == "text" {
			blocks = append(blocks, map[string]any{"type": "text", "text": stringValueDefault(part["text"])})
			i := idx
			textPartIndices = append(textPartIndices, &i)
		} else {
			cloned := map[string]any{}
			for k, v := range part {
				cloned[k] = v
			}
			blocks = append(blocks, cloned)
			textPartIndices = append(textPartIndices, nil)
		}
	}
	return blocks, textPartIndices, false
}

func numberString(v float64) string {
	return strconv.FormatFloat(v, 'f', -1, 64)
}

func stringValueDefault(v any) string {
	s, _ := v.(string)
	return s
}

func convertToAnthropic(body ChatCompletionCreateParams) ConversionResult {
	var systemBlocks []any
	var systemMappings []SystemMapping
	var messages []any
	var messageMappings []MessageMapping
	systemOffset := 0

	for index, message := range body.Messages {
		blocks, textPartIndices, wasString := convertContentToBlocks(message.Content)
		if message.Role == "system" {
			length := len(blocks)
			systemMappings = append(systemMappings, SystemMapping{
				OpenAIIndex:     index,
				Start:           systemOffset,
				Length:          length,
				WasString:       wasString,
				OriginalContent: message.Content,
				TextPartIndices: textPartIndices,
			})
			systemBlocks = append(systemBlocks, blocks...)
			systemOffset += length
			continue
		}
		messages = append(messages, map[string]any{"role": message.Role, "content": blocks})
		messageMappings = append(messageMappings, MessageMapping{
			OpenAIIndex:     index,
			AnthropicIndex:  len(messages) - 1,
			Role:            message.Role,
			WasString:       wasString,
			OriginalContent: message.Content,
			TextPartIndices: textPartIndices,
		})
	}

	var tools []any
	for _, tool := range body.Tools {
		if tool.Type == "function" {
			tools = append(tools, OpenAIToolToAnthropicTool(tool))
		}
	}

	maxTokens := 1
	if body.MaxTokens != nil {
		maxTokens = *body.MaxTokens
	}
	anthropicBody := map[string]any{
		"model":      body.Model,
		"messages":   messages,
		"max_tokens": maxTokens,
	}
	if len(systemBlocks) > 0 {
		anthropicBody["system"] = systemBlocks
	}
	if len(tools) > 0 {
		anthropicBody["tools"] = tools
	}
	return ConversionResult{AnthropicBody: anthropicBody, SystemMappings: systemMappings, MessageMappings: messageMappings}
}

// ApplyAnthropicCachingToOpenRouterBody 原地把缓存断点写回 OpenAI 请求体。
func ApplyAnthropicCachingToOpenRouterBody(body *ChatCompletionCreateParams, strategy string, ttl string) {
	conversion := convertToAnthropic(*body)
	cachingStrategy, ok := CachingStrategies[strategy]
	if !ok || cachingStrategy == nil {
		cachingStrategy = CachingStrategies["systemAndTools"]
	}
	cachedBody := cachingStrategy(cloneBodyMap(conversion.AnthropicBody))
	if _, ok := cachedBody["messages"]; !ok || cachedBody["messages"] == nil {
		cachedBody["messages"] = []any{}
	}
	// 策略已花掉部分四点预算，读出实际用量再补齐，避免超限。
	spent := CountCacheBreakpoints(cachedBody)
	limit := AnthropicMaxCacheBreakpoints - spent
	if limit > 2 {
		limit = 2
	}
	if limit < 0 {
		limit = 0
	}
	AddCacheControlToLastTwoUserMessages(cachedBody["messages"], limit)

	cachedBody = CapBreakpointsForAnthropic(cachedBody, AnthropicBreakpointsKept)
	if ttl != "" {
		cachedBody = ApplyCacheTtl(cachedBody, ttl)
	}

	cachedSystem, _ := cachedBody["system"].([]any)

	for _, mapping := range conversion.SystemMappings {
		if mapping.OpenAIIndex >= len(body.Messages) {
			continue
		}
		var slice []any
		if cachedSystem != nil {
			start := mapping.Start
			end := mapping.Start + mapping.Length
			if end > len(cachedSystem) {
				end = len(cachedSystem)
			}
			if start <= end {
				slice = cachedSystem[start:end]
			}
		}
		hasCache := false
		for _, block := range slice {
			if bm, ok := block.(map[string]any); ok && bm["cache_control"] != nil {
				hasCache = true
				break
			}
		}
		target := &body.Messages[mapping.OpenAIIndex]
		if !hasCache {
			target.Content = mapping.OriginalContent
			continue
		}
		if mapping.WasString {
			target.Content = systemStringContent(slice)
			continue
		}
		if original, ok := mapping.OriginalContent.([]any); ok {
			target.Content = mergeCachedParts(original, slice, mapping.TextPartIndices)
		}
	}

	cachedMessages, _ := cachedBody["messages"].([]any)
	for _, mapping := range conversion.MessageMappings {
		if mapping.OpenAIIndex >= len(body.Messages) || mapping.AnthropicIndex >= len(cachedMessages) {
			continue
		}
		target := &body.Messages[mapping.OpenAIIndex]
		cachedMessage, _ := cachedMessages[mapping.AnthropicIndex].(map[string]any)
		if cachedMessage == nil {
			continue
		}
		if stringValue(cachedMessage["role"]) != "user" {
			target.Content = mapping.OriginalContent
			continue
		}
		contentArray, _ := cachedMessage["content"].([]any)
		hasCache := false
		for _, block := range contentArray {
			if bm, ok := block.(map[string]any); ok && bm["cache_control"] != nil {
				hasCache = true
				break
			}
		}
		if !hasCache {
			target.Content = mapping.OriginalContent
			continue
		}
		if mapping.WasString {
			target.Content = systemStringContent(contentArray)
			continue
		}
		if original, ok := mapping.OriginalContent.([]any); ok {
			target.Content = mergeCachedParts(original, contentArray, mapping.TextPartIndices)
		}
	}

	if len(body.Tools) > 0 {
		if cachedTools, ok := cachedBody["tools"].([]any); ok && len(cachedTools) > 0 {
			for idx := range body.Tools {
				if idx >= len(cachedTools) {
					break
				}
				cachedTool, _ := cachedTools[idx].(map[string]any)
				if cachedTool == nil || cachedTool["cache_control"] == nil {
					continue
				}
				body.Tools[idx].CacheControl = cachedTool["cache_control"]
			}
		}
	}
}

func systemStringContent(slice []any) []any {
	out := make([]any, 0, len(slice))
	for _, block := range slice {
		bm, _ := block.(map[string]any)
		item := map[string]any{"type": "text", "text": stringValueDefault(bm["text"])}
		if bm != nil && bm["cache_control"] != nil {
			item["cache_control"] = bm["cache_control"]
		}
		out = append(out, item)
	}
	return out
}

func mergeCachedParts(original []any, slice []any, textPartIndices []*int) []any {
	newParts := make([]any, len(original))
	for i, part := range original {
		if pm, ok := part.(map[string]any); ok {
			cloned := map[string]any{}
			for k, v := range pm {
				cloned[k] = v
			}
			newParts[i] = cloned
		} else {
			newParts[i] = part
		}
	}
	for idx, block := range slice {
		if idx >= len(textPartIndices) || textPartIndices[idx] == nil {
			continue
		}
		bm, _ := block.(map[string]any)
		if bm == nil || bm["cache_control"] == nil {
			continue
		}
		originalIndex := *textPartIndices[idx]
		if originalIndex < 0 || originalIndex >= len(newParts) {
			continue
		}
		updated, _ := newParts[originalIndex].(map[string]any)
		if updated == nil {
			updated = map[string]any{}
		}
		updated["cache_control"] = bm["cache_control"]
		if text, ok := bm["text"]; ok && text != nil {
			updated["text"] = text
		}
		newParts[originalIndex] = updated
	}
	return newParts
}

func cloneBodyMap(body map[string]any) map[string]any {
	out := make(map[string]any, len(body))
	for k, v := range body {
		out[k] = v
	}
	return out
}
