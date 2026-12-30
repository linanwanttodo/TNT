// 文件用途：NVIDIA NIM provider，OpenAI 兼容，停止词上限 4，专用 embeddings 请求体。
// 来源：core/llm/llms/Nvidia.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/linanwanttodo/TNT/internal/core"
)

// Nvidia 是 nvidia provider 实例。
type Nvidia struct {
	*OpenAI
}

// NewNvidia 创建 Nvidia 实例。
func NewNvidia(options core.LLMOptions) *Nvidia {
	defaults := core.LLMOptions{
		APIBase:                      "https://integrate.api.nvidia.com/v1/",
		UseLegacyCompletionsEndpoint: false,
		MaxEmbeddingBatchSize:        96,
	}
	o := NewOpenAIWithDefaults("nvidia", defaults, options)
	// Starcoder 2 的 stop 数量上限是 4。
	o.MaxStopWords = ptr(4)
	o.EmbedFn = func(o *OpenAI, ctx context.Context, chunks []string) ([][]float64, error) {
		body := map[string]any{
			"input":      chunks,
			"model":      o.Model,
			"input_type": "passage",
			"truncate":   "END",
		}
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		headers := map[string]string{
			"Authorization": "Bearer " + o.APIKey,
			"Content-Type":  "application/json",
		}
		resp, err := o.fetch(ctx, http.MethodPost, o.APIBase+"embeddings", headers, payload)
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
	return &Nvidia{OpenAI: o}
}
