// 文件用途：Z.ai（GLM）provider；仅声明注册身份与默认值，所有请求经 OpenAI 适配器。
// 来源：core/llm/llms/zAI.ts
package llms

import (
	"regexp"

	"github.com/linanwanttodo/TNT/internal/core"
)

// supportsThinkingRE 匹配 GLM-4.5 及以上（默认思考并回传 reasoning_content）。
var supportsThinkingRE = regexp.MustCompile(`^glm-(4\.[5-9]|[5-9])`)

// ZAI 是 zAI provider 实例。
type ZAI struct {
	*OpenAI
}

// NewZAI 创建 zAI provider；仅默认思考的 GLM 代次开启 reasoning_content 字段。
func NewZAI(options core.LLMOptions) *ZAI {
	legacy := false
	defaults := core.LLMOptions{
		APIBase:                      "https://api.z.ai/api/paas/v4/",
		UseLegacyCompletionsEndpoint: legacy,
	}
	o := NewOpenAIWithDefaults("zAI", defaults, options)
	o.UseOpenAIAdapterFor = []string{"*"}
	o.SupportsReasoningContentField = supportsThinkingRE.MatchString(o.Model)
	return &ZAI{OpenAI: o}
}
