// 文件用途：NCompass provider，OpenAI 兼容，含模型名映射、SSE 响应头与专用 embeddings 端点。
// 来源：core/llm/llms/NCompass.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/linanwanttodo/TNT/internal/core"
)

var nCompassModelConversion = map[string]string{
	"qwen2.5-coder-7b":  "Qwen/Qwen2.5-Coder-7B-Instruct",
	"qwen2.5-coder:7b":  "Qwen/Qwen2.5-Coder-7B-Instruct",
	"qwen2.5-coder-32b": "Qwen/Qwen2.5-Coder-32B-Instruct",
	"qwen2.5-coder:32b": "Qwen/Qwen2.5-Coder-32B-Instruct",
}

const nCompassEmbeddingsEndpoint = "https://api.gcp.ncompass.tech/v1/embeddings"

// NCompass 是 ncompass provider 实例。
type NCompass struct {
	*OpenAI
}

// NewNCompass 创建 NCompass 实例。
func NewNCompass(options core.LLMOptions) *NCompass {
	defaults := core.LLMOptions{APIBase: "https://api.ncompass.tech/v1/"}
	o := NewOpenAIWithDefaults("ncompass", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := nCompassModelConversion[model]; ok {
			return converted
		}
		return model
	}
	o.ConvertArgsFn = func(o *OpenAI, options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
		body := o.defaultConvertArgs(options, messages)
		body["model"] = o.ConvertModelName(options.Model)
		return body
	}
	o.GetHeadersFn = func(o *OpenAI) map[string]string {
		headers := map[string]string{"Content-Type": "application/json"}
		if o.APIKey != "" {
			headers["Authorization"] = "Bearer " + o.APIKey
		}
		headers["api-key"] = o.APIKey
		headers["Accept"] = "text/event-stream"
		return headers
	}
	o.EmbedFn = func(o *OpenAI, ctx context.Context, chunks []string) ([][]float64, error) {
		body := map[string]any{
			"input": chunks,
			"model": o.Model,
		}
		for k, v := range o.ExtraBodyProperties() {
			body[k] = v
		}
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		headers := map[string]string{
			"Authorization": "Bearer " + o.APIKey,
			"Content-Type":  "application/json",
		}
		resp, err := o.fetch(ctx, http.MethodPost, nCompassEmbeddingsEndpoint, headers, payload)
		if err != nil {
			return nil, err
		}
		if !respIsOK(resp) {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return nil, errors.New(string(raw))
		}
		var data struct {
			Data []struct {
				Embedding []float64 `json:"embedding"`
			} `json:"data"`
		}
		if err := readJSON(resp, &data); err != nil {
			return nil, err
		}
		out := make([][]float64, 0, len(data.Data))
		for _, item := range data.Data {
			out = append(out, item.Embedding)
		}
		return out, nil
	}
	return &NCompass{OpenAI: o}
}
