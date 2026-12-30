// 文件用途：ClawRouter provider（OpenAI 子类，支持推理字段并在请求头里标识客户端）。
// 来源：core/llm/llms/ClawRouter.ts
package llms

import (
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
)

// clawRouterVersion 对应 TS 的 process.env.npm_package_version || "unknown"。
func clawRouterVersion() string {
	if v := os.Getenv("npm_package_version"); v != "" {
		return v
	}
	return "unknown"
}

// NewClawRouter 构造 ClawRouter provider。
func NewClawRouter(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase: "http://localhost:1337/v1/",
		Model:   "blockrun/auto",
		PromptTemplates: map[string]core.PromptTemplate{
			"edit": templates.OsModelsEditPrompt,
		},
		UseLegacyCompletionsEndpoint: false,
	}
	o := NewOpenAIWithDefaults("clawrouter", defaults, options)
	falseVal := false
	o.UseLegacyCompletionsEndpoint = &falseVal
	o.SupportsReasoningField = true
	o.SupportsReasoningDetailsField = true
	version := clawRouterVersion()
	o.GetHeadersFn = func(self *OpenAI) map[string]string {
		// 不能递归调用 self.GetHeaders()（会再次进入本钩子），这里按 OpenAI 默认头手工构造。
		headers := map[string]string{"Content-Type": "application/json"}
		if self.APIKey != "" {
			headers["Authorization"] = "Bearer " + self.APIKey
		}
		headers["api-key"] = self.APIKey
		headers["User-Agent"] = "TNT/" + version
		headers["X-TNT-Provider"] = "clawrouter"
		return headers
	}
	return o
}
