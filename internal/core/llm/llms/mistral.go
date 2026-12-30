// 文件用途：Mistral provider（OpenAI 兼容，含 codestral FIM 与 API key 自动识别）。
// 来源：core/llm/llms/Mistral.ts
package llms

import (
	"context"
	"net/http"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"

	"github.com/linanwanttodo/TNT/internal/core/llm/templates/edit"
)

var mistralModelConversion = map[string]string{
	"mistral-7b":   "open-mistral-7b",
	"mistral-8x7b": "open-mixtral-8x7b",
}

// Mistral 是 mistral provider 实例。
type Mistral struct {
	*OpenAI
}

// NewMistral 创建 Mistral 实例。
func NewMistral(options core.LLMOptions) *Mistral {
	defaults := core.LLMOptions{
		APIBase: "https://api.mistral.ai/v1/",
		Model:   "codestral-latest",
		PromptTemplates: map[string]core.PromptTemplate{
			"edit": edit.CodestralEditPrompt,
		},
		MaxEmbeddingBatchSize: 128,
	}
	o := NewOpenAIWithDefaults("mistral", defaults, options)
	m := &Mistral{OpenAI: o}

	if strings.Contains(options.Model, "codestral") && !strings.Contains(options.Model, "mamba") {
		apiBase := options.APIBase
		if apiBase == "" {
			apiBase = "https://codestral.mistral.ai/v1/"
		}
		o.APIBase = apiBase
	}
	if o.APIBase != "" && !strings.HasSuffix(o.APIBase, "/") {
		o.APIBase += "/"
	}

	// 未显式指定 apiBase 时，后台按 API key 类型切换 mistral/codestral 端点。
	if options.APIBase == "" {
		go func() {
			keyType := m.autodetectAPIKeyType(context.Background())
			switch keyType {
			case "codestral":
				m.APIBase = "https://codestral.mistral.ai/v1/"
			case "mistral":
				m.APIBase = "https://api.mistral.ai/v1/"
			}
		}()
	}

	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := mistralModelConversion[model]; ok {
			return converted
		}
		return model
	}
	o.ConvertArgsFn = func(o *OpenAI, options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
		body := o.defaultConvertArgs(options, messages)
		if wireMessages, ok := body["messages"].([]map[string]any); ok && len(wireMessages) > 0 {
			last := wireMessages[len(wireMessages)-1]
			if last["role"] == "assistant" {
				last["prefix"] = true
			}
		}
		return body
	}
	o.SupportsFimFn = func(o *OpenAI) bool { return true }
	return m
}

// autodetectAPIKeyType 用 /models 的 401 判断 key 是否为 codestral 专用。
func (m *Mistral) autodetectAPIKeyType(ctx context.Context) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.mistral.ai/v1/models", nil)
	if err != nil {
		return "mistral"
	}
	for k, v := range m.GetHeaders() {
		req.Header.Set(k, v)
	}
	client := m.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return "mistral"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return "codestral"
	}
	return "mistral"
}
