// 本文件：用量归一化、停止原因映射、OpenAI 形状响应构造与自定义 fetch 包装。
// 来源：packages/openai-adapters/src/util.ts
package openai_adapters

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func normalizeUsageValue(usage any) *apis.CompletionUsage {
	if usage == nil {
		return nil
	}
	if typed, ok := usage.(*apis.CompletionUsage); ok {
		if typed == nil {
			return nil
		}
		raw, err := json.Marshal(typed)
		if err != nil {
			return nil
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil
		}
		return apis.NormalizeUsage(m)
	}
	if m, ok := usage.(map[string]any); ok {
		return apis.NormalizeUsage(m)
	}
	raw, err := json.Marshal(usage)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return apis.NormalizeUsage(m)
}

// NormalizeUsage 把各家 provider 的 token 计数折叠成 OpenAI 字段名；
// 未上报的字段留空，避免用 0 覆盖调用方自己的估计。
func NormalizeUsage(usage any) *apis.CompletionUsage {
	return normalizeUsageValue(usage)
}

// FinishReasonFromProvider 把 provider 的停止原因翻成 OpenAI 的说法：
// length 必须保留（截断与正常完成有别）；未知或缺失返回 nil。
func FinishReasonFromProvider(raw any, hasToolCalls ...bool) *string {
	value, ok := raw.(string)
	if !ok || value == "" {
		return nil
	}
	toolCalls := false
	if len(hasToolCalls) > 0 {
		toolCalls = hasToolCalls[0]
	}
	return apis.FinishReasonFromProvider(value, toolCalls)
}

// ChatChunkOptions 是构造流式文本块（chat.completion.chunk）的参数。
type ChatChunkOptions struct {
	Content      *string
	Model        string
	FinishReason *string
	ID           *string
	Usage        *apis.CompletionUsage
}

// ChatChunk 构造一个仅含 assistant 增量文本的流式块；finish_reason 缺省为 null。
func ChatChunk(options ChatChunkOptions) apis.ChatCompletionChunk {
	id := ""
	if options.ID != nil {
		id = *options.ID
	}
	return apis.ChatCompletionChunk{
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta: apis.ChatCompletionDelta{
				Content: options.Content,
				Role:    "assistant",
			},
			// 未真正结束前保持 null：默认成 stop 会把 length 截断伪装成正常完成。
			FinishReason: options.FinishReason,
			Index:        0,
			Logprobs:     nil,
		}},
		Usage:   options.Usage,
		Created: time.Now().UnixMilli(),
		ID:      id,
		Model:   options.Model,
		Object:  "chat.completion.chunk",
	}
}

// UsageChatChunkOptions 是构造只带用量的流式块的参数。
type UsageChatChunkOptions struct {
	Model string
	ID    *string
	Usage *apis.CompletionUsage
}

// UsageChatChunk 构造没有 choices、只带 usage 的流式块。
func UsageChatChunk(options UsageChatChunkOptions) apis.ChatCompletionChunk {
	id := ""
	if options.ID != nil {
		id = *options.ID
	}
	return apis.ChatCompletionChunk{
		Choices: []apis.ChatCompletionChunkChoice{},
		Usage:   options.Usage,
		Created: time.Now().UnixMilli(),
		ID:      id,
		Model:   options.Model,
		Object:  "chat.completion.chunk",
	}
}

// ChatChunkFromDeltaOptions 是直接用 delta 构造流式块的参数。
type ChatChunkFromDeltaOptions struct {
	Delta        apis.ChatCompletionDelta
	Model        string
	FinishReason *string
	ID           *string
	Usage        *apis.CompletionUsage
}

// ChatChunkFromDelta 用给定的 delta 构造流式块；finish_reason 缺省为 null。
func ChatChunkFromDelta(options ChatChunkFromDeltaOptions) apis.ChatCompletionChunk {
	id := ""
	if options.ID != nil {
		id = *options.ID
	}
	return apis.ChatCompletionChunk{
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta:        options.Delta,
			FinishReason: options.FinishReason,
			Index:        0,
			Logprobs:     nil,
		}},
		Usage:   options.Usage,
		Created: time.Now().UnixMilli(),
		ID:      id,
		Model:   options.Model,
		Object:  "chat.completion.chunk",
	}
}

// ChatCompletionOptions 是构造非流式对话补全响应的参数。
type ChatCompletionOptions struct {
	Content      *string
	Model        string
	FinishReason *string
	ID           *string
	Usage        *apis.CompletionUsage
	Index        *int
}

// ChatCompletionResult 构造只有一个候选的非流式对话补全响应；finish_reason 缺省 stop。
func ChatCompletionResult(options ChatCompletionOptions) *apis.ChatCompletion {
	id := ""
	if options.ID != nil {
		id = *options.ID
	}
	finish := "stop"
	if options.FinishReason != nil {
		finish = *options.FinishReason
	}
	index := 0
	if options.Index != nil {
		index = *options.Index
	}
	return &apis.ChatCompletion{
		Choices: []apis.ChatCompletionChoice{{
			FinishReason: &finish,
			Index:        index,
			Logprobs:     nil,
			Message: apis.ChatCompletionMessage{
				Content: options.Content,
				Role:    "assistant",
			},
		}},
		Usage:   options.Usage,
		Created: time.Now().UnixMilli(),
		ID:      id,
		Model:   options.Model,
		Object:  "chat.completion",
	}
}

// EmbeddingOptions 是构造向量化响应的参数。
type EmbeddingOptions struct {
	Data  [][]float64
	Model string
	Usage *apis.EmbeddingUsage
}

// Embedding 构造向量化响应，data 的 index 按下标填充。
func Embedding(options EmbeddingOptions) *apis.CreateEmbeddingResponse {
	usage := apis.EmbeddingUsage{}
	if options.Usage != nil {
		usage = *options.Usage
	}
	data := make([]apis.EmbeddingItem, len(options.Data))
	for i, vector := range options.Data {
		data[i] = apis.EmbeddingItem{Index: i, Embedding: vector, Object: "embedding"}
	}
	return &apis.CreateEmbeddingResponse{
		Data:   data,
		Model:  options.Model,
		Object: "list",
		Usage:  usage,
	}
}

// RerankOptions 是构造重排响应的参数。
type RerankOptions struct {
	Model string
	Data  []float64
	Usage *apis.RerankUsage
}

// Rerank 构造重排响应。
func Rerank(options RerankOptions) *apis.CreateRerankResponse {
	usage := apis.RerankUsage{}
	if options.Usage != nil {
		usage = *options.Usage
	}
	data := make([]apis.CreateRerankItem, len(options.Data))
	for i, score := range options.Data {
		data[i] = apis.CreateRerankItem{Index: i, RelevanceScore: score}
	}
	return &apis.CreateRerankResponse{
		Data:   data,
		Model:  options.Model,
		Object: "list",
		Usage:  usage,
	}
}

// ModelEntry 构造模型条目；ownedBy 缺省为 organization-owner。
func ModelEntry(id string, ownedBy ...string) apis.Model {
	owner := "organization-owner"
	if len(ownedBy) > 0 && ownedBy[0] != "" {
		owner = ownedBy[0]
	}
	return apis.Model{
		ID:      id,
		Object:  "model",
		Created: time.Now().UnixMilli(),
		OwnedBy: owner,
	}
}

// FetchFunc 是自定义 fetch 的函数形状。
type FetchFunc func(req *http.Request) (*http.Response, error)

// CustomFetch 返回带 requestOptions 的 fetch 包装：
// 当 requestOptions.headers 提供自定义 Authorization / x-api-key 时，
// 删掉请求上默认的同名鉴权头，再合并自定义头，避免重复头。
func CustomFetch(requestOptions *config_types.RequestOptions) FetchFunc {
	if os.Getenv("FEATURE_FLAG_DISABLE_CUSTOM_FETCH") != "" {
		return func(req *http.Request) (*http.Response, error) {
			return http.DefaultTransport.RoundTrip(req)
		}
	}

	return func(req *http.Request) (*http.Response, error) {
		cloned := req.Clone(req.Context())
		cloned.Header = req.Header.Clone()
		if requestOptions != nil && len(requestOptions.Headers) > 0 {
			hasCustomAuth := false
			hasCustomXAPIKey := false
			for key := range requestOptions.Headers {
				lower := strings.ToLower(key)
				if lower == "authorization" {
					hasCustomAuth = true
				}
				if lower == "x-api-key" {
					hasCustomXAPIKey = true
				}
			}
			if hasCustomAuth {
				cloned.Header.Del("Authorization")
			}
			if hasCustomXAPIKey {
				cloned.Header.Del("x-api-key")
			}
			for key, value := range requestOptions.Headers {
				cloned.Header.Set(key, value)
			}
		}
		return http.DefaultTransport.RoundTrip(cloned)
	}
}
