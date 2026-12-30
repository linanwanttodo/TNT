// 文件用途：Azure OpenAI provider（OpenAI 子类，按 deployment 路由、不支持 prediction）。
// 来源：core/llm/llms/Azure.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// NewAzure 构造 Azure provider。
func NewAzure(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIVersion: "2024-02-15-preview",
		APIType:    "azure-openai",
	}
	o := NewOpenAIWithDefaults("azure", defaults, options)
	if o.Deployment == "" {
		o.Deployment = o.Model
	}
	o.SupportsPredictionFn = func(*OpenAI, string) bool { return false }
	o.UseOpenAIAdapterFor = []string{}
	return o
}
