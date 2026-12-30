// 文件用途：text-generation-webui provider，OpenAI 兼容壳。
// 来源：core/llm/llms/TextGenWebUI.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// TextGenWebUI 是 text-gen-webui provider 实例。
type TextGenWebUI struct {
	*OpenAI
}

// NewTextGenWebUI 创建 TextGenWebUI 实例。
func NewTextGenWebUI(options core.LLMOptions) *TextGenWebUI {
	defaults := core.LLMOptions{APIBase: "http://localhost:5000/v1/"}
	o := NewOpenAIWithDefaults("text-gen-webui", defaults, options)
	return &TextGenWebUI{OpenAI: o}
}
