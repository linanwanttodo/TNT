// 文件用途：OpenAI 兼容 provider 的请求构造与行为测试。
// 来源：core/llm/llms/OpenAI-compatible.vitest.ts
package llms

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestOpenAICompatibleProviders(t *testing.T) {
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "groq",
		constructor:    NewGroq,
		defaultAPIBase: "https://api.groq.com/openai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "fireworks",
		constructor:    NewFireworks,
		defaultAPIBase: "https://api.fireworks.ai/inference/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:                 "together",
		constructor:                  openAIFromTogether,
		defaultAPIBase:               "https://api.together.xyz/v1/",
		customStreamCompleteEndpoint: "completions",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "deepseek",
		constructor:    NewDeepseek,
		defaultAPIBase: "https://api.deepseek.com/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "openrouter",
		constructor:    openAIFromOpenRouter,
		defaultAPIBase: "https://openrouter.ai/api/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "mistral",
		constructor:    openAIFromMistral,
		defaultAPIBase: "https://api.mistral.ai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "mimo",
		constructor:    NewMimo,
		defaultAPIBase: "https://api.xiaomimimo.com/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "lmstudio",
		constructor:    NewLMStudio,
		defaultAPIBase: "http://localhost:1234/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "cerebras",
		constructor:    NewCerebras,
		defaultAPIBase: "https://api.cerebras.ai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:        "deepinfra",
		constructor:         NewDeepInfra,
		defaultAPIBase:      "https://api.deepinfra.com/v1/openai/",
		customEmbeddingsURL: "https://api.deepinfra.com/v1/inference/text-embedding-ada-002",
		customEmbeddingsHeaders: map[string]string{
			"Authorization": "bearer " + openAITestAPIKey,
		},
		customEmbeddingsBody: `{"inputs": ["Hello", "World"]}`,
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "nvidia",
		constructor:    openAIFromNvidia,
		defaultAPIBase: "https://integrate.api.nvidia.com/v1/",
		customEmbeddingsHeaders: map[string]string{
			"Authorization": "Bearer " + openAITestAPIKey,
			"Content-Type":  "application/json",
		},
		customEmbeddingsBody: `{
			"input": ["Hello", "World"],
			"model": "text-embedding-ada-002",
			"input_type": "passage",
			"truncate": "END"
		}`,
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "sambanova",
		constructor:    openAIFromSambaNova,
		defaultAPIBase: "https://api.sambanova.ai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "scaleway",
		constructor:    openAIFromScaleway,
		defaultAPIBase: "https://api.scaleway.ai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "venice",
		constructor:    openAIFromVenice,
		defaultAPIBase: "https://api.venice.ai/api/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "moonshot",
		constructor:    openAIFromMoonshot,
		defaultAPIBase: "https://api.moonshot.cn/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:                 "novita",
		constructor:                  openAIFromNovita,
		defaultAPIBase:               "https://api.novita.ai/v3/openai/",
		customStreamCompleteEndpoint: "completions",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "siliconflow",
		constructor:    openAIFromSiliconFlow,
		defaultAPIBase: "https://api.siliconflow.cn/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "text-gen-webui",
		constructor:    openAIFromTextGenWebUI,
		defaultAPIBase: "http://localhost:5000/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:        "ncompass",
		constructor:         openAIFromNCompass,
		defaultAPIBase:      "https://api.ncompass.tech/v1/",
		customEmbeddingsURL: "https://api.gcp.ncompass.tech/v1/embeddings",
		customEmbeddingsHeaders: map[string]string{
			"Authorization": "Bearer " + openAITestAPIKey,
			"Content-Type":  "application/json",
		},
		customEmbeddingsBody: `{
			"input": ["Hello", "World"],
			"model": "text-embedding-ada-002"
		}`,
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "nebius",
		constructor:    openAIFromNebius,
		defaultAPIBase: "https://api.studio.nebius.ai/v1/",
	})
	assertOpenAISubclassRequests(t, openAISubclassSpec{
		providerName:   "ovhcloud",
		constructor:    openAIFromOVHcloud,
		defaultAPIBase: "https://oai.endpoints.kepler.ai.cloud.ovh.net/v1/",
	})
}

// 适配器：子类构造函数返回具体类型，统一转换为 *OpenAI。
func openAIFromSambaNova(o core.LLMOptions) *OpenAI   { return NewSambaNova(o).OpenAI }
func openAIFromScaleway(o core.LLMOptions) *OpenAI    { return NewScaleway(o).OpenAI }
func openAIFromVenice(o core.LLMOptions) *OpenAI      { return NewVenice(o).OpenAI }
func openAIFromMoonshot(o core.LLMOptions) *OpenAI    { return NewMoonshot(o).OpenAI }
func openAIFromNovita(o core.LLMOptions) *OpenAI      { return NewNovita(o).OpenAI }
func openAIFromSiliconFlow(o core.LLMOptions) *OpenAI { return NewSiliconFlow(o).OpenAI }
func openAIFromTextGenWebUI(o core.LLMOptions) *OpenAI {
	return NewTextGenWebUI(o).OpenAI
}
func openAIFromNCompass(o core.LLMOptions) *OpenAI { return NewNCompass(o).OpenAI }
func openAIFromNebius(o core.LLMOptions) *OpenAI   { return NewNebius(o).OpenAI }
func openAIFromOVHcloud(o core.LLMOptions) *OpenAI { return NewOVHcloud(o).OpenAI }
