// 本文件：LLM 适配器的公共接口与基础的 OpenAI 线协议类型、
// 通用配置、HTTP/SSE 流读取辅助。
// 来源：packages/openai-adapters/src/apis/base.ts
package apis

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/packages/config_types"
	"github.com/linanwanttodo/TNT/internal/packages/fetch"
)

// FimCreateParamsStreaming 是补全中间（fill-in-the-middle）流式请求参数。
type FimCreateParamsStreaming struct {
	CompletionCreateParams
	Suffix string `json:"suffix"`
}

// RerankCreateParams 是重排请求参数。
type RerankCreateParams struct {
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
	Model     string   `json:"model"`
	TopK      *int     `json:"top_k,omitempty"`
}

// CreateRerankItem 是重排结果的一条。
type CreateRerankItem struct {
	RelevanceScore float64 `json:"relevance_score"`
	Index          int     `json:"index"`
}

// RerankUsage 是重排的 token 用量。
type RerankUsage struct {
	TotalTokens int `json:"total_tokens"`
}

// CreateRerankResponse 是重排响应。
type CreateRerankResponse struct {
	Object string             `json:"object"`
	Data   []CreateRerankItem `json:"data"`
	Model  string             `json:"model"`
	Usage  RerankUsage        `json:"usage"`
}

// BaseLlmApi 是各 provider 适配器共同实现的接口。
type BaseLlmApi interface {
	// ChatCompletionNonStream 非流式对话补全。
	ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error)
	// ChatCompletionStream 流式对话补全。
	ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk]
	// CompletionNonStream 非流式文本补全。
	CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error)
	// CompletionStream 流式文本补全。
	CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion]
	// FimStream 流式 FIM 补全。
	FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk]
	// Embed 向量化。
	Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error)
	// Rerank 重排。
	Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error)
	// List 列出模型。
	List(ctx context.Context) ([]Model, error)
}

// CarriesInHistorySystemMessagesProvider 是可选能力：首条之后的 system 消息
// 是否仍能到达 provider（把 system 提到顶层字段并过滤其余 system 的适配器不实现）。
type CarriesInHistorySystemMessagesProvider interface {
	CarriesInHistorySystemMessages(model string) bool
}

// LlmConfig 是适配器构造使用的通用配置（对齐 types.ts 的 schema 字段）。
type LlmConfig struct {
	Provider        string                       `json:"provider" yaml:"provider"`
	APIBase         string                       `json:"apiBase,omitempty" yaml:"apiBase,omitempty"`
	APIKey          string                       `json:"apiKey,omitempty" yaml:"apiKey,omitempty"`
	RequestOptions  *config_types.RequestOptions `json:"requestOptions,omitempty" yaml:"requestOptions,omitempty"`
	UseResponsesAPI *bool                        `json:"useResponsesApi,omitempty" yaml:"useResponsesApi,omitempty"`
	StreamOptions   *bool                        `json:"streamOptions,omitempty" yaml:"streamOptions,omitempty"`
	Env             map[string]string            `json:"env,omitempty" yaml:"env,omitempty"`
	Model           string                       `json:"model,omitempty" yaml:"model,omitempty"`
	ProviderOptions map[string]any               `json:"providerOptions,omitempty" yaml:"providerOptions,omitempty"`
}

// Stream 是流式返回：Ch 逐项吐出，结束后从 Err 读到唯一一条错误（nil 表示正常）。
type Stream[T any] struct {
	Ch  <-chan T
	Err <-chan error
}

// Collect 读完整个流并返回累积结果与错误。
func (s Stream[T]) Collect() ([]T, error) {
	var out []T
	for item := range s.Ch {
		out = append(out, item)
	}
	if s.Err != nil {
		if err := <-s.Err; err != nil {
			return out, err
		}
	}
	return out, nil
}

// Err 只读取流的错误；调用方需要先消费 Ch。
func (s Stream[T]) ReadErr() error {
	if s.Err == nil {
		return nil
	}
	return <-s.Err
}

// 以下为 OpenAI 线协议类型（对应 openai npm SDK 的常用类型）。

// ChatCompletionMessageParam 是请求消息。
type ChatCompletionMessageParam struct {
	Role       string                          `json:"role"`
	Content    any                             `json:"content,omitempty"`
	ToolCalls  []ChatCompletionMessageToolCall `json:"tool_calls,omitempty"`
	ToolCallID string                          `json:"tool_call_id,omitempty"`
	Name       string                          `json:"name,omitempty"`
	// ReasoningContent 是 DeepSeek 等回放的推理内容。
	ReasoningContent *string `json:"reasoning_content,omitempty"`
}

// ChatCompletionMessageToolCall 是消息里的工具调用。
type ChatCompletionMessageToolCall struct {
	ID           string           `json:"id,omitempty"`
	Type         string           `json:"type,omitempty"`
	Function     ToolCallFunction `json:"function"`
	Index        *int             `json:"index,omitempty"`
	ExtraContent map[string]any   `json:"extra_content,omitempty"`
}

// ToolCallFunction 是工具调用里的函数字段。
type ToolCallFunction struct {
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
}

// ChatCompletionTool 是请求里的工具定义。
type ChatCompletionTool struct {
	Type         string                 `json:"type"`
	Function     ChatCompletionFunction `json:"function"`
	CacheControl any                    `json:"cache_control,omitempty"`
}

// ChatCompletionFunction 是工具函数描述。
type ChatCompletionFunction struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
}

// StreamOptions 是流式请求选项。
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage,omitempty"`
}

// ChatCompletionCreateParams 是对话补全请求。
type ChatCompletionCreateParams struct {
	Messages            []ChatCompletionMessageParam `json:"messages"`
	Model               string                       `json:"model"`
	Stream              bool                         `json:"stream,omitempty"`
	StreamOptions       *StreamOptions               `json:"stream_options,omitempty"`
	Temperature         *float64                     `json:"temperature,omitempty"`
	TopP                *float64                     `json:"top_p,omitempty"`
	MaxTokens           *int                         `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int                         `json:"max_completion_tokens,omitempty"`
	Stop                any                          `json:"stop,omitempty"`
	FrequencyPenalty    *float64                     `json:"frequency_penalty,omitempty"`
	PresencePenalty     *float64                     `json:"presence_penalty,omitempty"`
	Tools               []ChatCompletionTool         `json:"tools,omitempty"`
	ToolChoice          any                          `json:"tool_choice,omitempty"`
	ParallelToolCalls   *bool                        `json:"parallel_tool_calls,omitempty"`
	ReasoningEffort     *string                      `json:"reasoning_effort,omitempty"`
	PromptCacheKey      *string                      `json:"prompt_cache_key,omitempty"`
	PromptCacheOptions  any                          `json:"prompt_cache_options,omitempty"`
	Extra               map[string]any               `json:"-"`
}

// MarshalJSON 把 Extra 中的额外字段（extraBodyProperties）并入请求体。
func (p ChatCompletionCreateParams) MarshalJSON() ([]byte, error) {
	type alias ChatCompletionCreateParams
	base, err := json.Marshal(alias(p))
	if err != nil || len(p.Extra) == 0 {
		return base, err
	}
	var merged map[string]any
	if err := json.Unmarshal(base, &merged); err != nil {
		return nil, err
	}
	for k, v := range p.Extra {
		merged[k] = v
	}
	return json.Marshal(merged)
}

// CompletionCreateParams 是文本补全请求。
type CompletionCreateParams struct {
	Model               string   `json:"model"`
	Prompt              any      `json:"prompt,omitempty"`
	MaxTokens           *int     `json:"max_tokens,omitempty"`
	MaxCompletionTokens *int     `json:"max_completion_tokens,omitempty"`
	Temperature         *float64 `json:"temperature,omitempty"`
	TopP                *float64 `json:"top_p,omitempty"`
	FrequencyPenalty    *float64 `json:"frequency_penalty,omitempty"`
	PresencePenalty     *float64 `json:"presence_penalty,omitempty"`
	Stop                any      `json:"stop,omitempty"`
	Stream              bool     `json:"stream,omitempty"`
}

// EmbeddingCreateParams 是向量化请求。
type EmbeddingCreateParams struct {
	Input          any     `json:"input"`
	Model          string  `json:"model"`
	Dimensions     *int    `json:"dimensions,omitempty"`
	EncodingFormat *string `json:"encoding_format,omitempty"`
}

// CompletionUsage 是用量。
type CompletionUsage struct {
	PromptTokens            int                  `json:"prompt_tokens"`
	CompletionTokens        int                  `json:"completion_tokens"`
	TotalTokens             int                  `json:"total_tokens"`
	PromptTokensDetails     *PromptTokensDetails `json:"prompt_tokens_details,omitempty"`
	CompletionTokensDetails *CompletionDetails   `json:"completion_tokens_details,omitempty"`
}

// PromptTokensDetails 是提示侧的缓存/音频细分。
type PromptTokensDetails struct {
	CachedTokens     int `json:"cached_tokens,omitempty"`
	CacheReadTokens  int `json:"cache_read_tokens,omitempty"`
	CacheWriteTokens int `json:"cache_write_tokens,omitempty"`
	AudioTokens      int `json:"audio_tokens,omitempty"`
}

// CompletionDetails 是补全侧细分。
type CompletionDetails struct {
	ReasoningTokens          int `json:"reasoning_tokens,omitempty"`
	AudioTokens              int `json:"audio_tokens,omitempty"`
	AcceptedPredictionTokens int `json:"accepted_prediction_tokens,omitempty"`
	RejectedPredictionTokens int `json:"rejected_prediction_tokens,omitempty"`
}

// ChatCompletionMessage 是响应消息。
type ChatCompletionMessage struct {
	Role             string                          `json:"role"`
	Content          *string                         `json:"content"`
	Refusal          *string                         `json:"refusal,omitempty"`
	ToolCalls        []ChatCompletionMessageToolCall `json:"tool_calls,omitempty"`
	ReasoningContent *string                         `json:"reasoning_content,omitempty"`
}

// ChatCompletionChoice 是响应里的一个候选。
type ChatCompletionChoice struct {
	Index        int                   `json:"index"`
	FinishReason *string               `json:"finish_reason"`
	Logprobs     any                   `json:"logprobs"`
	Message      ChatCompletionMessage `json:"message"`
}

// ChatCompletion 是非流式对话补全响应。
type ChatCompletion struct {
	ID      string                 `json:"id"`
	Object  string                 `json:"object"`
	Created int64                  `json:"created"`
	Model   string                 `json:"model"`
	Choices []ChatCompletionChoice `json:"choices"`
	Usage   *CompletionUsage       `json:"usage,omitempty"`
}

// ChatCompletionDelta 是流式响应里的增量。
type ChatCompletionDelta struct {
	Role             string                          `json:"role,omitempty"`
	Content          *string                         `json:"content,omitempty"`
	ToolCalls        []ChatCompletionMessageToolCall `json:"tool_calls,omitempty"`
	ReasoningContent *string                         `json:"reasoning_content,omitempty"`
	ExtraContent     map[string]any                  `json:"extra_content,omitempty"`
}

// ChatCompletionChunkChoice 是流式响应里的一个候选增量。
type ChatCompletionChunkChoice struct {
	Index        int                 `json:"index"`
	Delta        ChatCompletionDelta `json:"delta"`
	FinishReason *string             `json:"finish_reason"`
	Logprobs     any                 `json:"logprobs,omitempty"`
}

// ChatCompletionChunk 是流式对话补全的一个块。
type ChatCompletionChunk struct {
	ID      string                      `json:"id"`
	Object  string                      `json:"object"`
	Created int64                       `json:"created"`
	Model   string                      `json:"model"`
	Choices []ChatCompletionChunkChoice `json:"choices"`
	Usage   *CompletionUsage            `json:"usage,omitempty"`
}

// CompletionChoice 是文本补全响应的候选。
type CompletionChoice struct {
	Text         string  `json:"text"`
	Index        int     `json:"index"`
	FinishReason *string `json:"finish_reason"`
	Logprobs     any     `json:"logprobs,omitempty"`
}

// Completion 是文本补全响应。
type Completion struct {
	ID      string             `json:"id"`
	Object  string             `json:"object"`
	Created int64              `json:"created"`
	Model   string             `json:"model"`
	Choices []CompletionChoice `json:"choices"`
	Usage   *CompletionUsage   `json:"usage,omitempty"`
}

// EmbeddingItem 是向量化结果的一条。
type EmbeddingItem struct {
	Index     int       `json:"index"`
	Embedding []float64 `json:"embedding"`
	Object    string    `json:"object"`
}

// EmbeddingUsage 是向量化用量。
type EmbeddingUsage struct {
	PromptTokens int `json:"prompt_tokens"`
	TotalTokens  int `json:"total_tokens"`
}

// CreateEmbeddingResponse 是向量化响应。
type CreateEmbeddingResponse struct {
	Object string          `json:"object"`
	Model  string          `json:"model"`
	Data   []EmbeddingItem `json:"data"`
	Usage  EmbeddingUsage  `json:"usage"`
}

// Model 是模型列表条目。
type Model struct {
	ID      string `json:"id"`
	Object  string `json:"object"`
	Created int64  `json:"created"`
	OwnedBy string `json:"owned_by"`
}

// Response 是 OpenAI Responses API 的响应（openaiResponses.ts 使用）。
type Response struct {
	ID     string `json:"id"`
	Object string `json:"object"`
	Model  string `json:"model"`
	Status string `json:"status"`
	Output []any  `json:"output"`
	Usage  any    `json:"usage,omitempty"`
	Error  any    `json:"error,omitempty"`
}

// ---------------------------------------------------------------------------
// HTTP / 请求辅助
// ---------------------------------------------------------------------------

// httpClientFor 按 requestOptions 构造 http.Client（超时、代理、CA、mTLS）。
func httpClientFor(opts *config_types.RequestOptions) (*http.Client, error) {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	client := &http.Client{Transport: transport}
	if opts == nil {
		return client, nil
	}
	if opts.Timeout != nil && *opts.Timeout > 0 {
		client.Timeout = time.Duration(*opts.Timeout * float64(time.Second))
	}
	if opts.Proxy != nil && *opts.Proxy != "" {
		if proxyURL, err := url.Parse(*opts.Proxy); err == nil {
			// 与 TS fetch 一致：显式代理也要遵守 noProxy，命中则直连。
			transport.Proxy = func(req *http.Request) (*url.URL, error) {
				for _, pattern := range append(fetch.GetEnvNoProxyPatterns(), fetch.GetReqOptionsNoProxyPatterns(opts)...) {
					if fetch.PatternMatchesHostname(req.URL.Hostname(), pattern) {
						return nil, nil
					}
				}
				return proxyURL, nil
			}
		}
	}
	tlsConfig := &tls.Config{}
	changed := false
	if opts.VerifySsl != nil && !*opts.VerifySsl {
		tlsConfig.InsecureSkipVerify = true
		changed = true
	}
	if opts.CABundlePath != nil {
		var paths []string
		if opts.CABundlePath.Value != "" {
			paths = append(paths, opts.CABundlePath.Value)
		}
		paths = append(paths, opts.CABundlePath.List...)
		if len(paths) > 0 {
			pool, err := x509.SystemCertPool()
			if err != nil || pool == nil {
				pool = x509.NewCertPool()
			}
			for _, p := range paths {
				if pemData, err := os.ReadFile(p); err == nil {
					pool.AppendCertsFromPEM(pemData)
				}
			}
			tlsConfig.RootCAs = pool
			changed = true
		}
	}
	if opts.ClientCertificate != nil {
		certPEM, err := fetch.GetCertificateContent(opts.ClientCertificate.Cert)
		if err != nil {
			return nil, err
		}
		keyPEM, err := fetch.GetCertificateContent(opts.ClientCertificate.Key)
		if err != nil {
			return nil, err
		}
		keyBytes := []byte(keyPEM)
		if opts.ClientCertificate.Passphrase != nil && *opts.ClientCertificate.Passphrase != "" {
			if block, _ := pem.Decode(keyBytes); block != nil && x509.IsEncryptedPEMBlock(block) {
				decrypted, decErr := x509.DecryptPEMBlock(block, []byte(*opts.ClientCertificate.Passphrase))
				if decErr != nil {
					return nil, decErr
				}
				keyBytes = pem.EncodeToMemory(&pem.Block{Type: block.Type, Bytes: decrypted})
			}
		}
		cert, err := tls.X509KeyPair([]byte(certPEM), keyBytes)
		if err != nil {
			return nil, err
		}
		tlsConfig.Certificates = []tls.Certificate{cert}
		changed = true
	}
	if changed {
		transport.TLSClientConfig = tlsConfig
	}
	return client, nil
}

// applyRequestHeaders 把 requestOptions.headers 合并进请求头；自定义鉴权头优先，
// 存在 Authorization 或 x-api-key 覆盖时不发送默认鉴权头。
func applyRequestHeaders(req *http.Request, opts *config_types.RequestOptions) {
	if opts == nil || len(opts.Headers) == 0 {
		return
	}
	hasCustomAuth := false
	hasCustomXAPIKey := false
	for k := range opts.Headers {
		lk := strings.ToLower(k)
		if lk == "authorization" {
			hasCustomAuth = true
		}
		if lk == "x-api-key" {
			hasCustomXAPIKey = true
		}
	}
	if hasCustomAuth {
		req.Header.Del("Authorization")
	}
	if hasCustomXAPIKey {
		req.Header.Del("x-api-key")
	}
	for k, v := range opts.Headers {
		req.Header.Set(k, v)
	}
}

// doRequest 发送 JSON 请求（合并 extraBodyProperties 与自定义请求头）；响应体由调用方关闭。
func doRequest(ctx context.Context, method, endpoint string, headers map[string]string, body any, opts *config_types.RequestOptions) (*http.Response, error) {
	var reader io.Reader
	if body != nil {
		var raw []byte
		switch v := body.(type) {
		case []byte:
			raw = v
		case string:
			raw = []byte(v)
		default:
			encoded, err := json.Marshal(v)
			if err != nil {
				return nil, err
			}
			raw = encoded
		}
		if opts != nil && len(opts.ExtraBodyProperties) > 0 {
			var merged map[string]any
			if json.Unmarshal(raw, &merged) == nil && merged != nil {
				for k, v := range opts.ExtraBodyProperties {
					merged[k] = v
				}
				if next, err := json.Marshal(merged); err == nil {
					raw = next
				}
			}
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	applyRequestHeaders(req, opts)
	client, err := httpClientFor(opts)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

// decodeJSONResponse 读取响应体并解码到 T；非 2xx 时返回带状态码与响应体的错误。
func decodeJSONResponse[T any](resp *http.Response) (*T, error) {
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("request failed with status %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	return &out, nil
}

// sseMode 区分 SSE 事件流与逐行 JSON 流。
type sseMode int

const (
	sseData sseMode = iota
	sseJSONLines
)

// streamLines 逐行读取响应，按模式解析成 JSON 对象并发送到返回的通道。
// 通道在流结束或 ctx 取消后关闭；错误通过 errCh 返回。
func streamLines(ctx context.Context, resp *http.Response, mode sseMode) Stream[map[string]any] {
	ch := make(chan map[string]any)
	errCh := make(chan error, 1)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		var sendErr error
		defer func() { errCh <- sendErr }()

		reader := bufio.NewReader(resp.Body)
		emit := func(line string) bool {
			line = strings.TrimRight(line, "\r")
			if mode == sseJSONLines {
				if strings.TrimSpace(line) == "" {
					return true
				}
				var data map[string]any
				if err := json.Unmarshal([]byte(line), &data); err != nil {
					sendErr = fmt.Errorf("Malformed JSON sent from server: %s", line)
					return false
				}
				select {
				case ch <- data:
				case <-ctx.Done():
					sendErr = ctx.Err()
					return false
				}
				return true
			}
			if !strings.HasPrefix(line, "data:") {
				return true
			}
			payload := strings.TrimPrefix(line, "data: ")
			if payload == line {
				payload = strings.TrimPrefix(line, "data:")
			}
			payload = strings.TrimSpace(payload)
			if payload == "[DONE]" {
				return true
			}
			if payload == "" {
				return true
			}
			var data map[string]any
			if err := json.Unmarshal([]byte(payload), &data); err != nil {
				sendErr = fmt.Errorf("Malformed JSON sent from server: %s", payload)
				return false
			}
			if errObj, ok := data["error"]; ok && errObj != nil {
				if m, isMap := errObj.(map[string]any); isMap {
					sendErr = fmt.Errorf("Error streaming response: %v", m["message"])
				} else {
					sendErr = fmt.Errorf("Error streaming response: %v", errObj)
				}
				return false
			}
			select {
			case ch <- data:
			case <-ctx.Done():
				sendErr = ctx.Err()
				return false
			}
			return true
		}
		for {
			line, err := reader.ReadString('\n')
			if len(line) > 0 {
				if !emit(strings.TrimSuffix(line, "\n")) {
					return
				}
			}
			if err != nil {
				if errors.Is(err, io.EOF) {
					return
				}
				sendErr = err
				return
			}
			if ctx.Err() != nil {
				sendErr = ctx.Err()
				return
			}
		}
	}()
	return Stream[map[string]any]{Ch: ch, Err: errCh}
}

// streamSSE 读取 SSE 流（data: {...}）。
func streamSSE(ctx context.Context, resp *http.Response) Stream[map[string]any] {
	return streamLines(ctx, resp, sseData)
}

// streamJSON 读取逐行 JSON 流。
func streamJSON(ctx context.Context, resp *http.Response) Stream[map[string]any] {
	return streamLines(ctx, resp, sseJSONLines)
}

// mapStream 把通道泛型转换（供各适配器复用）。
func mapStream[In, Out any](in Stream[In], fn func(In) Out) Stream[Out] {
	out := make(chan Out)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		defer func() { errCh <- sendErr }()
		for item := range in.Ch {
			select {
			case out <- fn(item):
			case <-in.Err:
			}
		}
		if in.Err != nil {
			sendErr = <-in.Err
		}
	}()
	return Stream[Out]{Ch: out, Err: errCh}
}

// errorStream 生成一个立即以 err 结束的空流。
func errorStream[T any](err error) Stream[T] {
	ch := make(chan T)
	close(ch)
	errCh := make(chan error, 1)
	errCh <- err
	return Stream[T]{Ch: ch, Err: errCh}
}

// collectStream 把错误流转为切片返回（用于立即抛错的实现）。
func collectStream[T any](s Stream[T]) ([]T, error) {
	return s.Collect()
}

// ---------------------------------------------------------------------------
// 响应构造与取值辅助（对应 util.ts / util/emptyChatCompletion.ts）
// ---------------------------------------------------------------------------

// ChatChunkOptions 是构造流式块（chat.completion.chunk）的参数。
type ChatChunkOptions struct {
	Content      *string
	Model        string
	FinishReason *string
	ID           *string
	Usage        *CompletionUsage
}

// ChatChunk 构造一个仅含 assistant 增量文本的流式块。
func ChatChunk(opts ChatChunkOptions) ChatCompletionChunk {
	id := ""
	if opts.ID != nil {
		id = *opts.ID
	}
	return ChatCompletionChunk{
		ID:      id,
		Object:  "chat.completion.chunk",
		Created: nowMillis(),
		Model:   opts.Model,
		Usage:   opts.Usage,
		Choices: []ChatCompletionChunkChoice{{
			Index: 0,
			Delta: ChatCompletionDelta{
				Role:    "assistant",
				Content: opts.Content,
			},
			FinishReason: opts.FinishReason,
		}},
	}
}

// UsageChatChunkOptions 是构造只带用量的流式块的参数。
type UsageChatChunkOptions struct {
	Model string
	ID    *string
	Usage *CompletionUsage
}

// UsageChatChunk 构造没有 choices、只带 usage 的流式块。
func UsageChatChunk(opts UsageChatChunkOptions) ChatCompletionChunk {
	id := ""
	if opts.ID != nil {
		id = *opts.ID
	}
	return ChatCompletionChunk{
		ID:      id,
		Object:  "chat.completion.chunk",
		Created: nowMillis(),
		Model:   opts.Model,
		Usage:   opts.Usage,
		Choices: []ChatCompletionChunkChoice{},
	}
}

// ChatCompletionResultOptions 是构造非流式对话补全响应的参数。
type ChatCompletionResultOptions struct {
	Content      *string
	Model        string
	FinishReason *string
	ID           *string
	Usage        *CompletionUsage
	Index        *int
}

// ChatCompletionResult 构造一个只有单个候选的非流式对话补全响应。
func ChatCompletionResult(opts ChatCompletionResultOptions) *ChatCompletion {
	id := ""
	if opts.ID != nil {
		id = *opts.ID
	}
	index := 0
	if opts.Index != nil {
		index = *opts.Index
	}
	finish := "stop"
	if opts.FinishReason != nil {
		finish = *opts.FinishReason
	}
	return &ChatCompletion{
		ID:      id,
		Object:  "chat.completion",
		Created: nowMillis(),
		Model:   opts.Model,
		Usage:   opts.Usage,
		Choices: []ChatCompletionChoice{{
			Index:        index,
			FinishReason: &finish,
			Message: ChatCompletionMessage{
				Role:    "assistant",
				Content: opts.Content,
			},
		}},
	}
}

// EmbeddingOptions 是构造向量化响应的参数。
type EmbeddingOptions struct {
	Data  [][]float64
	Model string
	Usage *EmbeddingUsage
}

// Embedding 构造向量化响应。
func Embedding(opts EmbeddingOptions) *CreateEmbeddingResponse {
	usage := EmbeddingUsage{}
	if opts.Usage != nil {
		usage = *opts.Usage
	}
	data := make([]EmbeddingItem, len(opts.Data))
	for i, vector := range opts.Data {
		data[i] = EmbeddingItem{Index: i, Embedding: vector, Object: "embedding"}
	}
	return &CreateEmbeddingResponse{Object: "list", Model: opts.Model, Data: data, Usage: usage}
}

// ModelEntry 构造模型列表条目。
func ModelEntry(id, ownedBy string) Model {
	if ownedBy == "" {
		ownedBy = "organization-owner"
	}
	return Model{ID: id, Object: "model", Created: nowMillis(), OwnedBy: ownedBy}
}

// FinishReasonFromProvider 把 provider 的停止原因翻成 OpenAI 的说法：
// length 必须保留（截断与正常完成有别）；未知或缺失返回 nil。
func FinishReasonFromProvider(raw string, hasToolCalls bool) *string {
	if raw == "" {
		return nil
	}
	switch strings.ToLower(raw) {
	case "length", "max_tokens", "max_output_tokens", "max-tokens":
		return stringPtr("length")
	case "tool_calls", "tool-calls", "tool_use", "function_call":
		return stringPtr("tool_calls")
	case "content_filter", "content-filter", "content_filtered", "guardrail_intervened", "safety",
		"recitation", "blocklist", "prohibited_content", "spii", "refusal", "error_toxic":
		return stringPtr("content_filter")
	case "stop", "end_turn", "stop_sequence", "complete", "eos", "eos_token":
		if hasToolCalls {
			return stringPtr("tool_calls")
		}
		return stringPtr("stop")
	default:
		return nil
	}
}

// NormalizeUsage 把各家 provider 的 token 计数折叠成 OpenAI 字段名；
// 未上报的字段留空，避免用 0 覆盖调用方自己的估计。
func NormalizeUsage(usage any) *CompletionUsage {
	var raw map[string]any
	switch typed := usage.(type) {
	case *CompletionUsage:
		if typed == nil {
			return nil
		}
		raw = usageToMap(typed)
	case map[string]any:
		raw = typed
	}
	if raw == nil {
		return nil
	}
	promptDetails := mergeMaps(
		nestedMap(raw, "prompt_tokens_details"),
		nestedMap(raw, "input_tokens_details"),
		nestedMap(raw, "inputTokenDetails"),
	)
	completionDetails := mergeMaps(
		nestedMap(raw, "completion_tokens_details"),
		nestedMap(raw, "output_tokens_details"),
		nestedMap(raw, "outputTokenDetails"),
	)
	promptTokens, hasPrompt := firstCount([]any{
		raw["prompt_tokens"], raw["input_tokens"], raw["promptTokenCount"], raw["inputTokens"],
		raw["prompt_eval_count"], promptDetails["input_tokens"],
	})
	completionTokens, hasCompletion := firstCount([]any{
		raw["completion_tokens"], raw["output_tokens"], raw["candidatesTokenCount"], raw["outputTokens"],
		raw["generationTokenCount"], raw["eval_count"], completionDetails["output_tokens"],
	})
	totalTokens, hasTotal := firstCount([]any{raw["total_tokens"], raw["totalTokenCount"], raw["totalTokens"]})
	if !hasTotal && (hasPrompt || hasCompletion) {
		totalTokens = promptTokens + completionTokens
		hasTotal = true
	}
	cachedTokens, hasCached := firstCount([]any{
		promptDetails["cache_read_tokens"], promptDetails["cached_tokens"], promptDetails["cacheReadTokens"],
		promptDetails["cached_input_tokens"], raw["cache_read_tokens"], raw["cached_tokens"],
		raw["cache_read_input_tokens"], raw["cacheReadTokens"], raw["cachedContentTokenCount"],
		raw["prompt_cache_hit_tokens"],
	})
	cacheWriteTokens, hasWrite := firstCount([]any{
		promptDetails["cache_write_tokens"], promptDetails["cacheWriteTokens"], promptDetails["cache_creation_tokens"],
		raw["cache_write_tokens"], raw["cacheWriteTokens"], raw["cache_creation_input_tokens"], raw["cache_creation_tokens"],
	})
	reasoningTokens, hasReasoning := firstCount([]any{
		completionDetails["reasoning_tokens"], completionDetails["reasoningTokens"],
		raw["reasoning_tokens"], raw["reasoningTokens"], raw["thoughtsTokenCount"],
	})
	if !hasPrompt && !hasCompletion && !hasTotal && !hasCached && !hasWrite && !hasReasoning {
		return nil
	}
	out := &CompletionUsage{PromptTokens: promptTokens, CompletionTokens: completionTokens, TotalTokens: totalTokens}
	if hasCached || hasWrite {
		out.PromptTokensDetails = &PromptTokensDetails{CachedTokens: cachedTokens, CacheReadTokens: cachedTokens, CacheWriteTokens: cacheWriteTokens}
	}
	if hasReasoning {
		out.CompletionTokensDetails = &CompletionDetails{ReasoningTokens: reasoningTokens}
	}
	return out
}

func usageToMap(u *CompletionUsage) map[string]any {
	m := map[string]any{
		"prompt_tokens":     float64(u.PromptTokens),
		"completion_tokens": float64(u.CompletionTokens),
		"total_tokens":      float64(u.TotalTokens),
	}
	if u.PromptTokensDetails != nil {
		details := map[string]any{}
		if u.PromptTokensDetails.CachedTokens > 0 {
			details["cached_tokens"] = float64(u.PromptTokensDetails.CachedTokens)
		}
		if u.PromptTokensDetails.CacheReadTokens > 0 {
			details["cache_read_tokens"] = float64(u.PromptTokensDetails.CacheReadTokens)
		}
		if u.PromptTokensDetails.CacheWriteTokens > 0 {
			details["cache_write_tokens"] = float64(u.PromptTokensDetails.CacheWriteTokens)
		}
		m["prompt_tokens_details"] = details
	}
	if u.CompletionTokensDetails != nil {
		m["completion_tokens_details"] = map[string]any{
			"reasoning_tokens": float64(u.CompletionTokensDetails.ReasoningTokens),
		}
	}
	return m
}

func nestedMap(source map[string]any, key string) map[string]any {
	if source == nil {
		return map[string]any{}
	}
	if value, ok := source[key].(map[string]any); ok && value != nil {
		return value
	}
	return map[string]any{}
}

func mergeMaps(maps ...map[string]any) map[string]any {
	out := map[string]any{}
	for _, m := range maps {
		for k, v := range m {
			out[k] = v
		}
	}
	return out
}

func firstCount(values []any) (int, bool) {
	for _, value := range values {
		switch v := value.(type) {
		case float64:
			if v >= 0 {
				return int(v), true
			}
		case int:
			if v >= 0 {
				return v, true
			}
		case int64:
			if v >= 0 {
				return int(v), true
			}
		}
	}
	return 0, false
}

func stringPtr(v string) *string { return &v }

func nowMillis() int64 { return time.Now().UnixMilli() }

func stringValue(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// contentString 把消息内容（字符串或内容块数组）压成纯文本；无文本返回 nil。
func contentString(v any) *string {
	switch c := v.(type) {
	case nil:
		return nil
	case string:
		return &c
	case []any:
		var parts []string
		for _, item := range c {
			switch part := item.(type) {
			case string:
				parts = append(parts, part)
			case map[string]any:
				if text, ok := part["text"].(string); ok {
					parts = append(parts, text)
				}
			}
		}
		joined := strings.Join(parts, "")
		return &joined
	default:
		return nil
	}
}

// lastMessageContent 取最后一条消息的文本内容（Mock 用）。
func lastMessageContent(messages []ChatCompletionMessageParam) *string {
	if len(messages) == 0 {
		return nil
	}
	return contentString(messages[len(messages)-1].Content)
}

// EmptyChatCompletion 对应 util/emptyChatCompletion.ts 的空补全响应。
func EmptyChatCompletion() *ChatCompletion {
	finish := "stop"
	return &ChatCompletion{
		ID:      "",
		Object:  "chat.completion",
		Created: nowMillis(),
		Model:   "UNSPECIFIED",
		Choices: []ChatCompletionChoice{{
			Index:        0,
			FinishReason: &finish,
			Message:      ChatCompletionMessage{Role: "assistant", Content: nil},
		}},
	}
}

// ChatChunkFromDeltaOptions 是构造自定义增量流式块的参数。
type ChatChunkFromDeltaOptions struct {
	Delta        ChatCompletionDelta
	Model        string
	FinishReason *string
	ID           *string
	Usage        *CompletionUsage
}

// ChatChunkFromDelta 用给定增量构造流式块。
func ChatChunkFromDelta(opts ChatChunkFromDeltaOptions) ChatCompletionChunk {
	id := ""
	if opts.ID != nil {
		id = *opts.ID
	}
	return ChatCompletionChunk{
		ID:      id,
		Object:  "chat.completion.chunk",
		Created: nowMillis(),
		Model:   opts.Model,
		Usage:   opts.Usage,
		Choices: []ChatCompletionChunkChoice{{
			Index:        0,
			Delta:        opts.Delta,
			FinishReason: opts.FinishReason,
		}},
	}
}

// SafeParseArgs 解析工具调用参数 JSON；失败时返回空对象并记录告警。
func SafeParseArgs(args, errorID string) map[string]any {
	trimmed := strings.TrimSpace(args)
	if trimmed == "" {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(trimmed), &out); err != nil {
		log.Printf("Failed to parse tool call arguments: Call: %s Args:%s Error: %v", errorID, args, err)
		return map[string]any{}
	}
	return out
}

// ConvertOpenAIToolToGeminiFunction 把 OpenAI 工具定义翻成 Gemini 函数声明。
func ConvertOpenAIToolToGeminiFunction(tool ChatCompletionTool) (map[string]any, error) {
	if tool.Type != "function" || tool.Function.Name == "" {
		if tool.Function.Name == "" {
			return nil, fmt.Errorf("Function name required")
		}
		return nil, fmt.Errorf("Unsupported tool type: %s", tool.Type)
	}
	fn := map[string]any{"description": tool.Function.Description, "name": tool.Function.Name}
	params, ok := tool.Function.Parameters.(map[string]any)
	if !ok {
		return fn, nil
	}
	// Gemini 不接受空对象参数，直接省略 parameters。
	if stringValue(params["type"]) == "object" {
		if props, ok := params["properties"].(map[string]any); ok && len(props) == 0 {
			return fn, nil
		}
	}
	if typeStr, ok := params["type"].(string); ok && typeStr != "" {
		fn["parameters"] = convertJSONSchemaToGeminiSchema(params)
	}
	return fn, nil
}

var jsonSchemaToGeminiType = map[string]string{
	"string": "STRING", "object": "OBJECT", "number": "NUMBER",
	"integer": "INTEGER", "array": "ARRAY", "boolean": "BOOLEAN",
}

func convertJSONSchemaToGeminiSchema(jsonSchema map[string]any) map[string]any {
	// 联合类型可能以 anyOf/oneOf 出现；只有一个非 null 分支时折叠成该分支并标 nullable。
	var union []any
	if anyOf, ok := jsonSchema["anyOf"].([]any); ok {
		union = anyOf
	} else if oneOf, ok := jsonSchema["oneOf"].([]any); ok {
		union = oneOf
	}
	if len(union) > 0 {
		var nonNull []map[string]any
		for _, entry := range union {
			if m, ok := entry.(map[string]any); ok && stringValue(m["type"]) != "null" {
				nonNull = append(nonNull, m)
			}
		}
		if len(nonNull) == 1 {
			converted := convertJSONSchemaToGeminiSchema(nonNull[0])
			if len(nonNull) != len(union) {
				converted["nullable"] = true
			}
			if desc := stringValue(jsonSchema["description"]); desc != "" && converted["description"] == nil {
				converted["description"] = desc
			}
			return converted
		}
		anyOf := make([]any, 0, len(union))
		for _, entry := range union {
			if m, ok := entry.(map[string]any); ok {
				anyOf = append(anyOf, convertJSONSchemaToGeminiSchema(m))
			}
		}
		out := map[string]any{"type": "TYPE_UNSPECIFIED", "anyOf": anyOf}
		if desc := stringValue(jsonSchema["description"]); desc != "" {
			out["description"] = desc
		}
		return out
	}
	jsonSchemaType := ""
	nullableFromUnion := false
	switch t := jsonSchema["type"].(type) {
	case string:
		jsonSchemaType = t
	case []any:
		var nonNull []string
		for _, item := range t {
			if s, ok := item.(string); ok && s != "null" {
				nonNull = append(nonNull, s)
			}
		}
		nullableFromUnion = len(nonNull) != len(t)
		if len(nonNull) > 0 {
			jsonSchemaType = nonNull[0]
		}
	}
	if jsonSchemaType == "" {
		switch {
		case jsonSchema["properties"] != nil:
			jsonSchemaType = "object"
		case jsonSchema["enum"] != nil:
			jsonSchemaType = "string"
		case jsonSchema["items"] != nil:
			jsonSchemaType = "array"
		default:
			jsonSchemaType = "string"
		}
	}
	geminiType, ok := jsonSchemaToGeminiType[strings.ToLower(jsonSchemaType)]
	if !ok {
		geminiType = "TYPE_UNSPECIFIED"
	}
	out := map[string]any{"type": geminiType}
	if v := stringValue(jsonSchema["format"]); v != "" {
		out["format"] = v
	}
	if v := stringValue(jsonSchema["title"]); v != "" {
		out["title"] = v
	}
	if v := stringValue(jsonSchema["description"]); v != "" {
		out["description"] = v
	}
	nullable, _ := jsonSchema["nullable"].(bool)
	if jsonSchemaType == "null" || nullable || nullableFromUnion {
		out["nullable"] = true
	}
	if enum, ok := jsonSchema["enum"].([]any); ok {
		values := make([]string, 0, len(enum))
		for _, item := range enum {
			values = append(values, fmt.Sprint(item))
		}
		out["enum"] = values
	}
	if jsonSchemaType == "array" {
		if maxItems, ok := jsonSchema["maxItems"]; ok && maxItems != nil {
			out["maxItems"] = fmt.Sprint(maxItems)
		}
		if minItems, ok := jsonSchema["minItems"]; ok && minItems != nil {
			out["minItems"] = fmt.Sprint(minItems)
		}
		if items, ok := jsonSchema["items"].(map[string]any); ok {
			out["items"] = convertJSONSchemaToGeminiSchema(items)
		}
	}
	if minimum, ok := jsonSchema["minimum"]; ok && minimum != nil {
		out["minimum"] = minimum
	}
	if maximum, ok := jsonSchema["maximum"]; ok && maximum != nil {
		out["maximum"] = maximum
	}
	if props, ok := jsonSchema["properties"].(map[string]any); ok {
		convertedProps := map[string]any{}
		ordering := make([]string, 0, len(props))
		for key, value := range props {
			ordering = append(ordering, key)
			if m, ok := value.(map[string]any); ok {
				convertedProps[key] = convertJSONSchemaToGeminiSchema(m)
			}
		}
		out["properties"] = convertedProps
		if orderingRaw, ok := jsonSchema["propertyOrdering"].([]any); ok {
			ordering = ordering[:0]
			for _, item := range orderingRaw {
				ordering = append(ordering, fmt.Sprint(item))
			}
		}
		out["propertyOrdering"] = ordering
	} else if orderingRaw, ok := jsonSchema["propertyOrdering"].([]any); ok {
		ordering := make([]string, 0, len(orderingRaw))
		for _, item := range orderingRaw {
			ordering = append(ordering, fmt.Sprint(item))
		}
		out["propertyOrdering"] = ordering
	}
	if required, ok := jsonSchema["required"].([]any); ok {
		out["required"] = required
	}
	if anyOf, ok := jsonSchema["anyOf"].([]any); ok {
		converted := make([]any, 0, len(anyOf))
		for _, item := range anyOf {
			if m, ok := item.(map[string]any); ok {
				converted = append(converted, convertJSONSchemaToGeminiSchema(m))
			}
		}
		out["anyOf"] = converted
	}
	return out
}

// MergeConsecutiveGeminiMessages 合并相邻同角色消息（Gemini 要求 user/model 交替）。
func MergeConsecutiveGeminiMessages(contents []map[string]any) []map[string]any {
	out := make([]map[string]any, 0, len(contents))
	for _, content := range contents {
		if len(out) > 0 && stringValue(out[len(out)-1]["role"]) == stringValue(content["role"]) {
			prevParts, _ := out[len(out)-1]["parts"].([]any)
			parts, _ := content["parts"].([]any)
			merged := make([]any, 0, len(prevParts)+len(parts))
			merged = append(merged, prevParts...)
			merged = append(merged, parts...)
			out[len(out)-1] = map[string]any{"role": content["role"], "parts": merged}
			continue
		}
		out = append(out, content)
	}
	return out
}
