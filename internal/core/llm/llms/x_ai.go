// 文件用途：xAI provider（OpenAI 兼容壳，默认 apiBase 为 api.x.ai，不支持 legacy completions）。
// 来源：core/llm/llms/xAI.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// XAI 是 xAI provider 实例。
type XAI struct {
	*OpenAI
}

// NewXAI 创建 xAI provider。
func NewXAI(options core.LLMOptions) *XAI {
	defaults := core.LLMOptions{APIBase: "https://api.x.ai/v1/"}
	return &XAI{OpenAI: NewOpenAIWithDefaults("xAI", defaults, options)}
}

// SupportsCompletions 覆盖为 false：xAI 不提供旧式 completions 端点。
func (x *XAI) SupportsCompletions() bool { return false }
