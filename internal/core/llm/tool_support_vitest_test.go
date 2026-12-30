// toolSupport 的 parity 测试。
// 来源：core/llm/toolSupport.vitest.ts
package llm

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func assertSupport(t *testing.T, provider string, cases map[string]bool) {
	t.Helper()
	fn, ok := ProviderToolSupport[provider]
	if !ok {
		t.Fatalf("provider %q has no entry", provider)
	}
	for model, want := range cases {
		if got := fn(model); got != want {
			t.Errorf("%s(%q) = %v, want %v", provider, model, got, want)
		}
	}
}

func TestProviderToolSupportAnthropic(t *testing.T) {
	assertSupport(t, "anthropic", map[string]bool{
		"claude-3-5-sonnet": true,
		"claude-3.5-haiku":  true,
		"claude-3-7-haiku":  true,
		"claude-3.7-sonnet": true,
		"claude-2":          false,
		"claude-instant":    false,
		"CLAUDE-3-5-sonnet": true,
		"CLAUDE-3.7-haiku":  true,
		"":                  false,
	})
}

func TestProviderToolSupportOpenAI(t *testing.T) {
	assertSupport(t, "openai", map[string]bool{
		"gpt-4":              true,
		"gpt-4-turbo":        true,
		"gpt-4-1106-preview": true,
		"o3":                 true,
		"o3-preview":         true,
		"gemma":              true,
		"gemma3":             true,
		"gemma4":             true,
		"gpt-3.5-turbo":      false,
		"davinci":            false,
		"GPT-4-turbo":        true,
		"O3-preview":         true,
		"Gemma3":             true,
		"Gemma4":             true,
		"":                   false,
		"accounts/fireworks/models/firefunction-v2": true,
		"accounts/fireworks/models/other":           false,
	})
}

func TestProviderToolSupportCohereGeminiBedrockMistral(t *testing.T) {
	assertSupport(t, "cohere", map[string]bool{
		"command-a-vision":     false,
		"command-r":            true,
		"command-a":            true,
		"c4ai-aya-expanse-32b": false,
	})
	assertSupport(t, "gemini", map[string]bool{
		"gemini-pro":     true,
		"gemini-ultra":   true,
		"gpt-4":          false,
		"claude-3":       false,
		"GEMINI-pro":     true,
		"Gemini-2.5-Pro": true,
		"":               false,
	})
	assertSupport(t, "bedrock", map[string]bool{
		"anthropic.claude-3-5-sonnet-20240620-v1:0": true,
		"anthropic.claude-3.5-sonnet-20240620-v1:0": true,
		"anthropic.claude-3-7-sonnet-20240620-v1:0": true,
		"anthropic.claude-3.7-sonnet-20240620-v1:0": true,
		"anthropic.claude-3-5-haiku-20240307-v1:0":  true,
		"anthropic.claude-3.5-haiku-20240620-v1:0":  true,
		"anthropic.claude-3-7-haiku-20240620-v1:0":  true,
		"anthropic.claude-3-5-opus-20240620-v1:0":   true,
		"anthropic.claude-3.7-opus-20240620-v1:0":   true,
		"anthropic.claude-instant-v1":               false,
		"anthropic.titan-text-express-v1":           false,
		"ANTHROPIC.CLAUDE-3-5-SONNET-20240620-v1:0": true,
		"ANTHROPIC.CLAUDE-3.7-SONNET-20240620-v1:0": true,
		"": false,
	})
	assertSupport(t, "mistral", map[string]bool{
		"mistral-large-latest":      true,
		"mistral-small-latest":      true,
		"codestral-latest":          true,
		"ministral-8b-latest":       true,
		"ministral-3b-latest":       true,
		"pixtral-12b-2409":          true,
		"pixtral-large-latest":      true,
		"open-mistral-nemo":         true,
		"devstral-latest":           true,
		"mistral-saba-latest":       false,
		"mistral-embed":             false,
		"mistral-moderation-latest": false,
		"mistral-ocr-latest":        false,
		"open-codestral-mamba":      false,
		"MISTRAL-LARGE-LATEST":      true,
		"CODESTRAL-LATEST":          true,
		"MINISTRAL-8B-LATEST":       true,
		"PIXTRAL-12B-2409":          true,
		"DEVSTRAL-LATEST":           true,
	})
}

func TestProviderToolSupportOllamaAndLMStudio(t *testing.T) {
	assertSupport(t, "ollama", map[string]bool{
		"llama3.1":         true,
		"llama3.2-8b":      true,
		"llama3.3-70b":     true,
		"qwen2":            true,
		"mixtral-8x7b":     true,
		"command-r":        true,
		"command-a":        true,
		"smollm2":          true,
		"hermes3":          true,
		"athene-v2":        true,
		"nemotron-4-340b":  true,
		"llama3-groq":      true,
		"granite3":         true,
		"aya-expanse":      true,
		"firefunction-v2":  true,
		"mistral-7b":       true,
		"devstral-24b":     true,
		"vision":           false,
		"math":             false,
		"guard":            false,
		"mistrallite":      false,
		"mistral-openorca": false,
		"llama2":           false,
		"phi-2":            false,
		"falcon":           false,
		"LLAMA3.1":         true,
		"MIXTRAL-8x7b":     true,
		"VISION":           false,
		"":                 false,
	})

	assertSupport(t, "lmstudio", map[string]bool{
		"llama3.1":                        true,
		"llama3.2-8b":                     true,
		"qwen2":                           true,
		"mixtral-8x7b":                    true,
		"mistral-7b":                      true,
		"Meta-Llama-3.1-8B-Instruct-GGUF": true,
		"Meta-Llama-3.2-3B-Instruct":      true,
		"Qwen2-7B-Instruct":               true,
		"Mixtral-8x7B-Instruct-v0.1":      true,
		"Mistral-7B-Instruct-v0.2":        true,
		"llama-3.1-8b-instruct":           true,
		"vision":                          false,
		"math":                            false,
		"guard":                           false,
		"mistrallite":                     false,
		"mistral-openorca":                false,
		"MistralOpenOrca":                 false,
		"Mistral-OpenOrca-7B":             false,
		"Llama-Vision-Free":               false,
		"Math-Solver-7B":                  false,
		"Guard-Model":                     false,
		"Mistral-Lite":                    false,
		"mistral-lite":                    false,
		"LLAMA3.1":                        true,
		"MIXTRAL-8x7b":                    true,
		"VISION":                          false,
		"META-LLAMA-3.1-8B-INSTRUCT":      true,
		"Qwen2-7B-Instruct-GGUF":          true,
		"":                                false,
	})
}

func TestProviderToolSupportOtherProviders(t *testing.T) {
	assertSupport(t, "xAI", map[string]bool{
		"grok-3":                    true,
		"grok-3-mini":               true,
		"grok-3-fast":               true,
		"grok-4":                    true,
		"grok-4-fast-non-reasoning": true,
		"grok-4-fast-reasoning":     true,
		"Grok-4-Fast":               true,
	})
	assertSupport(t, "novita", map[string]bool{
		"deepseek/deepseek-r1-0528":          true,
		"deepseek/deepseek-r1-turbo":         true,
		"deepseek/deepseek-v3-0324":          true,
		"deepseek/deepseek-v3-turbo":         true,
		"meta-llama/llama-3.3-70b-instruct":  true,
		"qwen/qwen-2.5-72b-instruct":         true,
		"zai-org/glm-4.5":                    true,
		"moonshotai/kimi-k2-instruct":        true,
		"qwen/qwen3-235b-a22b-instruct-2507": true,
		"openai/gpt-oss-20b":                 true,
		"openai/gpt-oss-120b":                true,
		"deepseek/deepseek-chat":             false,
		"meta-llama/llama-2-7b":              false,
		"qwen/qwen-2.0-7b":                   false,
		"openai/gpt-4":                       false,
		"":                                   false,
	})
	assertSupport(t, "openrouter", map[string]bool{
		"moonshotai/kimi-k2:free":               false,
		"openai/gpt-4o":                         true,
		"anthropic/claude-sonnet-4":             true,
		"google/gemini-2-flash":                 true,
		"google/gemini-3-pro-preview":           true,
		"deepseek/deepseek-r1":                  true,
		"qwen/qwen3-coder-30b":                  true,
		"meta-llama/llama-4-scout":              true,
		"meta-llama/llama-3.2-3b-instruct:free": true,
		"deepseek/deepseek-r1:extended":         true,
		"qwen/qwen3-coder:beta":                 true,
		"unknown/random-model":                  false,
		"some-provider/vision-model":            false,
		"some/vision-model":                     false,
		"some/math-model":                       false,
		"some/guard-model":                      false,
		"":                                      false,
	})
	assertSupport(t, "clawrouter", map[string]bool{
		"blockrun/auto":             true,
		"blockrun/eco":              true,
		"blockrun/premium":          true,
		"blockrun/free":             true,
		"gpt-4o":                    true,
		"claude-3-sonnet":           true,
		"gemini-pro":                true,
		"anthropic/claude-opus-4.6": true,
		"random-model":              false,
		"":                          false,
	})
	if _, ok := ProviderToolSupport["non-existent"]; ok {
		t.Fatal("non-existent provider should not be present")
	}
}

func TestIsRecommendedAgentModel(t *testing.T) {
	cases := map[string]bool{
		"o1":                     true,
		"o1-preview":             true,
		"o3":                     true,
		"o3-mini":                true,
		"o4":                     true,
		"gpt-5":                  true,
		"gpt-5-turbo":            true,
		"gpt-4":                  false,
		"gpt-4-turbo":            false,
		"deepseek-r1":            true,
		"deepseek-r1-0528":       true,
		"deepseek-reasoner":      true,
		"deepseek-chat":          false,
		"deepseek-coder":         false,
		"gemini-2.5-pro":         true,
		"gemini-2.5-pro-preview": true,
		"gemini-3.1-pro-preview": true,
		"gemini-3-flash-preview": true,
		"gemini-2.5-flash":       false,
		"gemini-3-flash":         false,
		"gemini-2.5":             false,
		"gemini-3":               false,
		"gemini-1.5-pro":         false,
		"gemini-2.0-pro":         false,
		"claude-3-7-sonnet":      true,
		"claude-3.7-sonnet":      true,
		"claude-sonnet-4":        true,
		"claude-4-sonnet":        true,
		"claude-opus-4":          true,
		"claude-4-5":             true,
		"claude-3-5-sonnet":      false,
		"claude-3.5-sonnet":      false,
		"claude-3-7-haiku":       false,
		"claude-3.7-haiku":       false,
		"claude-3-opus":          false,
		"claude-2":               false,
		"grok-code":              true,
		"grok-code-beta":         true,
		"grok-3":                 false,
		"grok-4":                 false,
		"GEMINI-3.1-PRO-PREVIEW": true,
		"CLAUDE-4-SONNET":        true,
		"DEEPSEEK-R1":            true,
		"O3-MINI":                true,
		"Gemini-3.1-Pro-Preview": true,
		"Claude-Opus-4":          true,
		"DeepSeek-Reasoner":      true,
		"":                       false,
		"random-model":           false,
		"test":                   false,
		"gemini-pro":             false,
		"claude-sonnet":          false,
	}
	for model, want := range cases {
		if got := IsRecommendedAgentModel(model); got != want {
			t.Errorf("IsRecommendedAgentModel(%q) = %v, want %v", model, got, want)
		}
	}
}

func TestModelSupportsNativeTools(t *testing.T) {
	trueValue := true
	falseValue := false
	if ModelSupportsNativeTools(core.ModelDescription{
		Provider:     "anthropic",
		Model:        "claude-3-5-sonnet",
		Capabilities: &core.ModelCapability{Tools: &falseValue},
	}) {
		t.Error("explicit capabilities.tools should win over provider heuristic")
	}
	if !ModelSupportsNativeTools(core.ModelDescription{
		Provider:     "openai",
		Model:        "gpt-3.5-turbo",
		Capabilities: &core.ModelCapability{Tools: &trueValue},
	}) {
		t.Error("explicit capabilities.tools=true expected")
	}
	if !ModelSupportsNativeTools(core.ModelDescription{Provider: "openai", Model: "gpt-4"}) {
		t.Error("provider heuristic expected true")
	}
	if ModelSupportsNativeTools(core.ModelDescription{Provider: "unknown", Model: "gpt-4"}) {
		t.Error("unknown provider expected false")
	}
}
