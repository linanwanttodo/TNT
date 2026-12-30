// 文件用途：Function Network provider（OpenAI 子类，模型名映射 + 自有嵌入接口）。
// 来源：core/llm/llms/FunctionNetwork.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/linanwanttodo/TNT/internal/core"
)

var functionNetworkModelConversion = map[string]string{
	"mistral-7b":   "mistral/mistral-7b-instruct-v0.1",
	"llama3-8b":    "meta/llama-3-8b-instruct",
	"llama3.1-8b":  "meta/llama-3.1-8b-instruct",
	"llama3.1-70b": "meta/llama-3.1-70b-instruct",
	"deepseek-7b":  "thebloke/deepseek-coder-6.7b-instruct-awq",
}

// NewFunctionNetwork 构造 Function Network provider。
func NewFunctionNetwork(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase:               "https://api.function.network/v1/",
		Model:                 "meta/llama-3.1-70b-instruct",
		MaxEmbeddingBatchSize: 128,
	}
	o := NewOpenAIWithDefaults("function-network", defaults, options)
	o.ConvertModelNameFn = func(model string) string {
		if converted, ok := functionNetworkModelConversion[model]; ok {
			return converted
		}
		return model
	}
	o.SupportsFimFn = func(*OpenAI) bool { return false }
	o.SupportsCompletionsFn = func(*OpenAI) bool { return false }
	o.SupportsPrefillFn = func(*OpenAI) bool { return false }
	o.EmbedFn = func(self *OpenAI, ctx context.Context, chunks []string) ([][]float64, error) {
		endpoint, err := self.GetEndpoint("embeddings")
		if err != nil {
			return nil, err
		}
		headers := map[string]string{
			"Authorization": "Bearer " + self.APIKey,
			"Content-Type":  "application/json",
		}
		body := encodeJSON(map[string]any{"input": chunks, "model": self.Model})
		resp, err := fetchWithClient(ctx, self.HTTPClient, "POST", endpoint.String(), body, headers)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if !okResponse(resp) {
			text, _ := responseText(resp)
			return nil, errors.New(text)
		}
		text, err := responseText(resp)
		if err != nil {
			return nil, err
		}
		var data struct {
			Data []struct {
				Embedding []float64 `json:"embedding"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(text), &data); err != nil {
			return nil, err
		}
		out := make([][]float64, len(data.Data))
		for i, item := range data.Data {
			out[i] = item.Embedding
		}
		return out, nil
	}
	return o
}
