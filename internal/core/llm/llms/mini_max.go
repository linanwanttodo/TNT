// 文件用途：MiniMax provider（OpenAI 子类，温度钳制到 (0,1] 并去掉不支持的 response_format）。
// 来源：core/llm/llms/MiniMax.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// NewMiniMax 构造 MiniMax provider。
func NewMiniMax(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase:                      "https://api.minimax.io/v1/",
		Model:                        "MiniMax-M2.7",
		UseLegacyCompletionsEndpoint: false,
	}
	o := NewOpenAIWithDefaults("minimax", defaults, options)
	o.ConvertArgsFn = func(self *OpenAI, opts core.CompletionOptions, messages []core.ChatMessage) map[string]any {
		finalOptions := self.DefaultConvertArgs(opts, messages)

		// MiniMax 要求 temperature 落在 (0,1]，零会被拒绝。
		if temp := finalOptions["temperature"]; temp != nil {
			if f, ok := temp.(float64); ok {
				if f <= 0 {
					finalOptions["temperature"] = 0.01
				} else if f > 1 {
					finalOptions["temperature"] = 1.0
				}
			} else if i, ok := temp.(int); ok {
				if i <= 0 {
					finalOptions["temperature"] = 0.01
				} else if i > 1 {
					finalOptions["temperature"] = 1.0
				}
			}
		}

		// MiniMax 不支持 response_format。
		delete(finalOptions, "response_format")
		return finalOptions
	}
	return o
}
