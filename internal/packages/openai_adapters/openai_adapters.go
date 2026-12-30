// 本文件：按 provider 构造对应的 LLM 适配器（openai-adapters 的公共入口）。
// 来源：packages/openai-adapters/src/index.ts
package openai_adapters

import (
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/util"
)

func openAICompatible(apiBase string, config LLMConfig) apis.BaseLlmApi {
	apiConfig := config.toAPIConfig()
	if apiConfig.APIBase == "" {
		apiConfig.APIBase = apiBase
	}
	return apis.NewOpenAIApi(apiConfig)
}

// isHuggingFaceOpenAICompatible 判断 HuggingFace 端点是否走 OpenAI 兼容路由。
func isHuggingFaceOpenAICompatible(url string) bool {
	if url == "" {
		return false
	}
	normalized := strings.ToLower(url)
	patterns := []string{
		"/v1/", "/openai/", "/v1/chat/completions", "/v1/completions", "/v1/embeddings", "/v1/models",
	}
	for _, pattern := range patterns {
		if strings.Contains(normalized, pattern) {
			return true
		}
	}
	return false
}

// openAIProviderBaseURLs 是 index.ts 中直接复用 OpenAIApi 的默认端点表。
var openAIProviderBaseURLs = map[string]string{
	"xAI":              "https://api.x.ai/v1/",
	"zAI":              "https://api.z.ai/api/paas/v4/",
	"voyage":           "https://api.voyageai.com/v1/",
	"mistral":          "https://api.mistral.ai/v1/",
	"deepinfra":        "https://api.deepinfra.com/v1/openai/",
	"vllm":             "http://localhost:8000/v1/",
	"groq":             "https://api.groq.com/openai/v1/",
	"sambanova":        "https://api.sambanova.ai/v1/",
	"text-gen-webui":   "http://127.0.0.1:5000/v1/",
	"cerebras":         "https://api.cerebras.ai/v1/",
	"kindo":            "https://llm.kindo.ai/v1/",
	"msty":             "http://localhost:10000",
	"nvidia":           "https://integrate.api.nvidia.com/v1/",
	"ovhcloud":         "https://oai.endpoints.kepler.ai.cloud.ovh.net/v1/",
	"scaleway":         "https://api.scaleway.ai/v1/",
	"fireworks":        "https://api.fireworks.ai/inference/v1/",
	"together":         "https://api.together.xyz/v1/",
	"ncompass":         "https://api.ncompass.tech/v1",
	"novita":           "https://api.novita.ai/v3/openai",
	"nebius":           "https://api.studio.nebius.ai/v1/",
	"function-network": "https://api.function.network/v1/",
	"tensorix":         "https://api.tensorix.ai/v1/",
	"llama.cpp":        "http://localhost:8000/",
	"llamafile":        "http://localhost:8000/",
	"lmstudio":         "http://localhost:1234/",
}

// llama.cpp 与 llamafile 共用同一端点。
func openAICompatibleBaseURL(provider string) (string, bool) {
	if provider == "llama.cpp" || provider == "llamafile" {
		return "http://localhost:8000/", true
	}
	base, ok := openAIProviderBaseURLs[provider]
	return base, ok
}

func createAiSdkAPIForProvider(config LLMConfig, provider string) apis.BaseLlmApi {
	if config.Model == "" {
		return nil
	}
	apiConfig := config.toAPIConfig()
	apiConfig.Provider = "ai-sdk"
	apiConfig.Model = provider + "/" + config.Model
	api, err := apis.NewAiSdkApi(apiConfig)
	if err != nil {
		return nil
	}
	return api
}

// ConstructLlmAPI 按 provider 构造适配器；未知 provider 或原生 HuggingFace 端点返回 nil。
func ConstructLlmAPI(config LLMConfig) apis.BaseLlmApi {
	if os.Getenv("TNT_USE_AI_SDK") != "" {
		if config.Provider == "openai" || config.Provider == "anthropic" {
			if api := createAiSdkAPIForProvider(config, config.Provider); api != nil {
				return api
			}
		}
	}

	apiConfig := config.toAPIConfig()
	switch config.Provider {
	case "openai":
		return apis.NewOpenAIApi(apiConfig)
	case "azure":
		api, err := apis.NewAzureApi(apiConfig)
		if err != nil {
			return nil
		}
		return api
	case "bedrock":
		api, err := apis.NewBedrockApi(apiConfig)
		if err != nil {
			return nil
		}
		return api
	case "cohere":
		return apis.NewCohereApi(apiConfig)
	case "cometapi":
		return apis.NewCometAPIApi(apiConfig)
	case "askSage":
		return apis.NewAskSageApi(apiConfig)
	case "anthropic":
		return apis.NewAnthropicApi(apis.AnthropicConfig{
			LlmConfig:       apiConfig,
			CachingStrategy: apis.CachingStrategyName(config.CachingStrategy),
		})
	case "gemini":
		return apis.NewGeminiApi(apiConfig)
	case "jina":
		return apis.NewJinaApi(apiConfig)
	case "deepseek":
		return apis.NewDeepSeekApi(apiConfig)
	case "moonshot":
		return apis.NewMoonshotApi(apiConfig)
	case "relace":
		return apis.NewRelaceApi(apiConfig)
	case "inception":
		return apis.NewInceptionApi(apiConfig)
	case "watsonx":
		return apis.NewWatsonXApi(apiConfig)
	case "vertexai":
		api, err := apis.NewVertexAIApi(apiConfig)
		if err != nil {
			return nil
		}
		return api
	case "llamastack":
		return apis.NewLlamastackApi(apiConfig)
	case "minimax":
		return apis.NewMiniMaxApi(apiConfig)
	case "openrouter":
		return apis.NewOpenRouterApi(apis.OpenRouterConfig{
			LlmConfig:       apiConfig,
			CachingStrategy: config.CachingStrategy,
		})
	case "opencode":
		return apis.NewOpenCodeApi(apiConfig, "")
	case "clawrouter":
		return apis.NewClawRouterApi(apiConfig)
	case "ollama":
		// OpenAI 兼容端点需要 /v1 后缀；核心层会用自己的 Ollama 端点覆盖。
		if config.APIBase != "" {
			apiConfig.APIBase = util.AppendPathToUrlIfNotPresent(config.APIBase, "v1")
		} else {
			apiConfig.APIBase = "http://localhost:11434/v1/"
		}
		return apis.NewOllamaApi(apiConfig)
	case "mock":
		return apis.NewMockApi()
	case "huggingface-inference-api":
		// 只有 OpenAI 兼容路由才走 openai 适配器；原生端点由核心层处理。
		if config.APIBase != "" && isHuggingFaceOpenAICompatible(config.APIBase) {
			return openAICompatible(config.APIBase, config)
		}
		return nil
	case "ai-sdk":
		api, err := apis.NewAiSdkApi(apiConfig)
		if err != nil {
			return nil
		}
		return api
	default:
		if base, ok := openAICompatibleBaseURL(config.Provider); ok {
			return openAICompatible(base, config)
		}
		return nil
	}
}
