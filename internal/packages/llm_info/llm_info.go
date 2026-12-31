// Package llm_info 提供内置模型元数据（上下文窗口、输出上限、推荐用途、匹配正则）。
// 用途：聚合全部提供商的模型目录，按模型名查找元数据，并统一解析上下文窗口与输出上限。
// 来源：packages/llm-info/src/index.ts
package llm_info

import "github.com/linanwanttodo/TNT/internal/packages/llm_info/providers"

// AllModelProviders 是全部内置提供商的模型目录。
var AllModelProviders = []ModelProvider{
	providers.OpenAi,
	providers.Gemini,
	providers.Anthropic,
	providers.Mistral,
	providers.Voyage,
	providers.Azure,
	providers.Ollama,
	providers.Vllm,
	providers.Bedrock,
	providers.Cohere,
	providers.CometAPI,
	providers.Inception,
	providers.MiniMax,
	providers.DeepSeek,
	providers.Moonshot,
	providers.XAI,
	providers.ZAI,
}

// AllLlms 是扁平化后带 provider id 的全部模型元数据。
var AllLlms = func() []LlmInfoWithProvider {
	var out []LlmInfoWithProvider
	for _, provider := range AllModelProviders {
		for _, model := range provider.Models {
			out = append(out, LlmInfoWithProvider{LlmInfo: model, Provider: provider.ID})
		}
	}
	return out
}()

// matches 按 TS 语义匹配：声明了正则就用正则（未锚定，等价 RegExp.test），否则精确比较模型名。
func matches(info LlmInfo, model string) bool {
	if info.Regex != nil {
		return info.Regex.MatchString(model)
	}
	return info.Model == model
}

// FindLlmInfo 查找模型元数据；preferProviderID 非空时优先在该提供商内查找。
// 返回 nil 表示未找到（对应 TS 的 undefined）。
func FindLlmInfo(model string, preferProviderID ...string) *LlmInfoWithProvider {
	providers := activeProviders()
	if len(preferProviderID) > 0 && preferProviderID[0] != "" {
		id := preferProviderID[0]
		for _, p := range providers {
			if p.ID != id {
				continue
			}
			for _, llm := range p.Models {
				if matches(llm, model) {
					return &LlmInfoWithProvider{LlmInfo: llm, Provider: id}
				}
			}
			break
		}
	}
	for _, p := range providers {
		for _, llm := range p.Models {
			if matches(llm, model) {
				return &LlmInfoWithProvider{LlmInfo: llm, Provider: p.ID}
			}
		}
	}
	return nil
}

// GetAllRecommendedFor 返回推荐用途包含 useCase 的全部模型。
func GetAllRecommendedFor(useCase UseCase) []LlmInfoWithProvider {
	var out []LlmInfoWithProvider
	for _, p := range activeProviders() {
		for _, llm := range p.Models {
			for _, rec := range llm.RecommendedFor {
				if rec == useCase {
					out = append(out, LlmInfoWithProvider{LlmInfo: llm, Provider: p.ID})
					break
				}
			}
		}
	}
	return out
}

// DEFAULT_CONTEXT_LENGTH 是未声明模型、也未配置时所有层共用的窗口规划默认值。
// 这是规划默认值而非硬上限：用户配置的 contextLength 永远优先。
const DEFAULT_CONTEXT_LENGTH = 200_000

// DEFAULT_OLLAMA_CONTEXT_LENGTH 是本地 Ollama 模型在无配置、无探测结果时的窗口下限。
const DEFAULT_OLLAMA_CONTEXT_LENGTH = 8192

// DEFAULT_MAX_OUTPUT_TOKENS 是未知模型在窗口未知前的输出上限。
const DEFAULT_MAX_OUTPUT_TOKENS = 128_000

// DefaultMaxOutputTokens 为未声明输出上限的模型给出默认输出预算：窗口的一半，上限 128k，下限 1024。
func DefaultMaxOutputTokens(contextLength int) int {
	if contextLength <= 0 {
		return DEFAULT_MAX_OUTPUT_TOKENS
	}
	half := contextLength / 2
	if half > DEFAULT_MAX_OUTPUT_TOKENS {
		half = DEFAULT_MAX_OUTPUT_TOKENS
	}
	if half < 1024 {
		half = 1024
	}
	return half
}

// ModelCapabilityInput 是解析模型能力时的输入。
type ModelCapabilityInput struct {
	Provider string
	Model    string
	// ContextLength 是用户配置的窗口，优先于目录；0 表示未配置。
	ContextLength int
	// MaxTokens 是用户配置的输出上限，优先于目录；0 表示未配置。
	MaxTokens int
	// DefaultContextLength 是设置层的未知窗口默认值，低于模型级配置。
	DefaultContextLength int
	OllamaContextLength  int
}

// ModelCapabilities 是解析出的窗口与输出上限及是否来自用户/目录。
type ModelCapabilities struct {
	ContextLength        int
	MaxOutputTokens      int
	ContextLengthKnown   bool
	MaxOutputTokensKnown bool
}

func positive(value int) int {
	if value > 0 {
		return value
	}
	return 0
}

// ResolveModelCapabilities 按统一优先级解析模型能力：
// 用户模型配置 > 内置目录 > 设置默认 > 共享未知模型默认。
func ResolveModelCapabilities(input ModelCapabilityInput) ModelCapabilities {
	var info *LlmInfoWithProvider
	if input.Model != "" {
		info = FindLlmInfo(input.Model, input.Provider)
	}
	userContext := positive(input.ContextLength)
	catalogueContext := 0
	if info != nil {
		catalogueContext = positive(info.ContextLength)
	}
	contextLength := userContext
	if contextLength == 0 {
		contextLength = catalogueContext
	}
	if contextLength == 0 {
		if input.Provider == "ollama" {
			contextLength = positive(input.OllamaContextLength)
			if contextLength == 0 {
				contextLength = DEFAULT_OLLAMA_CONTEXT_LENGTH
			}
		} else {
			contextLength = positive(input.DefaultContextLength)
			if contextLength == 0 {
				contextLength = DEFAULT_CONTEXT_LENGTH
			}
		}
	}

	userMax := positive(input.MaxTokens)
	catalogueMax := 0
	if info != nil {
		catalogueMax = positive(info.MaxCompletionTokens)
	}
	maxOutputTokens := userMax
	if maxOutputTokens == 0 {
		maxOutputTokens = catalogueMax
	}
	if maxOutputTokens == 0 {
		maxOutputTokens = DefaultMaxOutputTokens(contextLength)
	}

	return ModelCapabilities{
		ContextLength:        contextLength,
		MaxOutputTokens:      maxOutputTokens,
		ContextLengthKnown:   userContext != 0 || catalogueContext != 0,
		MaxOutputTokensKnown: userMax != 0 || catalogueMax != 0,
	}
}
