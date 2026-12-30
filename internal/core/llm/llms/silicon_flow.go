// 文件用途：SiliconFlow provider，OpenAI 兼容；自带 FIM 与 rerank 端点实现。
// 来源：core/llm/llms/SiliconFlow.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sort"

	"github.com/linanwanttodo/TNT/internal/core"

	"github.com/linanwanttodo/TNT/internal/core/llm/templates"
)

// SiliconFlow 是 siliconflow provider 实例。
type SiliconFlow struct {
	*OpenAI
}

// NewSiliconFlow 创建 SiliconFlow 实例。
func NewSiliconFlow(options core.LLMOptions) *SiliconFlow {
	defaults := core.LLMOptions{
		APIBase:                      "https://api.siliconflow.cn/v1/",
		Model:                        "Qwen/Qwen2.5-Coder-32B-Instruct",
		UseLegacyCompletionsEndpoint: false,
		PromptTemplates: map[string]core.PromptTemplate{
			"edit": templates.OsModelsEditPrompt,
		},
	}
	o := NewOpenAIWithDefaults("siliconflow", defaults, options)
	o.UseOpenAIAdapterFor = []string{}
	o.MaxStopWords = ptr(16)
	o.SupportsFimFn = func(o *OpenAI) bool { return true }

	o.StreamFimFn = func(o *OpenAI, ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error {
		body := map[string]any{
			"model":  options.Model,
			"prompt": prefix,
			"suffix": suffix,
			"stream": true,
		}
		if options.MaxTokens != nil {
			body["max_tokens"] = *options.MaxTokens
		}
		if options.Temperature != nil {
			body["temperature"] = *options.Temperature
		}
		if options.TopP != nil {
			body["top_p"] = *options.TopP
		}
		if options.FrequencyPenalty != nil {
			body["frequency_penalty"] = *options.FrequencyPenalty
		}
		if options.PresencePenalty != nil {
			body["presence_penalty"] = *options.PresencePenalty
		}
		if len(options.Stop) > 0 {
			body["stop"] = options.Stop
		}
		payload, err := json.Marshal(body)
		if err != nil {
			return err
		}
		headers := map[string]string{
			"Content-Type":  "application/json",
			"Accept":        "application/json",
			"Authorization": "Bearer " + o.APIKey,
		}
		resp, err := o.fetch(ctx, http.MethodPost, o.APIBase+"completions", headers, payload)
		if err != nil {
			return err
		}
		return streamSSE(resp, func(data []byte) error {
			text := nestedStringAny(data, "choices", 0, "text")
			if text != "" {
				return emit(text)
			}
			return nil
		})
	}

	o.RerankFn = func(o *OpenAI, ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
		if query == "" || len(chunks) == 0 {
			// 与原实现一致：空查询或空 chunk 直接返回空结果。
			return []float64{}, nil
		}
		documents := make([]string, 0, len(chunks))
		for _, chunk := range chunks {
			documents = append(documents, chunk.Content)
		}
		body := map[string]any{
			"model":     o.Model,
			"query":     query,
			"documents": documents,
		}
		payload, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		headers := map[string]string{
			"Content-Type":  "application/json",
			"Accept":        "application/json",
			"Authorization": "Bearer " + o.APIKey,
		}
		resp, err := o.fetch(ctx, http.MethodPost, o.APIBase+"rerank", headers, payload)
		if err != nil {
			return nil, err
		}
		if !respIsOK(resp) {
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			return nil, errors.New(string(raw))
		}
		var data struct {
			Results []struct {
				Index          int     `json:"index"`
				RelevanceScore float64 `json:"relevance_score"`
			} `json:"results"`
		}
		if err := readJSON(resp, &data); err != nil {
			return nil, err
		}
		sort.SliceStable(data.Results, func(i, j int) bool {
			return data.Results[i].Index < data.Results[j].Index
		})
		out := make([]float64, 0, len(data.Results))
		for _, result := range data.Results {
			out = append(out, result.RelevanceScore)
		}
		return out, nil
	}
	return &SiliconFlow{OpenAI: o}
}

// nestedStringAny 解析 JSON 字节里的嵌套字符串字段。
func nestedStringAny(data []byte, keys ...any) string {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return ""
	}
	return nestedString(root, keys...)
}
