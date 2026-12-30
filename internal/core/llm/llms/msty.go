// 文件用途：Msty provider，复用 Ollama 实现，使用本地 Msty 服务默认端口。
// 来源：core/llm/llms/Msty.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

// Msty 是 msty provider 实例。
type Msty struct {
	*Ollama
}

// NewMsty 创建 Msty 实例。
func NewMsty(options core.LLMOptions) *Msty {
	defaults := core.LLMOptions{
		APIBase: "http://localhost:10000",
		Model:   "codellama-7b",
	}
	opts := mergeLLMOptions(defaults, options)
	o := NewOllama(opts)
	o.ProviderNameValue = "msty"
	return &Msty{Ollama: o}
}
