// 文件用途：Groq provider（OpenAI 子类，模型名兼容映射）。
// 来源：core/llm/llms/Groq.ts
package llms

import "github.com/linanwanttodo/TNT/internal/core"

var groqModelConversion = map[string]string{
	"mistral-8x7b": "mixtral-8x7b-32768",
	"gemma2":       "gemma2-9b-it",
	"llama3-8b":    "llama3-8b-8192",
	"llama3-70b":   "llama3-70b-8192",
	"llama3.1-8b":  "llama-3.1-8b-instant",
	"llama3.2-1b":  "llama-3.2-1b-preview",
	"llama3.2-3b":  "llama-3.2-3b-preview",
	"llama3.2-11b": "llama-3.2-11b-vision-preview",
	"llama3.2-90b": "llama-3.2-90b-vision-preview",
	"llama3.3-70b": "llama-3.3-70b-versatile",
}

// NewGroq 构造 Groq provider。
func NewGroq(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase:      "https://api.groq.com/openai/v1/",
		MaxStopWords: 4,
	}
	o := NewOpenAIWithDefaults("groq", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := groqModelConversion[model]; ok {
			return converted
		}
		return model
	}
	return o
}
