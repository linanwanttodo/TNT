// 文件用途：vLLM provider（OpenAI 兼容，自动探测 /models 补全模型与窗口，支持 rerank、不支持 FIM）。
// 来源：core/llm/llms/Vllm.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// Vllm 是 vLLM provider 实例。
type Vllm struct {
	*OpenAI
	userExplicitContextLength bool
	userExplicitModel         bool
}

type vllmRerankItem struct {
	Index          int     `json:"index"`
	RelevanceScore float64 `json:"relevance_score"`
}

type vllmRerankResponse struct {
	Results []vllmRerankItem `json:"results"`
}

// NewVllm 创建 vLLM provider；自动探测场景下异步拉取 /models 补全默认模型与窗口。
func NewVllm(options core.LLMOptions) *Vllm {
	o := NewOpenAIWithDefaults("vllm", OpenAIDefaultOptions(), options)
	v := &Vllm{OpenAI: o}
	v.userExplicitContextLength = options.ContextLength != 0
	v.userExplicitModel = options.Model != ""
	if options.IsFromAutoDetect {
		go v.setupCompletionOptions(context.Background())
	}
	v.RerankFn = v.rerank
	return v
}

// SupportsFim 覆盖为 false：vLLM 不提供 FIM。
func (v *Vllm) SupportsFim() bool { return false }

func (v *Vllm) rerank(_ *OpenAI, ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	hasRerank := false
	for _, path := range v.UseOpenAIAdapterFor {
		if path == "rerank" || path == "*" {
			hasRerank = true
			break
		}
	}
	if !hasRerank {
		return nil, errors.New("vLLM rerank requires OpenAI adapter")
	}

	endpoint, err := v.GetEndpoint("rerank")
	if err != nil {
		return nil, err
	}
	documents := make([]string, len(chunks))
	for i, chunk := range chunks {
		documents[i] = chunk.Content
	}
	payload, _ := json.Marshal(map[string]any{
		"model":     v.Model,
		"query":     query,
		"documents": documents,
	})
	resp, err := v.fetch(ctx, http.MethodPost, endpoint.String(), v.GetHeaders(), payload)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var results vllmRerankResponse
	if err := json.NewDecoder(resp.Body).Decode(&results); err != nil {
		return nil, err
	}
	if results.Results == nil {
		return nil, fmt.Errorf("vLLM rerank response missing 'results' array. Got: []")
	}
	sort.SliceStable(results.Results, func(i, j int) bool {
		return results.Results[i].Index < results.Results[j].Index
	})
	scores := make([]float64, len(results.Results))
	for i, result := range results.Results {
		scores[i] = result.RelevanceScore
	}
	return scores, nil
}

// setupCompletionOptions 异步查询 /models，用首个模型的 id 与 max_model_len 填充未显式配置的字段。
func (v *Vllm) setupCompletionOptions(ctx context.Context) {
	endpoint, err := v.GetEndpoint("models")
	if err != nil {
		util.GetLogger().Log(fmt.Sprintf("Failed to list models for vLLM: %v", err))
		return
	}
	resp, err := v.fetch(ctx, http.MethodGet, endpoint.String(), v.GetHeaders(), nil)
	if err != nil {
		util.GetLogger().Log(fmt.Sprintf("Failed to list models for vLLM: %v", err))
		return
	}
	defer resp.Body.Close()

	var payload struct {
		Data []struct {
			ID          string          `json:"id"`
			MaxModelLen json.RawMessage `json:"max_model_len"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		util.GetLogger().Log(fmt.Sprintf("Failed to list models for vLLM: %v", err))
		return
	}
	if len(payload.Data) == 0 {
		return
	}
	data := payload.Data[0]
	if !v.userExplicitModel {
		v.Model = data.ID
		v.CompletionOptions.Model = data.ID
	}
	if !v.userExplicitContextLength {
		if parsed, ok := parseVllmInt(data.MaxModelLen); ok {
			v.ContextLengthValue = parsed
		}
	}
}

func parseVllmInt(raw json.RawMessage) (int, bool) {
	if len(raw) == 0 {
		return 0, false
	}
	var num int
	if err := json.Unmarshal(raw, &num); err == nil {
		return num, true
	}
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		var parsed int
		if _, err := fmt.Sscanf(str, "%d", &parsed); err == nil {
			return parsed, true
		}
	}
	return 0, false
}
