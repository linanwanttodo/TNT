// 文件用途：LLM 层共享常量（默认参数、上下文/裁剪长度、思考预算、配置状态与 next-edit 模型枚举）。
// 来源：core/llm/constants.ts
package llm

import "github.com/linanwanttodo/TNT/internal/packages/llm_info"

// DefaultMaxTokens 是没有窗口可缩放场景（autocomplete、edit）的输出保留值。
const DefaultMaxTokens = 4096

// DefaultTemperature 是默认采样温度。
const DefaultTemperature = 0.5

// DefaultPruningLength 与未知模型窗口保持一致（与 llm_info 的默认上下文长度相同）。
const DefaultPruningLength = llm_info.DEFAULT_CONTEXT_LENGTH

// thinkingBudgetsByEffort 是各思考深度对应的 token 预算（Anthropic 风格）。
var thinkingBudgetsByEffort = map[string]int{
	"minimal": 1024,
	"low":     2048,
	"medium":  8192,
	"high":    16384,
	"xhigh":   32768,
	"max":     65536,
}

// ThinkingBudgetForEffort 返回思考深度的 token 预算，未知深度回退到 16384。
func ThinkingBudgetForEffort(effort string) int {
	if budget, ok := thinkingBudgetsByEffort[effort]; ok {
		return budget
	}
	return 16384
}

// LLMArgs 是默认补全参数。
type LLMArgs struct {
	MaxTokens   int     `json:"maxTokens"`
	Temperature float64 `json:"temperature"`
}

// DefaultArgs 是默认补全参数实例。
var DefaultArgs = LLMArgs{MaxTokens: DefaultMaxTokens, Temperature: DefaultTemperature}

// ProxyURL 是本地代理监听地址。
const ProxyURL = "http://localhost:65433"

// DefaultMaxChunkSize 是分块默认大小（512 减去安全缓冲）。
const DefaultMaxChunkSize = 500

// DefaultMaxBatchSize 是批量默认大小。
const DefaultMaxBatchSize = 64

// LLMConfigurationStatus 枚举 LLM 配置状态。
type LLMConfigurationStatus = string

const (
	// LLMConfigurationStatusValid 表示配置有效。
	LLMConfigurationStatusValid LLMConfigurationStatus = "valid"
	// LLMConfigurationStatusMissingAPIKey 表示缺少 API key（哨兵值，仅用于比较）。
	LLMConfigurationStatusMissingAPIKey LLMConfigurationStatus = ""
	// LLMConfigurationStatusMissingEnvSecret 表示缺少环境变量密钥。
	LLMConfigurationStatusMissingEnvSecret LLMConfigurationStatus = "missing-env-secret"
)

// NextEditModel 枚举 next-edit 模型名。
type NextEditModel = string

const (
	// NextEditModelMercuryCoder 是 mercury-coder。
	NextEditModelMercuryCoder NextEditModel = "mercury-coder"
	// NextEditModelInstinct 是 instinct。
	NextEditModelInstinct NextEditModel = "instinct"
)

// 对 llm_info 的再导出，保持 TS 中 constants 的对外面。
const (
	DefaultContextLength       = llm_info.DEFAULT_CONTEXT_LENGTH
	DefaultOllamaContextLength = llm_info.DEFAULT_OLLAMA_CONTEXT_LENGTH
)

// DefaultMaxOutputTokens 返回未知模型的默认输出上限（见 llm_info）。
func DefaultMaxOutputTokens(contextLength int) int {
	return llm_info.DefaultMaxOutputTokens(contextLength)
}

// ResolveModelCapabilities 解析模型的窗口与输出上限（见 llm_info）。
func ResolveModelCapabilities(input llm_info.ModelCapabilityInput) llm_info.ModelCapabilities {
	return llm_info.ResolveModelCapabilities(input)
}
