// 文件用途：Hugging Face TEI（Text Embeddings Inference）嵌入/重排 provider，构造时异步拉取 /info。
// 来源：core/llm/llms/HuggingFaceTEI.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

// TEIEmbedErrorResponse 是 TEI 嵌入接口的错误负载。
type TEIEmbedErrorResponse struct {
	Error     string `json:"error"`
	ErrorType string `json:"error_type"`
}

// TEIEmbedError 把 TEI 的错误负载整体序列化进错误消息。
type TEIEmbedError struct {
	Response TEIEmbedErrorResponse
}

// Error 实现 error。
func (e *TEIEmbedError) Error() string {
	data, _ := json.Marshal(e.Response)
	return string(data)
}

// TEIInfoResponse 是 TEI /info 的响应。
type TEIInfoResponse struct {
	ModelID    string `json:"model_id"`
	ModelSHA   string `json:"model_sha"`
	ModelDtype string `json:"model_dtype"`
	ModelType  struct {
		Embedding struct {
			Pooling string `json:"pooling"`
		} `json:"embedding"`
	} `json:"model_type"`
	MaxConcurrentRequests int    `json:"max_concurrent_requests"`
	MaxInputLength        int    `json:"max_input_length"`
	MaxBatchTokens        int    `json:"max_batch_tokens"`
	MaxBatchRequests      int    `json:"max_batch_requests"`
	MaxClientBatchSize    int    `json:"max_client_batch_size"`
	AutoTruncate          bool   `json:"auto_truncate"`
	TokenizationWorkers   int    `json:"tokenization_workers"`
	Version               string `json:"version"`
	SHA                   string `json:"sha"`
	DockerLabel           string `json:"docker_label"`
}

// HuggingFaceTEIEmbeddingsProvider 是 TEI 嵌入 provider。
type HuggingFaceTEIEmbeddingsProvider struct {
	llm.BaseLLM
	mu sync.Mutex // 保护构造后异步写入的 Model / MaxEmbeddingBatchSize
}

// NewHuggingFaceTEIEmbeddingsProvider 构造 TEI provider 并异步请求 /info（失败只记日志）。
func NewHuggingFaceTEIEmbeddingsProvider(options llm.LLMOptions) *HuggingFaceTEIEmbeddingsProvider {
	if options.APIBase == "" {
		options.APIBase = "http://localhost:8080"
	}
	if options.Model == "" {
		options.Model = "tei"
	}
	p := &HuggingFaceTEIEmbeddingsProvider{BaseLLM: llm.NewBaseLLM("huggingface-tei", options)}
	p.EmbedHook = p.embed
	p.RerankHook = p.rerank
	go func() {
		response, err := p.DoInfoRequest(context.Background())
		if err != nil {
			fmt.Println("Failed to fetch info from HuggingFace TEI Embeddings Provider:", err)
			return
		}
		p.mu.Lock()
		p.Model = response.ModelID
		p.MaxEmbeddingBatchSize = response.MaxClientBatchSize
		p.mu.Unlock()
	}()
	return p
}

func (p *HuggingFaceTEIEmbeddingsProvider) embed(ctx context.Context, batch []string) ([][]float64, error) {
	headers := map[string]string{"Content-Type": "application/json"}
	if p.APIKey != "" {
		headers["Authorization"] = "Bearer " + p.APIKey
	}
	base, err := url.Parse(ensureTrailingSlash(p.APIBase))
	if err != nil {
		return nil, err
	}
	endpoint := base.ResolveReference(&url.URL{Path: "embed"}).String()
	resp, err := p.Fetch(ctx, "POST", endpoint, encodeJSON(map[string]any{"inputs": batch}), headers)
	if err != nil {
		return nil, err
	}
	if !okResponse(resp) {
		text, _ := responseText(resp)
		var teiError TEIEmbedErrorResponse
		if json.Unmarshal([]byte(text), &teiError) == nil && (teiError.ErrorType != "" || teiError.Error != "") {
			return nil, &TEIEmbedError{Response: teiError}
		}
		return nil, errors.New(text)
	}
	data, err := responseText(resp)
	if err != nil {
		return nil, err
	}
	var out [][]float64
	if err := json.Unmarshal([]byte(data), &out); err != nil {
		return nil, err
	}
	return out, nil
}

// DoInfoRequest 请求 TEI 的 /info 接口。
func (p *HuggingFaceTEIEmbeddingsProvider) DoInfoRequest(ctx context.Context) (TEIInfoResponse, error) {
	base, err := url.Parse(ensureTrailingSlash(p.APIBase))
	if err != nil {
		return TEIInfoResponse{}, err
	}
	endpoint := base.ResolveReference(&url.URL{Path: "info"}).String()
	resp, err := p.Fetch(ctx, "GET", endpoint, nil, nil)
	if err != nil {
		return TEIInfoResponse{}, err
	}
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return TEIInfoResponse{}, errors.New(text)
	}
	text, err := responseText(resp)
	if err != nil {
		return TEIInfoResponse{}, err
	}
	var info TEIInfoResponse
	if err := json.Unmarshal([]byte(text), &info); err != nil {
		return TEIInfoResponse{}, err
	}
	return info, nil
}

func (p *HuggingFaceTEIEmbeddingsProvider) rerank(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	headers := map[string]string{"Content-Type": "application/json"}
	if p.APIKey != "" {
		headers["Authorization"] = "Bearer " + p.APIKey
	}
	base, err := url.Parse(ensureTrailingSlash(p.APIBase))
	if err != nil {
		return nil, err
	}
	endpoint := base.ResolveReference(&url.URL{Path: "rerank"}).String()
	texts := make([]string, len(chunks))
	for i, chunk := range chunks {
		texts[i] = chunk.Content
	}
	body := map[string]any{
		"query":                query,
		"return_text":          false,
		"raw_scores":           false,
		"texts":                texts,
		"truncation_direction": "Right",
		"truncate":             true,
	}
	resp, err := p.Fetch(ctx, "POST", endpoint, encodeJSON(body), headers)
	if err != nil {
		return nil, err
	}
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return nil, errors.New(text)
	}
	data, err := responseText(resp)
	if err != nil {
		return nil, err
	}
	var results []map[string]any
	if err := json.Unmarshal([]byte(data), &results); err != nil {
		return nil, err
	}
	// 按 index 还原原始顺序后取回 score。
	sort.SliceStable(results, func(i, j int) bool {
		return number(results[i]["index"]) < number(results[j]["index"])
	})
	scores := make([]float64, len(results))
	for i, result := range results {
		scores[i] = number(result["score"])
	}
	return scores, nil
}

// ensureTrailingSlash 保证 apiBase 以 "/" 结尾，供 ResolveReference 拼接子路径。
func ensureTrailingSlash(base string) string {
	if base == "" {
		return base
	}
	if !strings.HasSuffix(base, "/") {
		return base + "/"
	}
	return base
}
