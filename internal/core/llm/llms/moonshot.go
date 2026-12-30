// 文件用途：Moonshot（Kimi）provider，OpenAI 兼容壳，声明 kimi 的 reasoning_content 能力。
// 来源：core/llm/llms/Moonshot.ts
package llms

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"

	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
)

// Moonshot 是 moonshot provider 实例。
type Moonshot struct {
	*OpenAI
}

// NewMoonshot 创建 Moonshot 实例。
func NewMoonshot(options core.LLMOptions) *Moonshot {
	legacy := false
	defaults := core.LLMOptions{
		APIBase: "https://api.moonshot.cn/v1/",
		Model:   "moonshot-v1-8k",
		PromptTemplates: map[string]core.PromptTemplate{
			"edit": templates.OsModelsEditPrompt,
		},
		UseLegacyCompletionsEndpoint: legacy,
	}
	o := NewOpenAIWithDefaults("moonshot", defaults, options)
	o.UseOpenAIAdapterFor = []string{"*"}
	o.MaxStopWords = ptr(16)
	o.SupportsReasoningContentField = strings.HasPrefix(o.Model, "kimi")
	o.SupportsFimFn = func(o *OpenAI) bool { return true }
	return &Moonshot{OpenAI: o}
}
