// 文件用途：Relace apply-only provider，OpenAI 兼容壳；声明 prediction 支持与 API key 配置状态。
// 来源：core/llm/llms/Relace.ts
package llms

import (
	"github.com/linanwanttodo/TNT/internal/core"
	corellm "github.com/linanwanttodo/TNT/internal/core/llm"
)

// Relace 是 relace provider 实例。
type Relace struct {
	*OpenAI
}

// NewRelace 创建 Relace 实例。
func NewRelace(options core.LLMOptions) *Relace {
	defaults := core.LLMOptions{APIBase: "https://instantapply.endpoint.relace.run/v1/"}
	o := NewOpenAIWithDefaults("relace", defaults, options)
	o.UseOpenAIAdapterFor = []string{"*"}
	o.SupportsPredictionFn = func(o *OpenAI, model string) bool { return true }
	o.statusHook = func() core.LLMConfigurationStatuses {
		if o.APIKey == "" {
			return corellm.LLMConfigurationStatusMissingAPIKey
		}
		return corellm.LLMConfigurationStatusValid
	}
	return &Relace{OpenAI: o}
}
