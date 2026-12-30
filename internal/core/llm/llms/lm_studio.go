// 文件用途：LM Studio 本地 provider（OpenAI 兼容）。
// 来源：core/llm/llms/LMStudio.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// NewLMStudio 构造 LM Studio provider。
func NewLMStudio(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "http://localhost:1234/v1/",
	}
	return NewOpenAIWithDefaults("lmstudio", defaults, options)
}
