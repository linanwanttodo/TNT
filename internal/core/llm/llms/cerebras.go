// 文件用途：Cerebras provider（OpenAI 子类，请求前过滤消息里的 <thinking> 标签并做模型名映射）。
// 来源：core/llm/llms/Cerebras.ts
package llms

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

var cerebrasThinkingTagRE = regexp.MustCompile(`(?is)<thinking>.*?</thinking>`)

var cerebrasModelConversion = map[string]string{
	"qwen-3-coder-480b-free":         "qwen-3-coder-480b",
	"qwen-3-coder-480b":              "qwen-3-coder-480b",
	"qwen-3-235b-a22b-instruct-2507": "qwen-3-235b-a22b-instruct-2507",
	"llama-3.3-70b":                  "llama-3.3-70b",
	"qwen-3-32b":                     "qwen-3-32b",
	"qwen-3-235b-a22b-thinking-2507": "qwen-3-235b-a22b-thinking-2507",
}

// NewCerebras 构造 Cerebras provider。
func NewCerebras(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase:      "https://api.cerebras.ai/v1/",
		MaxStopWords: 4,
	}
	o := NewOpenAIWithDefaults("cerebras", defaults, options)

	// 上下文窗口区分免费版与完整版模型。
	switch o.Model {
	case "qwen-3-coder-480b-free":
		o.ContextLengthValue = 64000
	case "qwen-3-coder-480b":
		o.ContextLengthValue = 128000
	}

	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := cerebrasModelConversion[model]; ok {
			return converted
		}
		return model
	}

	o.ConvertArgsFn = func(self *OpenAI, opts core.CompletionOptions, messages []core.ChatMessage) map[string]any {
		return self.DefaultConvertArgs(opts, filterCerebrasThinkingFromMessages(messages))
	}
	return o
}

func filterCerebrasThinkingTags(content string) string {
	return strings.TrimSpace(cerebrasThinkingTagRE.ReplaceAllString(content, ""))
}

func filterCerebrasThinkingFromMessages(messages []core.ChatMessage) []core.ChatMessage {
	out := make([]core.ChatMessage, len(messages))
	copy(out, messages)
	for i, message := range out {
		if text, ok := message.Content.(string); ok {
			message.Content = filterCerebrasThinkingTags(text)
			out[i] = message
			continue
		}
		parts := messageContentParts(message.Content)
		if parts == nil {
			continue
		}
		changed := false
		for j, part := range parts {
			if part.Type == "text" && part.Text != "" {
				parts[j].Text = filterCerebrasThinkingTags(part.Text)
				changed = true
			}
		}
		if changed {
			message.Content = parts
			out[i] = message
		}
	}
	return out
}
