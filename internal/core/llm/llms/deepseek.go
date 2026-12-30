// 文件用途：DeepSeek provider（OpenAI 子类，声明推理字段/推理强度与 FIM 能力）。
// 来源：core/llm/llms/Deepseek.ts
package llms

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
)

// NewDeepseek 构造 DeepSeek provider。
func NewDeepseek(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "https://api.deepseek.com/",
		Model:   "deepseek-coder",
		PromptTemplates: map[string]core.PromptTemplate{
			"edit": templates.OsModelsEditPrompt,
		},
		UseLegacyCompletionsEndpoint: false,
		MaxStopWords:                 16,
	}
	o := NewOpenAIWithDefaults("deepseek", defaults, options)
	o.SupportsReasoningField = false
	o.SupportsReasoningDetailsField = false
	o.SupportsReasoningContentField = true
	o.SupportsReasoningEffortFn = func(*OpenAI, string) bool { return true }
	o.UseOpenAIAdapterFor = []string{"*"}
	o.SupportsFimFn = func(*OpenAI) bool { return true }
	return o
}
