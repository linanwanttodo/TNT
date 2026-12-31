// 文件用途：OpenAI 兼容 provider 壳，请求走 adapter（含 x-opencode-session 头）。
// 来源：core/llm/llms/OpenCode.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// OpenCode 包装 OpenAI provider 并复用其请求路径。
type OpenCode struct {
	*OpenAI
}

// NewOpenCode 创建 OpenAI 兼容实例。
func NewOpenCode(options core.LLMOptions) *OpenCode {
	defaults := core.LLMOptions{
		APIBase:                      "https://opencode.ai/zen/v1/",
		Model:                        "grok-code",
		UseLegacyCompletionsEndpoint: false,
	}
	o := NewOpenAIWithDefaults("opencode", defaults, options)
	o.UseOpenAIAdapterFor = []string{"*"}
	return &OpenCode{OpenAI: o}
}
