// 文件用途：按 provider/模型名判断原生 tool calling 支持，并识别推荐 agent 模型。
// 来源：core/llm/toolSupport.ts
package llm

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

var (
	gpt459Pattern             = regexp.MustCompile(`^gpt-[4-9]`)
	oSeriesPattern            = regexp.MustCompile(`^o[1-9]`)
	grok39Pattern             = regexp.MustCompile(`grok-[3-9]`)
	gpt49AnywherePattern      = regexp.MustCompile(`gpt-[4-9]`)
	oSeriesWordPattern        = regexp.MustCompile(`\bo[1-9]\b`)
	glm49Pattern              = regexp.MustCompile(`^glm-[4-9]`)
	openrouterSuffixPattern   = regexp.MustCompile(`:(free|extended|beta)$`)
	openrouterOSeriesPattern  = regexp.MustCompile(`^openai/o[1-9]`)
	recommendedMatchers       = buildRecommendedMatchers()
	excludeHyphenPattern      = regexp.MustCompile(`-`)
	claudeVersionOrMinor4Plus = regexp.MustCompile(`3\.7|3-7|(?:^|[^0-9])-[4-9]`)
	minor4PlusPattern         = regexp.MustCompile(`(?:^|[^0-9])-[4-9]`)
)

func buildRecommendedMatchers() [][]*regexp.Regexp {
	return [][]*regexp.Regexp{
		{regexp.MustCompile(`o[134]`)},
		{regexp.MustCompile(`deepseek`), regexp.MustCompile(`r1|reasoner`)},
		{regexp.MustCompile(`gemini`), regexp.MustCompile(`2\.5`), regexp.MustCompile(`pro`)},
		{regexp.MustCompile(`gemini`), regexp.MustCompile(`3\.1-pro|3-flash-preview`)},
		{regexp.MustCompile(`gpt-[5-9]`)},
		{regexp.MustCompile(`gpt-4\.1`)},
		{regexp.MustCompile(`codex`)},
		{regexp.MustCompile(`claude`), regexp.MustCompile(`sonnet`), claudeVersionOrMinor4Plus},
		{regexp.MustCompile(`claude`), regexp.MustCompile(`opus`), minor4PlusPattern},
		{regexp.MustCompile(`grok-code`)},
		{regexp.MustCompile(`grok-[4-9][\.-]\d`)},
		{regexp.MustCompile(`claude`), regexp.MustCompile(`[4-9]-[5-9]`)},
	}
}

func containsAny(text string, parts ...string) bool {
	for _, part := range parts {
		if strings.Contains(text, part) {
			return true
		}
	}
	return false
}

func startsWithAny(text string, prefixes ...string) bool {
	for _, prefix := range prefixes {
		if strings.HasPrefix(text, prefix) {
			return true
		}
	}
	return false
}

// ollamaSupportsTools 是 Ollama 与 LM Studio 共用的家族名启发式。
func ollamaSupportsTools(model string) bool {
	modelName := model
	if index := strings.LastIndex(model, "/"); index >= 0 {
		modelName = model[index+1:]
	}
	lower := strings.ToLower(modelName)

	// Ollama 云端部分模型不支持工具，先于家族名匹配排除。
	if strings.Contains(lower, ":cloud") && startsWithAny(lower,
		"cogito-2.1",
		"deepseek-v3.2",
		"gemini-3-flash-preview",
		"glm-4.6",
		"glm-4.7",
		"glm-5",
		"kimi-k2.5",
		"minimax-m2",
		"minimax-m2.5",
		"minimax-m2.7",
	) {
		return false
	}

	if containsAny(lower, "vision", "math", "guard", "mistrallite", "mistral-openorca") {
		return false
	}
	return containsAny(lower,
		"cogito",
		"llama3.3",
		"qwq",
		"llama3.2",
		"llama3.1",
		"qwen2",
		"qwen3",
		"mixtral",
		"command-r",
		"command-a",
		"smollm2",
		"hermes3",
		"athene-v2",
		"nemotron",
		"llama3-groq",
		"granite3",
		"granite-3",
		"granite4",
		"granite-4",
		"aya-expanse",
		"firefunction-v2",
		"mistral",
		"devstral",
		"exaone",
		"gpt-oss",
		"glm-4",
		"glm-5",
		"deepseek",
		"dolphin",
	)
}

// ProviderToolSupport 是 provider -> 模型名是否支持原生工具调用的映射。
var ProviderToolSupport = map[string]func(model string) bool{
	"anthropic": func(model string) bool {
		if strings.Contains(model, "claude-2") || strings.Contains(model, "claude-instant") {
			return false
		}
		return strings.HasPrefix(strings.ToLower(model), "claude")
	},
	"azure": func(model string) bool {
		lower := strings.ToLower(model)
		return gpt459Pattern.MatchString(lower) || oSeriesPattern.MatchString(lower)
	},
	"openai": func(model string) bool {
		lower := strings.ToLower(model)
		// https://platform.openai.com/docs/guides/function-calling#models-supporting-function-calling
		if gpt459Pattern.MatchString(lower) || oSeriesPattern.MatchString(lower) || strings.HasPrefix(lower, "codex") {
			return true
		}
		// LGAI EXAONE 通过 OpenAI 兼容 API（vLLM）暴露工具调用。
		if strings.Contains(lower, "exaone") {
			return true
		}
		if strings.Contains(lower, "gpt-oss") {
			return true
		}
		// https://ai.google.dev/gemma/docs/capabilities/function-calling
		if strings.HasPrefix(lower, "gemma") {
			return true
		}
		// fireworks-ai https://docs.fireworks.ai/guides/function-calling
		if strings.HasPrefix(model, "accounts/fireworks/models/") {
			switch strings.TrimPrefix(model, "accounts/fireworks/models/") {
			case "llama-v3p1-405b-instruct",
				"llama-v3p1-70b-instruct",
				"qwen2p5-72b-instruct",
				"firefunction-v1",
				"firefunction-v2":
				return true
			default:
				return false
			}
		}
		return false
	},
	"cohere": func(model string) bool {
		lower := strings.ToLower(model)
		if strings.HasPrefix(lower, "command-a-vision") {
			return false
		}
		return strings.HasPrefix(lower, "command")
	},
	"gemini": func(model string) bool {
		return strings.Contains(strings.ToLower(model), "gemini")
	},
	"vertexai": func(model string) bool {
		lower := strings.ToLower(model)
		if strings.Contains(lower, "lite") {
			return false
		}
		return containsAny(lower, "claude", "gemini")
	},
	"xAI": func(model string) bool {
		lower := strings.ToLower(model)
		return grok39Pattern.MatchString(lower) || strings.Contains(lower, "grok-code")
	},
	"bedrock": func(model string) bool {
		if strings.Contains(model, "claude-2") || strings.Contains(model, "claude-instant") {
			return false
		}
		lower := strings.ToLower(model)
		return containsAny(lower,
			"claude",
			"nova-lite",
			"nova-pro",
			"nova-micro",
			"nova-premier",
			"gpt-oss",
			"llama4",
			"llama-4",
			"deepseek",
		)
	},
	"mistral": func(model string) bool {
		lower := strings.ToLower(model)
		// https://docs.mistral.ai/capabilities/function_calling/
		if strings.Contains(lower, "mamba") {
			return false
		}
		return containsAny(lower,
			"devstral",
			"codestral",
			"mistral-large",
			"mistral-small",
			"pixtral",
			"ministral",
			"mistral-nemo",
			"magistral",
		)
	},
	// https://ollama.com/search?c=tools
	"ollama": ollamaSupportsTools,
	"lmstudio": func(model string) bool {
		lower := strings.ToLower(model)
		normalized := excludeHyphenPattern.ReplaceAllString(lower, "")
		exclusions := []string{"vision", "math", "guard", "mistrallite", "mistral-openorca"}
		isExcluded := func(name string) bool {
			for _, part := range exclusions {
				if strings.Contains(name, part) || strings.Contains(name, strings.ReplaceAll(part, "-", "")) {
					return true
				}
			}
			return false
		}
		if isExcluded(lower) || isExcluded(normalized) {
			return false
		}
		// 原始名保留连字符形态（如 command-r），归一化名覆盖 Meta-Llama-3.1 这类 ID。
		return ollamaSupportsTools(model) || ollamaSupportsTools(normalized)
	},
	"sambanova": func(model string) bool {
		lower := strings.ToLower(model)
		return strings.HasPrefix(lower, "meta-llama-3") ||
			containsAny(lower, "llama-4", "deepseek", "gpt", "qwen")
	},
	"inception": func(model string) bool {
		return strings.HasPrefix(strings.ToLower(model), "mercury-2")
	},
	"deepseek": func(model string) bool {
		lower := strings.ToLower(model)
		return lower == "deepseek-reasoner" ||
			lower == "deepseek-chat" ||
			strings.HasPrefix(lower, "deepseek-coder")
	},
	"watsonx": func(model string) bool {
		lower := strings.ToLower(model)
		if strings.Contains(lower, "guard") {
			return false
		}
		return containsAny(lower, "llama-3", "llama-4", "mistral", "codestral", "granite-3", "devstral")
	},
	"openrouter": func(model string) bool {
		// https://openrouter.ai/models?fmt=cards&supported_parameters=tools
		if strings.ToLower(model) == "moonshotai/kimi-k2:free" {
			return false
		}
		baseModel := openrouterSuffixPattern.ReplaceAllString(strings.ToLower(model), "")
		if containsAny(baseModel, "vision", "math", "guard", "mistrallite", "mistral-openorca") {
			return false
		}
		supportedPrefixes := []string{
			"openai/gpt-",
			"openai/codex",
			"anthropic/claude",
			"microsoft/phi-3",
			"google/gemini-flash-1.5",
			"google/gemini-2",
			"google/gemini-3",
			"google/gemma-4",
			"google/gemini-pro",
			"x-ai/grok",
			"qwen/qwen3",
			"qwen/qwen-",
			"cohere/command-r",
			"cohere/command-a",
			"ai21/jamba-1.6",
			"mistralai/mistral",
			"mistralai/ministral",
			"mistralai/codestral",
			"mistralai/mixtral",
			"mistral/ministral",
			"mistral/devstral",
			"mistralai/pixtral",
			"meta-llama/llama-3.3",
			"amazon/nova",
			"deepseek/deepseek-r1",
			"deepseek/deepseek-chat",
			"deepseek/deepseek-v3",
			"deepseek/deepseek-coder",
			"meta-llama/llama-4",
			"all-hands/openhands-lm-32b",
			"lgai-exaone/exaone",
			"moonshotai/kimi",
			"zai-org/glm",
		}
		if startsWithAny(baseModel, supportedPrefixes...) {
			return true
		}
		// OpenAI o-series (o1, o3, o4, ...)
		if openrouterOSeriesPattern.MatchString(baseModel) {
			return true
		}
		specificModels := []string{
			"qwen/qwq-32b",
			"qwen/qwen-2.5-72b-instruct",
			"meta-llama/llama-3.2-3b-instruct",
			"meta-llama/llama-3-8b-instruct",
			"meta-llama/llama-3-70b-instruct",
			"arcee-ai/caller-large",
			"nousresearch/hermes-3-llama-3.1-70b",
			"moonshotai/kimi-k2",
		}
		for _, specific := range specificModels {
			if baseModel == specific {
				return true
			}
		}
		return strings.Contains(baseModel, "llama-3.1")
	},
	"clawrouter": func(model string) bool {
		lower := strings.ToLower(model)
		if strings.HasPrefix(lower, "blockrun/") {
			return true
		}
		if containsAny(lower,
			"claude",
			"sonnet",
			"opus",
			"haiku",
			"gemini",
			"command-r",
			"mistral",
			"mixtral",
			"llama-3.1",
			"llama-3.2",
			"llama-3.3",
			"llama-4",
			"qwen3",
			"qwen-2.5",
			"deepseek",
		) {
			return true
		}
		return gpt49AnywherePattern.MatchString(lower) || oSeriesWordPattern.MatchString(lower)
	},
	"zAI": func(model string) bool {
		return glm49Pattern.MatchString(strings.ToLower(model))
	},
	"moonshot": func(model string) bool {
		lower := strings.ToLower(model)
		if strings.HasPrefix(lower, "kimi") && lower != "kimi-thinking-preview" {
			return true
		}
		return strings.HasPrefix(lower, "moonshot")
	},
	"novita": func(model string) bool {
		lower := strings.ToLower(model)
		exactMatches := []string{
			"deepseek/deepseek-r1-0528",
			"deepseek/deepseek-r1-turbo",
			"deepseek/deepseek-v3-0324",
			"deepseek/deepseek-v3-turbo",
			"meta-llama/llama-3.3-70b-instruct",
			"qwen/qwen-2.5-72b-instruct",
			"zai-org/glm-4.5",
			"moonshotai/kimi-k2-instruct",
		}
		for _, candidate := range exactMatches {
			if lower == candidate {
				return true
			}
		}
		return startsWithAny(lower, "qwen/qwen3", "openai/gpt-oss")
	},
	"ovhcloud": func(model string) bool {
		lower := strings.ToLower(model)
		toolSupportingModels := []string{
			"llama-3.1-8b-instruct",
			"qwen3-32b",
			"qwen3-coder-30b-a3b-instruct",
			"meta-llama-3_3-70b-instruct",
			"deepseek-r1-distill-llama-70b",
			"mistral-small-3.2-24b-instruct-2506",
			"gpt-oss-120b",
			"mistral-nemo-instruct-2407",
			"gpt-oss-20b",
			"qwen2.5-coder-32b-instruct",
		}
		for _, candidate := range toolSupportingModels {
			if lower == candidate {
				return true
			}
		}
		return false
	},
}

// IsRecommendedAgentModel 判断模型是否属于推荐的 agent 模型组合。
func IsRecommendedAgentModel(modelName string) bool {
	lower := strings.ToLower(modelName)
	for _, combo := range recommendedMatchers {
		matched := true
		for _, pattern := range combo {
			if !pattern.MatchString(lower) {
				matched = false
				break
			}
		}
		if matched {
			return true
		}
	}
	return false
}

// ModelSupportsNativeTools 优先采用模型显式 capabilities，再退回 provider 启发式。
func ModelSupportsNativeTools(modelDescription core.ModelDescription) bool {
	if modelDescription.Capabilities != nil && modelDescription.Capabilities.Tools != nil {
		return *modelDescription.Capabilities.Tools
	}
	providerSupport, ok := ProviderToolSupport[modelDescription.Provider]
	if !ok {
		return false
	}
	return providerSupport(modelDescription.Model)
}
