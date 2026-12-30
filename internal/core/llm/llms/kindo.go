// 文件用途：Kindo provider（OpenAI 子类，附加 kindo 专用请求头）。
// 来源：core/llm/llms/Kindo.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// NewKindo 构造 Kindo provider。
func NewKindo(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "https://llm.kindo.ai/v1/",
		RequestOptions: &core.RequestOptions{
			Headers: map[string]string{
				"kindo-token-transaction-type": "CONTINUE",
			},
		},
	}
	return NewOpenAIWithDefaults("kindo", defaults, options)
}
