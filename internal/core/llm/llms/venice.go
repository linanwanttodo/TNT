// 文件用途：Venice AI provider，OpenAI 兼容；无 adapter，显式声明空委托集合。
// 来源：core/llm/llms/Venice.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// Venice 是 venice provider 实例。
type Venice struct {
	*OpenAI
}

// NewVenice 创建 Venice 实例。
func NewVenice(options core.LLMOptions) *Venice {
	defaults := core.LLMOptions{APIBase: "https://api.venice.ai/api/v1/"}
	o := NewOpenAIWithDefaults("venice", defaults, options)
	o.UseOpenAIAdapterFor = []string{}
	// shortcut: TS 会把 options.venice_parameters 透传到请求体，
	// core.CompletionOptions 暂无对应字段，等 core 类型补齐后接入。
	o.ConvertArgsFn = func(o *OpenAI, options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
		return o.defaultConvertArgs(options, messages)
	}
	return &Venice{OpenAI: o}
}
