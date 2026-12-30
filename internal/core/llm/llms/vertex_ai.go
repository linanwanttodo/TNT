// 文件用途：Vertex AI provider（Gemini/Anthropic/Mistral/Bison 多后端、Express apiKey 与 Google 凭据认证）。
// 来源：core/llm/llms/VertexAI.ts
package llms

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/fetch"
)

// VertexAIAuthScopes 是 Vertex AI 需要的 OAuth scope。
const VertexAIAuthScopes = "https://www.googleapis.com/auth/cloud-platform"

const vertexAnthropicVersion = "vertex-2023-10-16"

// VertexAI 是 Vertex AI provider。
type VertexAI struct {
	llm.BaseLLM

	vertexProvider      string
	anthropicInstance   *Anthropic
	geminiInstance      *Gemini
	useOpenAIAdapterFor []string
	tokenProvider       *vertexTokenProvider
	configErr           error
}

// NewVertexAI 构造 Vertex AI provider（配置错误记录在实例上，首次请求时返回）。
func NewVertexAI(options core.LLMOptions) *VertexAI {
	v, err := NewVertexAIWithError(options)
	if err != nil {
		fallback := &VertexAI{BaseLLM: llm.NewBaseLLM("vertexai", options), configErr: err}
		return fallback
	}
	return v
}

// NewVertexAIWithError 构造 Vertex AI provider 并返回配置校验错误。
func NewVertexAIWithError(options core.LLMOptions) (*VertexAI, error) {
	rawRegion := options.Region
	if rawRegion != "us-central1" {
		current := options.MaxEmbeddingBatchSize
		if current == 0 {
			current = 5
		}
		if current > 5 {
			current = 5
		}
		options.MaxEmbeddingBatchSize = current
	}
	if options.MaxEmbeddingBatchSize == 0 {
		options.MaxEmbeddingBatchSize = 250
	}
	if options.Region == "" {
		options.Region = "us-central1"
	}

	v := &VertexAI{BaseLLM: llm.NewBaseLLM("vertexai", options)}
	switch {
	case strings.Contains(options.Model, "mistral") || strings.Contains(options.Model, "codestral") || strings.Contains(options.Model, "mixtral"):
		v.vertexProvider = "mistral"
	case strings.Contains(options.Model, "claude"):
		v.vertexProvider = "anthropic"
	case strings.Contains(options.Model, "gemini"):
		v.vertexProvider = "gemini"
	default:
		v.vertexProvider = "unknown"
	}
	v.useOpenAIAdapterFor = []string{"chat", "embed", "list", "rerank", "streamChat", "streamFim"}

	keyFile, _ := options.Env["keyFile"].(string)
	keyJSON, hasKeyJSON := options.Env["keyJson"]
	if options.APIKey != "" {
		if rawRegion != "" || options.ProjectID != "" || keyFile != "" || keyJSON != nil {
			v.configErr = errors.New("Vertex in express mode (api key only) cannot be configured with region, projectId, keyFile, or keyJson")
			return v, v.configErr
		}
		if v.vertexProvider != "gemini" {
			v.configErr = errors.New("VertexAI: only gemini models are supported in express (apiKey) mode. See https://cloud.google.com/vertex-ai/generative-ai/docs/start/express-mode/overview#models")
			return v, v.configErr
		}
	} else {
		if rawRegion == "" && options.ProjectID == "" {
			v.configErr = errors.New("region and projectId are required for VertexAI (when not using express/apiKey mode)")
			return v, v.configErr
		}
		if keyFile != "" && keyJSON != nil {
			v.configErr = errors.New("VertexAI credentials can be configured with either keyFile or keyJson but not both")
			return v, v.configErr
		}
	}

	tp := &vertexTokenProvider{}
	if hasKeyJSON {
		raw, ok := keyJSON.(string)
		if !ok {
			v.configErr = errors.New("VertexAI: keyJson must be a JSON string")
			return v, v.configErr
		}
		creds, err := parseVertexCredentials([]byte(raw))
		if err != nil {
			v.configErr = errors.New("VertexAI: Failed to parse keyJson")
			return v, v.configErr
		}
		tp.creds = creds
	} else if keyFile != "" {
		if _, ok := options.Env["keyFile"].(string); !ok {
			v.configErr = errors.New("VertexAI: keyFile must be a string")
			return v, v.configErr
		}
		tp.keyFile = keyFile
	} else {
		tp.useDefaultCredentials = true
	}
	v.tokenProvider = tp

	if v.APIBase == "" {
		if options.APIKey != "" {
			v.APIBase = "https://aiplatform.googleapis.com/v1/"
		} else {
			v.APIBase = fmt.Sprintf("https://%s-aiplatform.googleapis.com/v1/projects/%s/locations/%s/", options.Region, options.ProjectID, options.Region)
		}
	}

	// 复用 Anthropic / Gemini 的线协议逻辑。
	v.anthropicInstance = NewAnthropic(options)
	v.geminiInstance = NewGemini(options)

	v.StreamChatHook = func(ctx context.Context, messages []core.ChatMessage, opts core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
		return core.PromptLog{ModelTitle: v.Title, ModelProvider: v.ProviderName()}, v.streamChatInternal(ctx, messages, opts, emit)
	}
	v.StreamCompleteHook = func(ctx context.Context, prompt string, opts core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
		return core.PromptLog{ModelTitle: v.Title, ModelProvider: v.ProviderName()}, v.streamCompleteInternal(ctx, prompt, opts, emit)
	}
	v.StreamFimHook = func(ctx context.Context, prefix, suffix string, opts core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
		return core.PromptLog{ModelTitle: v.Title, ModelProvider: v.ProviderName()}, v.streamFimInternal(ctx, prefix, suffix, opts, emit)
	}
	v.SupportsFimFn = v.SupportsFim
	v.EmbedHook = v.embed
	return v, nil
}

func (v *VertexAI) vertexFetch(ctx context.Context, method, rawURL string, headers map[string]string, body []byte) (*fetch.Response, error) {
	if v.configErr != nil {
		return nil, v.configErr
	}
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	reqHeaders := map[string]string{"Content-Type": "application/json"}
	for k, val := range headers {
		reqHeaders[k] = val
	}
	if v.APIKey != "" {
		q := parsed.Query()
		q.Set("key", v.APIKey)
		parsed.RawQuery = q.Encode()
	} else {
		token, err := v.tokenProvider.Token(ctx, v.HTTPClient)
		if err != nil || token == "" {
			return nil, errors.New("Could not get an access token. Set up your Google Application Default Credentials.")
		}
		reqHeaders["Authorization"] = "Bearer " + token
	}
	resp, err := v.BaseLLM.Fetch(ctx, method, parsed.String(), body, reqHeaders)
	if err != nil {
		return nil, err
	}
	return &fetch.Response{Response: resp, URL: parsed.String()}, nil
}

func resolveVertexURL(apiBase, path string) string {
	base := apiBase
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	u, err := url.Parse(base)
	if err != nil {
		return base + path
	}
	ref, err := url.Parse(path)
	if err != nil {
		return base + path
	}
	return u.ResolveReference(ref).String()
}

func (v *VertexAI) anthropicConvertArgs(options core.CompletionOptions) map[string]any {
	converted := v.anthropicInstance.ConvertArgs(options)
	delete(converted, "model")
	converted["anthropic_version"] = vertexAnthropicVersion
	return converted
}

func (v *VertexAI) streamChatAnthropic(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	systemMessage := ""
	for _, m := range messages {
		if m.Role == "system" {
			systemMessage = util.StripImages(m.Content)
			break
		}
	}
	shouldCacheSystemMessage := v.CacheBehavior != nil && v.CacheBehavior.CacheSystemMessage != nil && *v.CacheBehavior.CacheSystemMessage && systemMessage != ""
	shouldCachePrompt := false
	if v.CacheBehavior != nil && v.CacheBehavior.CacheConversation != nil {
		shouldCachePrompt = *v.CacheBehavior.CacheConversation
	}
	if v.CompletionOptions.PromptCaching != nil {
		shouldCachePrompt = shouldCachePrompt || *v.CompletionOptions.PromptCaching
	}

	apiURL := resolveVertexURL(v.APIBase, fmt.Sprintf("publishers/anthropic/models/%s:streamRawPredict", options.Model))
	body := v.anthropicConvertArgs(options)
	body["messages"] = v.anthropicInstance.ConvertMessages(messages, shouldCachePrompt)
	if shouldCacheSystemMessage {
		body["system"] = []map[string]any{{
			"type":          "text",
			"text":          systemMessage,
			"cache_control": map[string]any{"type": "ephemeral"},
		}}
	} else {
		body["system"] = systemMessage
	}

	headers := map[string]string{}
	if shouldCacheSystemMessage || shouldCachePrompt {
		headers["anthropic-beta"] = "prompt-caching-2024-07-31"
	}
	payload, _ := json.Marshal(body)
	resp, err := v.vertexFetch(ctx, http.MethodPost, apiURL, headers, payload)
	if err != nil {
		return err
	}
	return v.anthropicInstance.HandleResponse(ctx, resp, options.Stream, emit)
}

func (v *VertexAI) streamChatGemini(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	apiURL := resolveVertexURL(v.APIBase, fmt.Sprintf("publishers/google/models/%s:streamGenerateContent", options.Model))
	body := v.geminiInstance.PrepareBody(messages, options, false)
	payload, _ := json.Marshal(body)
	resp, err := v.vertexFetch(ctx, http.MethodPost, apiURL, nil, payload)
	if err != nil {
		return err
	}
	stream := make(chan string)
	go func() {
		defer close(stream)
		iter := fetch.StreamResponse(resp, nil)
		for chunk, err := range iter {
			if err != nil {
				return
			}
			stream <- chunk
		}
	}()
	return v.geminiInstance.ProcessGeminiResponse(stream, emit)
}

func (v *VertexAI) streamChatBison(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	instances := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		instances = append(instances, map[string]any{"prompt": message.Content})
	}
	apiURL := resolveVertexURL(v.APIBase, fmt.Sprintf("publishers/google/models/%s:predict", options.Model))
	parameters := map[string]any{
		"temperature":      options.Temperature,
		"maxOutputTokens":  options.MaxTokens,
		"topP":             options.TopP,
		"topK":             options.TopK,
		"stopSequences":    options.Stop,
		"presencePenalty":  options.PresencePenalty,
		"frequencyPenalty": options.FrequencyPenalty,
	}
	payload, _ := json.Marshal(map[string]any{"instances": instances, "parameters": parameters})
	resp, err := v.vertexFetch(ctx, http.MethodPost, apiURL, nil, payload)
	if err != nil {
		return err
	}
	if resp.StatusCode == 499 {
		return nil
	}
	defer resp.Body.Close()
	var data struct {
		Predictions []struct {
			Content string `json:"content"`
		} `json:"predictions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return err
	}
	if len(data.Predictions) == 0 {
		return nil
	}
	return emit(core.ChatMessage{Role: "assistant", Content: data.Predictions[0].Content})
}

func (v *VertexAI) streamChatMistral(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	apiURL := resolveVertexURL(v.APIBase, fmt.Sprintf("publishers/mistralai/models/%s:streamRawPredict", options.Model))
	convertedMessages := make([]map[string]any, 0, len(messages))
	for _, m := range messages {
		item := map[string]any{"role": m.Role, "content": m.Content}
		if len(m.ToolCalls) > 0 {
			item["tool_calls"] = m.ToolCalls
		}
		if m.ToolCallID != "" {
			item["tool_call_id"] = m.ToolCallID
		}
		convertedMessages = append(convertedMessages, item)
	}
	if n := len(convertedMessages); n > 0 && messages[n-1].Role == "assistant" {
		convertedMessages[n-1]["prefix"] = true
	}
	stream := true
	if options.Stream != nil {
		stream = *options.Stream
	}
	payload, _ := json.Marshal(map[string]any{
		"model":       options.Model,
		"temperature": options.Temperature,
		"top_p":       options.TopP,
		"max_tokens":  options.MaxTokens,
		"stream":      stream,
		"stop":        options.Stop,
		"messages":    convertedMessages,
	})
	resp, err := v.vertexFetch(ctx, http.MethodPost, apiURL, nil, payload)
	if err != nil {
		return err
	}
	for chunk, err := range fetch.StreamSse(resp) {
		if err != nil {
			return err
		}
		chunkMap, ok := chunk.(map[string]any)
		if !ok {
			continue
		}
		choices, _ := chunkMap["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		choice, _ := choices[0].(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		if delta == nil {
			continue
		}
		message := core.ChatMessage{Role: "assistant"}
		if content, ok := delta["content"].(string); ok {
			message.Content = content
		}
		if err := emit(message); err != nil {
			return err
		}
	}
	return nil
}

func (v *VertexAI) streamFimMistral(ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error {
	apiURL := resolveVertexURL(v.APIBase, fmt.Sprintf("publishers/mistralai/models/%s:streamRawPredict", options.Model))
	stream := true
	if options.Stream != nil {
		stream = *options.Stream
	}
	payload, _ := json.Marshal(map[string]any{
		"model":       options.Model,
		"max_tokens":  options.MaxTokens,
		"temperature": options.Temperature,
		"top_p":       options.TopP,
		"stream":      stream,
		"stop":        options.Stop,
		"prompt":      prefix,
		"suffix":      suffix,
	})
	resp, err := v.vertexFetch(ctx, http.MethodPost, apiURL, nil, payload)
	if err != nil {
		return err
	}
	for chunk, err := range fetch.StreamSse(resp) {
		if err != nil {
			return err
		}
		chunkMap, ok := chunk.(map[string]any)
		if !ok {
			continue
		}
		choices, _ := chunkMap["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		choice, _ := choices[0].(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		if delta == nil {
			continue
		}
		if content, ok := delta["content"].(string); ok && content != "" {
			if err := emit(content); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v *VertexAI) streamFimGecko(ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error {
	endpoint := resolveVertexURL(v.APIBase, "publishers/google/models/code-gecko:predict")
	maxTokens := 64
	if options.MaxTokens != nil {
		maxTokens = *options.MaxTokens
	}
	if maxTokens > 64 {
		maxTokens = 64
	}
	stopSequences := options.Stop
	if len(stopSequences) > 5 {
		stopSequences = stopSequences[:5]
	}
	payload, _ := json.Marshal(map[string]any{
		"instances": []map[string]any{{"prefix": prefix, "suffix": suffix}},
		"parameters": map[string]any{
			"temperature":      options.Temperature,
			"maxOutputTokens":  maxTokens,
			"stopSequences":    stopSequences,
			"frequencyPenalty": options.FrequencyPenalty,
			// TS 原实现同样把 frequencyPenalty 填入 presencePenalty。
			"presencePenalty": options.FrequencyPenalty,
		},
	})
	resp, err := v.vertexFetch(ctx, http.MethodPost, endpoint, nil, payload)
	if err != nil {
		return err
	}
	if resp.StatusCode == 499 {
		return nil
	}
	defer resp.Body.Close()
	var data struct {
		Predictions []struct {
			Content string `json:"content"`
		} `json:"predictions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return err
	}
	if len(data.Predictions) == 0 {
		return nil
	}
	return emit(data.Predictions[0].Content)
}

func (v *VertexAI) streamChatInternal(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	if v.configErr != nil {
		return v.configErr
	}
	convertedMsgs := v.geminiInstance.RemoveSystemMessage(messages)
	switch v.vertexProvider {
	case "gemini":
		return v.streamChatGemini(ctx, convertedMsgs, options, emit)
	case "mistral":
		return v.streamChatMistral(ctx, messages, options, emit)
	case "anthropic":
		return v.streamChatAnthropic(ctx, messages, options, emit)
	default:
		if strings.Contains(options.Model, "bison") {
			return v.streamChatBison(ctx, convertedMsgs, options, emit)
		}
		return fmt.Errorf("Unsupported model: %s", options.Model)
	}
}

func (v *VertexAI) streamCompleteInternal(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) error {
	return v.streamChatInternal(ctx, []core.ChatMessage{{Role: "user", Content: prompt}}, options, func(message core.ChatMessage) error {
		return emit(util.RenderChatMessage(message))
	})
}

func (v *VertexAI) streamFimInternal(ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) error {
	if v.configErr != nil {
		return v.configErr
	}
	if v.Model == "code-gecko" {
		return v.streamFimGecko(ctx, prefix, suffix, options, emit)
	}
	if strings.Contains(v.Model, "codestral") {
		return v.streamFimMistral(ctx, prefix, suffix, options, emit)
	}
	return fmt.Errorf("Unsupported model: %s", v.Model)
}

// SupportsFim 仅 code-gecko 与 codestral 支持 FIM。
func (v *VertexAI) SupportsFim() bool {
	return strings.Contains(v.Model, "code-gecko") || strings.Contains(v.Model, "codestral")
}

func (v *VertexAI) embed(ctx context.Context, chunks []string) ([][]float64, error) {
	if v.configErr != nil {
		return nil, v.configErr
	}
	token, err := v.tokenProvider.Token(ctx, v.HTTPClient)
	if err != nil || token == "" {
		return nil, errors.New("Could not get an access token. Set up your Google Application Default Credentials.")
	}
	instances := make([]map[string]any, len(chunks))
	for i, chunk := range chunks {
		instances[i] = map[string]any{"content": chunk}
	}
	endpoint := resolveVertexURL(v.APIBase, fmt.Sprintf("publishers/google/models/%s:predict", v.Model))
	payload, _ := json.Marshal(map[string]any{"instances": instances})
	resp, err := v.BaseLLM.Fetch(ctx, http.MethodPost, endpoint, payload, map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + token,
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var data struct {
		Predictions []struct {
			Embeddings struct {
				Values []float64 `json:"values"`
			} `json:"embeddings"`
		} `json:"predictions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	out := make([][]float64, len(data.Predictions))
	for i, prediction := range data.Predictions {
		out[i] = prediction.Embeddings.Values
	}
	return out, nil
}

// ---- Google 凭据与访问令牌 ----

type vertexCredentials struct {
	Type         string `json:"type"`
	ClientEmail  string `json:"client_email"`
	PrivateKey   string `json:"private_key"`
	TokenURI     string `json:"token_uri"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
}

type vertexTokenProvider struct {
	mu                    sync.Mutex
	creds                 *vertexCredentials
	keyFile               string
	useDefaultCredentials bool
	token                 string
	expiry                time.Time
}

func parseVertexCredentials(raw []byte) (*vertexCredentials, error) {
	var creds vertexCredentials
	if err := json.Unmarshal(raw, &creds); err != nil {
		return nil, err
	}
	if creds.Type == "" {
		if creds.PrivateKey == "" {
			return nil, errors.New("VertexAI: keyJson must contain a valid private key")
		}
		creds.Type = "service_account"
	}
	if creds.Type == "service_account" && creds.PrivateKey == "" {
		return nil, errors.New("VertexAI: keyJson must contain a valid private key")
	}
	creds.PrivateKey = strings.ReplaceAll(creds.PrivateKey, `\n`, "\n")
	return &creds, nil
}

func loadDefaultVertexCredentials() (*vertexCredentials, error) {
	if path := os.Getenv("GOOGLE_APPLICATION_CREDENTIALS"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		return parseVertexCredentials(raw)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, ".config", "gcloud", "application_default_credentials.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return parseVertexCredentials(raw)
}

// Token 返回有效的访问令牌（未过期则复用）。
func (p *vertexTokenProvider) Token(ctx context.Context, client *http.Client) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && time.Now().Before(p.expiry.Add(-30*time.Second)) {
		return p.token, nil
	}

	creds := p.creds
	if creds == nil && p.keyFile != "" {
		raw, err := os.ReadFile(p.keyFile)
		if err != nil {
			return "", err
		}
		parsed, err := parseVertexCredentials(raw)
		if err != nil {
			return "", err
		}
		creds = parsed
		p.creds = parsed
	}
	if creds == nil && p.useDefaultCredentials {
		parsed, err := loadDefaultVertexCredentials()
		if err == nil {
			creds = parsed
			p.creds = parsed
		}
	}
	if creds == nil {
		if p.useDefaultCredentials {
			token, expiry, err := metadataServerToken(ctx, client)
			if err == nil {
				p.token, p.expiry = token, expiry
				return token, nil
			}
		}
		return "", errors.New("missing Google credentials")
	}

	token, expiry, err := fetchTokenFromCredentials(ctx, client, creds)
	if err != nil {
		return "", err
	}
	p.token, p.expiry = token, expiry
	return token, nil
}

func httpClientOr(client *http.Client) *http.Client {
	if client != nil {
		return client
	}
	return http.DefaultClient
}

func fetchTokenFromCredentials(ctx context.Context, client *http.Client, creds *vertexCredentials) (string, time.Time, error) {
	client = httpClientOr(client)
	switch creds.Type {
	case "authorized_user":
		form := url.Values{}
		form.Set("grant_type", "refresh_token")
		form.Set("refresh_token", creds.RefreshToken)
		form.Set("client_id", creds.ClientID)
		form.Set("client_secret", creds.ClientSecret)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://oauth2.googleapis.com/token", strings.NewReader(form.Encode()))
		if err != nil {
			return "", time.Time{}, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return decodeVertexTokenResponse(client.Do(req))
	default:
		assertion, err := signVertexJWT(creds)
		if err != nil {
			return "", time.Time{}, err
		}
		tokenURI := creds.TokenURI
		if tokenURI == "" {
			tokenURI = "https://oauth2.googleapis.com/token"
		}
		form := url.Values{}
		form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
		form.Set("assertion", assertion)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenURI, strings.NewReader(form.Encode()))
		if err != nil {
			return "", time.Time{}, err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return decodeVertexTokenResponse(client.Do(req))
	}
}

func decodeVertexTokenResponse(resp *http.Response, err error) (string, time.Time, error) {
	if err != nil {
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", time.Time{}, fmt.Errorf("google token request failed: %s", resp.Status)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", time.Time{}, err
	}
	if payload.AccessToken == "" {
		return "", time.Time{}, errors.New("google token response missing access_token")
	}
	expiresIn := payload.ExpiresIn
	if expiresIn <= 0 {
		expiresIn = 3600
	}
	return payload.AccessToken, time.Now().Add(time.Duration(expiresIn) * time.Second), nil
}

func signVertexJWT(creds *vertexCredentials) (string, error) {
	block, _ := pem.Decode([]byte(creds.PrivateKey))
	if block == nil {
		return "", errors.New("invalid private key PEM")
	}
	var key *rsa.PrivateKey
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return "", errors.New("private key is not RSA")
		}
		key = rsaKey
	} else if rsaKey, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = rsaKey
	} else {
		return "", err
	}

	tokenURI := creds.TokenURI
	if tokenURI == "" {
		tokenURI = "https://oauth2.googleapis.com/token"
	}
	now := time.Now().Unix()
	header := map[string]any{"alg": "RS256", "typ": "JWT"}
	claims := map[string]any{
		"iss":   creds.ClientEmail,
		"scope": VertexAIAuthScopes,
		"aud":   tokenURI,
		"iat":   now,
		"exp":   now + 3600,
	}
	headerJSON, _ := json.Marshal(header)
	claimsJSON, _ := json.Marshal(claims)
	encode := func(data []byte) string {
		return base64.RawURLEncoding.EncodeToString(data)
	}
	signingInput := encode(headerJSON) + "." + encode(claimsJSON)
	hashed := sha256.Sum256([]byte(signingInput))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, hashed[:])
	if err != nil {
		return "", err
	}
	return signingInput + "." + encode(sig), nil
}

func metadataServerToken(ctx context.Context, client *http.Client) (string, time.Time, error) {
	client = httpClientOr(client)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://metadata.google.internal/computeMetadata/v1/instance/service-accounts/default/token", nil)
	if err != nil {
		return "", time.Time{}, err
	}
	req.Header.Set("Metadata-Flavor", "Google")
	resp, err := client.Do(req)
	if err != nil {
		return "", time.Time{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", time.Time{}, fmt.Errorf("metadata server returned %s", resp.Status)
	}
	var payload struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return "", time.Time{}, err
	}
	if payload.AccessToken == "" {
		return "", time.Time{}, errors.New("metadata server response missing access_token")
	}
	return payload.AccessToken, time.Now().Add(time.Duration(payload.ExpiresIn) * time.Second), nil
}
