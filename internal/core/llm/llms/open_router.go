// 文件用途：OpenRouter provider，OpenAI 兼容；Gemini thought_signature 兜底与 Anthropic 提示词缓存。
// 来源：core/llm/llms/OpenRouter.ts
package llms

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"

	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
)

// OpenRouterHeaders 是 OpenRouter 要求（或推荐）的附加请求头。
var OpenRouterHeaders = map[string]string{
	"HTTP-Referer":            "https://github.com/linanwanttodo/TNT",
	"X-OpenRouter-Title":      "TNT",
	"X-OpenRouter-Categories": "ide-extension",
}

// OpenRouter 是 openrouter provider 实例。
type OpenRouter struct {
	*OpenAI
}

// NewOpenRouter 创建 OpenRouter 实例。
func NewOpenRouter(options core.LLMOptions) *OpenRouter {
	defaults := core.LLMOptions{
		APIBase:                      "https://openrouter.ai/api/v1/",
		Model:                        "gpt-4o-mini",
		UseLegacyCompletionsEndpoint: false,
		PromptTemplates: map[string]core.PromptTemplate{
			"edit": templates.OsModelsEditPrompt,
		},
	}
	// 把 OpenRouter 头合并进 requestOptions.headers（用户配置的头部优先）。
	merged := core.LLMOptions{}
	if options.RequestOptions != nil {
		ro := *options.RequestOptions
		headers := make(map[string]string, len(ro.Headers)+len(OpenRouterHeaders))
		for k, v := range OpenRouterHeaders {
			headers[k] = v
		}
		for k, v := range ro.Headers {
			headers[k] = v
		}
		ro.Headers = headers
		merged.RequestOptions = &ro
	} else {
		ro := core.RequestOptions{Headers: make(map[string]string, len(OpenRouterHeaders))}
		for k, v := range OpenRouterHeaders {
			ro.Headers[k] = v
		}
		merged.RequestOptions = &ro
	}
	o := NewOpenAIWithDefaults("openrouter", defaults, options)
	o.RequestOptions = merged.RequestOptions

	o.SupportsReasoningField = true
	o.SupportsReasoningDetailsField = true
	o.ModifyChatBodyFn = func(last *OpenAI, body map[string]any) map[string]any {
		body = last.defaultModifyChatBody(body)
		model, _ := body["model"].(string)
		if isGeminiModel(model) {
			body = addGeminiThoughtSignatures(body)
		}
		promptCaching := last.CompletionOptions.PromptCaching != nil && *last.CompletionOptions.PromptCaching
		if !isAnthropicModel(model) || (last.CacheBehavior == nil && !promptCaching) {
			return body
		}
		shouldCacheConversation := promptCaching || (last.CacheBehavior != nil && last.CacheBehavior.CacheConversation != nil && *last.CacheBehavior.CacheConversation)
		shouldCacheSystemMessage := promptCaching || (last.CacheBehavior != nil && last.CacheBehavior.CacheSystemMessage != nil && *last.CacheBehavior.CacheSystemMessage)
		if !shouldCacheConversation && !shouldCacheSystemMessage {
			return body
		}
		return applyOpenRouterCacheControl(body, shouldCacheConversation, shouldCacheSystemMessage)
	}
	return &OpenRouter{OpenAI: o}
}

func isAnthropicModel(model string) bool {
	if model == "" {
		return false
	}
	return strings.Contains(strings.ToLower(model), "claude")
}

func isGeminiModel(model string) bool {
	if model == "" {
		return false
	}
	return strings.HasPrefix(strings.ToLower(model), "google/")
}

// addGeminiThoughtSignatures 给 assistant 的首个 Gemini 工具调用补 thought_signature。
func addGeminiThoughtSignatures(body map[string]any) map[string]any {
	messages, ok := body["messages"].([]map[string]any)
	if !ok {
		return body
	}
	for _, message := range messages {
		if message["role"] != "assistant" {
			continue
		}
		toolCalls, ok := message["tool_calls"].([]map[string]any)
		if !ok || len(toolCalls) == 0 {
			continue
		}
		for index, toolCall := range toolCalls {
			if index != 0 {
				continue
			}
			extra, _ := toolCall["extra_content"].(map[string]any)
			google, _ := extra["google"].(map[string]any)
			if google != nil {
				if sig, _ := google["thought_signature"].(string); sig != "" {
					continue
				}
			}
			newGoogle := map[string]any{}
			for k, v := range google {
				newGoogle[k] = v
			}
			newGoogle["thought_signature"] = "skip_thought_signature_validator"
			newExtra := map[string]any{}
			for k, v := range extra {
				newExtra[k] = v
			}
			newExtra["google"] = newGoogle
			toolCall["extra_content"] = newExtra
		}
	}
	return body
}

// addCacheControlToContent 给消息内容附加 ephemeral cache_control。
func addCacheControlToContent(content any, addCaching bool) any {
	if !addCaching {
		return content
	}
	switch v := content.(type) {
	case string:
		return []map[string]any{{
			"type":          "text",
			"text":          v,
			"cache_control": map[string]any{"type": "ephemeral"},
		}}
	case []map[string]any:
		out := make([]map[string]any, len(v))
		for idx, part := range v {
			if part["type"] == "text" && idx == len(v)-1 {
				clone := make(map[string]any, len(part)+1)
				for k, val := range part {
					clone[k] = val
				}
				clone["cache_control"] = map[string]any{"type": "ephemeral"}
				out[idx] = clone
			} else {
				out[idx] = part
			}
		}
		return out
	case []any:
		out := make([]map[string]any, 0, len(v))
		for idx, raw := range v {
			part, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			if part["type"] == "text" && idx == len(v)-1 {
				clone := make(map[string]any, len(part)+1)
				for k, val := range part {
					clone[k] = val
				}
				clone["cache_control"] = map[string]any{"type": "ephemeral"}
				out = append(out, clone)
			} else {
				out = append(out, part)
			}
		}
		return out
	default:
		return content
	}
}

// applyOpenRouterCacheControl 复刻 Anthropic.ts 的缓存标记：system 消息与最后两条 user 消息。
func applyOpenRouterCacheControl(body map[string]any, cacheConversation, cacheSystemMessage bool) map[string]any {
	messages, ok := body["messages"].([]map[string]any)
	if !ok {
		return body
	}
	// 过滤后的消息下标（跳过 system 与无内容消息）到原始下标的映射。
	filteredToOriginal := make([]int, 0, len(messages))
	var lastTwoUserFiltered []int
	for originalIdx, msg := range messages {
		if msg["role"] == "system" || msg["content"] == nil {
			continue
		}
		filteredIdx := len(filteredToOriginal)
		filteredToOriginal = append(filteredToOriginal, originalIdx)
		if msg["role"] == "user" {
			lastTwoUserFiltered = append(lastTwoUserFiltered, filteredIdx)
			if len(lastTwoUserFiltered) > 2 {
				lastTwoUserFiltered = lastTwoUserFiltered[1:]
			}
		}
	}
	isLastTwoUser := func(filteredIdx int) bool {
		for _, idx := range lastTwoUserFiltered {
			if idx == filteredIdx {
				return true
			}
		}
		return false
	}
	filteredIdxOfOriginal := make(map[int]int, len(filteredToOriginal))
	for filteredIdx, originalIdx := range filteredToOriginal {
		filteredIdxOfOriginal[originalIdx] = filteredIdx
	}
	for idx, message := range messages {
		if message["role"] == "system" && cacheSystemMessage {
			clone := cloneMessageMap(message)
			clone["content"] = addCacheControlToContent(message["content"], true)
			messages[idx] = clone
			continue
		}
		filteredIdx, hasFiltered := filteredIdxOfOriginal[idx]
		if message["role"] == "user" && cacheConversation && hasFiltered && isLastTwoUser(filteredIdx) {
			clone := cloneMessageMap(message)
			clone["content"] = addCacheControlToContent(message["content"], true)
			messages[idx] = clone
		}
	}
	body["messages"] = messages
	return body
}

func cloneMessageMap(message map[string]any) map[string]any {
	clone := make(map[string]any, len(message))
	for k, v := range message {
		clone[k] = v
	}
	return clone
}
