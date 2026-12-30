// 本文件：OpenRouter 适配器（OpenAI 兼容 + Anthropic 模型的缓存断点）。
// 来源：packages/openai-adapters/src/apis/OpenRouter.ts
package apis

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
)

// OpenRouter 附加请求头。
var OpenRouterHeaders = map[string]string{
	"HTTP-Referer":            "https://github.com/linanwanttodo/TNT",
	"X-OpenRouter-Title":      "TNT",
	"X-OpenRouter-Categories": "ide-extension",
}

// OpenRouterConfig 是 OpenRouter 的额外配置：缓存策略名。
type OpenRouterConfig struct {
	LlmConfig
	CachingStrategy string
}

// OpenRouterApi 复用 OpenAI 适配器并对 Claude 模型加缓存断点。
type OpenRouterApi struct {
	*OpenAIApi
	CachingStrategy string
}

// NewOpenRouterApi 构造 OpenRouter 适配器。
func NewOpenRouterApi(config OpenRouterConfig) *OpenRouterApi {
	if config.APIBase == "" {
		config.APIBase = "https://openrouter.ai/api/v1/"
	}
	headers := map[string]string{}
	for k, v := range OpenRouterHeaders {
		headers[k] = v
	}
	if config.RequestOptions == nil {
		config.RequestOptions = &config_types.RequestOptions{}
	}
	for k, v := range config.RequestOptions.Headers {
		headers[k] = v
	}
	copied := *config.RequestOptions
	copied.Headers = headers
	config.RequestOptions = &copied

	strategy := config.CachingStrategy
	if strategy == "" {
		strategy = "systemAndTools"
	}
	api := &OpenRouterApi{OpenAIApi: NewOpenAIApi(config.LlmConfig), CachingStrategy: strategy}
	api.ChatBodyModifier = func(body ChatCompletionCreateParams) ChatCompletionCreateParams {
		if !strings.Contains(strings.ToLower(body.Model), "claude") {
			return body
		}
		policy := ResolveCachePolicy("openrouter", body.Model, api.APIBase, CachePolicyOptions{})
		if policy.Retention == CacheRetentionNone {
			return body
		}
		ttl := ""
		if policy.Mode == CacheModeExplicit && policy.TtlMs >= 60*60*1000 {
			ttl = "1h"
		}
		ApplyAnthropicCachingToOpenRouterBody(&body, api.CachingStrategy, ttl)
		return body
	}
	return api
}
