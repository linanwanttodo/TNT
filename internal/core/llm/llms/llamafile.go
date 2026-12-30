// 文件用途：Llamafile provider（与 llama.cpp 同一协议，仅 provider 名不同）。
// 来源：core/llm/llms/Llamafile.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core/llm"

// Llamafile 是 Llamafile provider。
type Llamafile struct {
	*LlamaCpp
}

// NewLlamafile 构造 Llamafile provider。
func NewLlamafile(options llm.LLMOptions) *Llamafile {
	return &Llamafile{LlamaCpp: newLlamaCppFamily("llamafile", options)}
}
