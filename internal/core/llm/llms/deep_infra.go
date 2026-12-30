// 文件用途：DeepInfra provider（OpenAI 兼容聊天 + 自有推理接口嵌入）。
// 来源：core/llm/llms/DeepInfra.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/linanwanttodo/TNT/internal/core"
)

// NewDeepInfra 构造 DeepInfra provider。
func NewDeepInfra(options core.LLMOptions) *OpenAI {
	defaults := core.LLMOptions{
		APIBase:      "https://api.deepinfra.com/v1/openai/",
		MaxStopWords: 16,
	}
	o := NewOpenAIWithDefaults("deepinfra", defaults, options)
	o.EmbedFn = func(self *OpenAI, ctx context.Context, chunks []string) ([][]float64, error) {
		headers := map[string]string{
			"Authorization": "bearer " + self.APIKey,
		}
		body := encodeJSON(map[string]any{"inputs": chunks})
		resp, err := fetchWithClient(ctx, self.HTTPClient, "POST", "https://api.deepinfra.com/v1/inference/"+self.Model, body, headers)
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
			Embeddings [][]float64 `json:"embeddings"`
		}
		if err := json.Unmarshal([]byte(text), &data); err != nil {
			return nil, err
		}
		return data.Embeddings, nil
	}
	return o
}
