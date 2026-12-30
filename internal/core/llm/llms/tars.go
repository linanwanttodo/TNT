// 文件用途：TARS provider，OpenAI 兼容；无 adapter，显式声明空委托集合。
// 来源：core/llm/llms/TARS.ts
package llms

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
)

// TARS 是 tars provider 实例。
type TARS struct {
	*OpenAI
}

// NewTARS 创建 TARS 实例。
func NewTARS(options core.LLMOptions) *TARS {
	defaults := core.LLMOptions{
		APIBase:                      "https://api.router.tetrate.ai/v1",
		Model:                        "gpt-5-mini",
		UseLegacyCompletionsEndpoint: false,
		PromptTemplates: map[string]core.PromptTemplate{
			"edit": templates.OsModelsEditPrompt,
		},
	}
	o := NewOpenAIWithDefaults("tars", defaults, options)
	o.UseOpenAIAdapterFor = []string{}
	return &TARS{OpenAI: o}
}
