// 文件用途：OpenCode Zen provider，OpenAI 兼容壳，请求走 adapter（含 x-opencode-session 头）。
// 来源：core/llm/llms/OpenCode.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// OpenCode 是 opencode provider 实例。
type OpenCode struct {
	*OpenAI
}

// NewOpenCode 创建 OpenCode 实例。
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
