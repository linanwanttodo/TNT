// 本文件：Google Vertex AI 适配器（Anthropic/Gemini/Mistral 三路请求 + 鉴权）。
// 来源：packages/openai-adapters/src/apis/VertexAI.ts
package apis

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const vertexAuthScope = "https://www.googleapis.com/auth/cloud-platform"

// VertexAIApi 实现 BaseLlmApi。
type VertexAIApi struct {
	Config    LlmConfig
	Gemini    *GeminiApi
	Anthropic *AnthropicApi
	tokenMu   sync.Mutex
	cached    string
	expiry    time.Time
}

// VertexAIConfigError 是配置校验失败。
type VertexAIConfigError struct{ Message string }

func (e *VertexAIConfigError) Error() string { return e.Message }

// NewVertexAIApi 构造 Vertex AI 适配器并校验鉴权配置。
func NewVertexAIApi(config LlmConfig) (*VertexAIApi, error) {
	apiKey := config.APIKey
	region := config.Env["region"]
	projectID := config.Env["projectId"]
	keyFile := config.Env["keyFile"]
	keyJSON := config.Env["keyJson"]

	if apiKey != "" {
		if region != "" || projectID != "" || keyFile != "" || keyJSON != "" {
			return nil, &VertexAIConfigError{Message: "VertexAI in express mode (apiKey only) cannot be configured with region, projectId, keyFile, or keyJson"}
		}
	} else {
		if region == "" || projectID == "" {
			return nil, &VertexAIConfigError{Message: "region and projectId are required for VertexAI (when not using express/apiKey mode)"}
		}
		if keyFile != "" && keyJSON != "" {
			return nil, &VertexAIConfigError{Message: "VertexAI credentials can be configured with either keyFile or keyJson but not both"}
		}
	}

	api := &VertexAIApi{Config: config}
	if keyJSON != "" {
		if err := validateKeyJSON(keyJSON); err != nil {
			return nil, err
		}
	}
	// 子实例只用于请求/响应转换，不需要真实 apiKey。
	api.Gemini = NewGeminiApi(LlmConfig{Provider: "gemini", APIKey: "dud"})
	api.Anthropic = NewAnthropicApi(AnthropicConfig{LlmConfig: LlmConfig{Provider: "anthropic", APIKey: "dud"}})
	return api, nil
}

func validateKeyJSON(keyJSON string) error {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(keyJSON), &parsed); err != nil {
		return &VertexAIConfigError{Message: "VertexAI: Failed to parse keyJson"}
	}
	if stringValue(parsed["private_key"]) == "" {
		return &VertexAIConfigError{Message: "VertexAI: Failed to parse keyJson"}
	}
	return nil
}

func (a *VertexAIApi) apiBase() string {
	if a.Config.APIBase != "" {
		return a.Config.APIBase
	}
	if a.Config.APIKey != "" {
		return "https://aiplatform.googleapis.com/v1/"
	}
	region := a.Config.Env["region"]
	projectID := a.Config.Env["projectId"]
	return fmt.Sprintf("https://%s-aiplatform.googleapis.com/v1/projects/%s/locations/%s/", region, projectID, region)
}

func (a *VertexAIApi) determineProvider(model string) string {
	switch {
	case strings.Contains(model, "mistral") || strings.Contains(model, "codestral") || strings.Contains(model, "mixtral"):
		return "mistral"
	case strings.Contains(model, "claude"):
		return "anthropic"
	case strings.Contains(model, "gemini"):
		return "gemini"
	default:
		return "unknown"
	}
}

func (a *VertexAIApi) getAuthHeaders(ctx context.Context) (map[string]string, error) {
	headers := map[string]string{"Content-Type": "application/json"}
	if a.Config.APIKey != "" {
		return headers, nil
	}
	token, err := a.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	if token == "" {
		return nil, fmt.Errorf("Could not get an access token. Set up your Google Application Default Credentials.")
	}
	headers["Authorization"] = "Bearer " + token
	return headers, nil
}

// accessToken 用服务账号 JSON 换 OAuth 令牌（支持 keyJson/keyFile/ADC 文件）。
func (a *VertexAIApi) accessToken(ctx context.Context) (string, error) {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	if a.cached != "" && time.Now().Before(a.expiry) {
		return a.cached, nil
	}
	credentialsJSON := a.Config.Env["keyJson"]
	if credentialsJSON == "" {
		keyFile := a.Config.Env["keyFile"]
		if keyFile == "" {
			keyFile = os.Getenv("GOOGLE_APPLICATION_CREDENTIALS")
		}
		if keyFile == "" {
			return "", nil
		}
		raw, err := os.ReadFile(keyFile)
		if err != nil {
			return "", err
		}
		credentialsJSON = string(raw)
	}
	var creds struct {
		ClientEmail string `json:"client_email"`
		PrivateKey  string `json:"private_key"`
		TokenURI    string `json:"token_uri"`
	}
	if err := json.Unmarshal([]byte(credentialsJSON), &creds); err != nil || creds.ClientEmail == "" || creds.PrivateKey == "" {
		return "", fmt.Errorf("VertexAI: invalid credentials")
	}
	privateKeyPEM := strings.ReplaceAll(creds.PrivateKey, "\\n", "\n")
	block, _ := pem.Decode([]byte(privateKeyPEM))
	if block == nil {
		return "", fmt.Errorf("VertexAI: invalid private key")
	}
	var key *rsa.PrivateKey
	if parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rsaKey, ok := parsed.(*rsa.PrivateKey)
		if !ok {
			return "", fmt.Errorf("VertexAI: invalid private key type")
		}
		key = rsaKey
	} else if rsaKey, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = rsaKey
	} else {
		return "", fmt.Errorf("VertexAI: invalid private key")
	}
	now := time.Now()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`))
	claims, _ := json.Marshal(map[string]any{
		"iss":   creds.ClientEmail,
		"scope": vertexAuthScope,
		"aud":   creds.TokenURI,
		"iat":   now.Unix(),
		"exp":   now.Add(time.Hour).Unix(),
	})
	payload := base64.RawURLEncoding.EncodeToString(claims)
	signingInput := header + "." + payload
	digest := sha256.Sum256([]byte(signingInput))
	signature, err := rsa.SignPKCS1v15(nil, key, crypto.SHA256, digest[:])
	if err != nil {
		return "", err
	}
	assertion := signingInput + "." + base64.RawURLEncoding.EncodeToString(signature)
	form := url.Values{}
	form.Set("grant_type", "urn:ietf:params:oauth:grant-type:jwt-bearer")
	form.Set("assertion", assertion)
	resp, err := doRequest(ctx, http.MethodPost, creds.TokenURI, map[string]string{
		"Content-Type": "application/x-www-form-urlencoded",
	}, form.Encode(), a.Config.RequestOptions)
	if err != nil {
		return "", err
	}
	data, err := decodeJSONResponse[struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int64  `json:"expires_in"`
	}](resp)
	if err != nil {
		return "", err
	}
	ttl := data.ExpiresIn
	if ttl <= 0 {
		ttl = 300
	}
	a.cached = data.AccessToken
	a.expiry = time.Now().Add(time.Duration(ttl-60) * time.Second)
	return a.cached, nil
}

func (a *VertexAIApi) buildURL(endpoint string) string {
	base := a.apiBase()
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	full := base + strings.TrimLeft(endpoint, "/")
	if a.Config.APIKey != "" {
		full += "?key=" + url.QueryEscape(a.Config.APIKey)
	}
	return full
}

func (a *VertexAIApi) convertAnthropicBody(oaiBody ChatCompletionCreateParams) map[string]any {
	body, err := a.Anthropic.convertToCleanAnthropicBody(oaiBody)
	if err != nil || body == nil {
		body = map[string]any{}
	}
	delete(body, "model")
	body["anthropic_version"] = "vertex-2023-10-16"
	return body
}

// ChatCompletionNonStream 非流式对话补全。
func (a *VertexAIApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	provider := a.determineProvider(body.Model)
	if a.Config.APIKey != "" && provider != "gemini" {
		return nil, fmt.Errorf("VertexAI: only gemini models are supported in express (apiKey) mode")
	}
	headers, err := a.getAuthHeaders(ctx)
	if err != nil {
		return nil, err
	}
	var endpoint string
	var requestBody any
	switch provider {
	case "anthropic":
		endpoint = "publishers/anthropic/models/" + body.Model + ":rawPredict"
		requestBody = a.convertAnthropicBody(body)
	case "gemini":
		endpoint = "publishers/google/models/" + body.Model + ":generateContent"
		requestBody = a.Gemini.ConvertBody(body, false)
	case "mistral":
		endpoint = "publishers/mistralai/models/" + body.Model + ":rawPredict"
		requestBody = body
	default:
		return nil, fmt.Errorf("Unsupported model: %s", body.Model)
	}
	resp, err := doRequest(ctx, http.MethodPost, a.buildURL(endpoint), headers, requestBody, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[map[string]any](resp)
	if err != nil {
		return nil, err
	}
	content := ""
	switch provider {
	case "anthropic":
		if items, ok := (*data)["content"].([]any); ok && len(items) > 0 {
			if first, ok := items[0].(map[string]any); ok {
				content = stringValue(first["text"])
			}
		}
	case "gemini":
		if candidates, ok := (*data)["candidates"].([]any); ok && len(candidates) > 0 {
			if candidate, ok := candidates[0].(map[string]any); ok {
				if contentMap, ok := candidate["content"].(map[string]any); ok {
					if parts, ok := contentMap["parts"].([]any); ok && len(parts) > 0 {
						if part, ok := parts[0].(map[string]any); ok {
							content = stringValue(part["text"])
						}
					}
				}
			}
		}
	case "mistral":
		if choices, ok := (*data)["choices"].([]any); ok && len(choices) > 0 {
			if choice, ok := choices[0].(map[string]any); ok {
				if message, ok := choice["message"].(map[string]any); ok {
					content = stringValue(message["content"])
				}
			}
		}
	}
	return ChatCompletionResult(ChatCompletionResultOptions{Content: &content, Model: body.Model}), nil
}

// ChatCompletionStream 流式对话补全（按 provider 分派）。
func (a *VertexAIApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	provider := a.determineProvider(body.Model)
	if a.Config.APIKey != "" && provider != "gemini" {
		return errorStream[ChatCompletionChunk](fmt.Errorf("VertexAI: only gemini models are supported in express (apiKey) mode"))
	}
	switch provider {
	case "anthropic":
		headers, err := a.getAuthHeaders(ctx)
		if err != nil {
			return errorStream[ChatCompletionChunk](err)
		}
		endpoint := "publishers/anthropic/models/" + body.Model + ":streamRawPredict"
		resp, err := doRequest(ctx, http.MethodPost, a.buildURL(endpoint), headers, a.convertAnthropicBody(body), a.Config.RequestOptions)
		if err != nil {
			return errorStream[ChatCompletionChunk](err)
		}
		if resp.StatusCode == 499 {
			resp.Body.Close()
			return Stream[ChatCompletionChunk]{Ch: closedChunkChan(), Err: nil}
		}
		return a.Anthropic.handleStreamResponse(ctx, resp, body.Model)
	case "gemini":
		converted := a.Gemini.ConvertBody(body, false)
		return a.Gemini.streamWithGenAIConverted(ctx, body.Model, converted)
	case "mistral":
		headers, err := a.getAuthHeaders(ctx)
		if err != nil {
			return errorStream[ChatCompletionChunk](err)
		}
		endpoint := "publishers/mistralai/models/" + body.Model + ":rawPredict"
		payload := body
		payload.Stream = true
		resp, err := doRequest(ctx, http.MethodPost, a.buildURL(endpoint), headers, payload, a.Config.RequestOptions)
		if err != nil {
			return errorStream[ChatCompletionChunk](err)
		}
		return a.chunkStream(ctx, resp, body.Model)
	default:
		return errorStream[ChatCompletionChunk](fmt.Errorf("Unsupported model: %s", body.Model))
	}
}

func closedChunkChan() <-chan ChatCompletionChunk {
	ch := make(chan ChatCompletionChunk)
	close(ch)
	return ch
}

func (a *VertexAIApi) chunkStream(ctx context.Context, resp *http.Response, model string) Stream[ChatCompletionChunk] {
	raw := streamSSE(ctx, resp)
	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		for data := range raw.Ch {
			var chunk ChatCompletionChunk
			if err := decodeMapTo(data, &chunk); err != nil {
				sendErr = err
				break
			}
			select {
			case out <- chunk:
			case <-ctx.Done():
				sendErr = ctx.Err()
			}
			if sendErr != nil {
				break
			}
		}
		if raw.Err != nil {
			if err := <-raw.Err; err != nil && sendErr == nil {
				sendErr = err
			}
		}
		errCh <- sendErr
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}

// CompletionNonStream 把文本补全转成对话补全再转回。
func (a *VertexAIApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	promptText := ""
	switch p := body.Prompt.(type) {
	case string:
		promptText = p
	case []any:
		var parts []string
		for _, item := range p {
			parts = append(parts, fmt.Sprint(item))
		}
		promptText = strings.Join(parts, "")
	}
	chatBody := ChatCompletionCreateParams{
		Model:       body.Model,
		Messages:    []ChatCompletionMessageParam{{Role: "user", Content: promptText}},
		MaxTokens:   body.MaxTokens,
		Temperature: body.Temperature,
		TopP:        body.TopP,
		Stop:        body.Stop,
	}
	chatResponse, err := a.ChatCompletionNonStream(ctx, chatBody)
	if err != nil {
		return nil, err
	}
	text := ""
	var finish *string
	if len(chatResponse.Choices) > 0 {
		if chatResponse.Choices[0].Message.Content != nil {
			text = *chatResponse.Choices[0].Message.Content
		}
		finish = chatResponse.Choices[0].FinishReason
	}
	return &Completion{
		ID:      chatResponse.ID,
		Object:  "text_completion",
		Created: chatResponse.Created,
		Model:   chatResponse.Model,
		Usage:   chatResponse.Usage,
		Choices: []CompletionChoice{{Text: text, Index: 0, FinishReason: finish}},
	}, nil
}

// CompletionStream 把流式对话补全转成文本补全流。
func (a *VertexAIApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	promptText := ""
	switch p := body.Prompt.(type) {
	case string:
		promptText = p
	case []any:
		var parts []string
		for _, item := range p {
			parts = append(parts, fmt.Sprint(item))
		}
		promptText = strings.Join(parts, "")
	}
	chatBody := ChatCompletionCreateParams{
		Model:       body.Model,
		Messages:    []ChatCompletionMessageParam{{Role: "user", Content: promptText}},
		MaxTokens:   body.MaxTokens,
		Temperature: body.Temperature,
		TopP:        body.TopP,
		Stop:        body.Stop,
		Stream:      true,
	}
	chatStream := a.ChatCompletionStream(ctx, chatBody)
	out := make(chan Completion)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		for chunk := range chatStream.Ch {
			text := ""
			var finish *string
			if len(chunk.Choices) > 0 {
				if chunk.Choices[0].Delta.Content != nil {
					text = *chunk.Choices[0].Delta.Content
				}
				finish = chunk.Choices[0].FinishReason
			}
			item := Completion{
				ID:      chunk.ID,
				Object:  "text_completion",
				Created: chunk.Created,
				Model:   chunk.Model,
				Choices: []CompletionChoice{{Text: text, Index: 0, FinishReason: finish}},
			}
			select {
			case out <- item:
			case <-ctx.Done():
				sendErr = ctx.Err()
			}
			if sendErr != nil {
				break
			}
		}
		if chatStream.Err != nil {
			if err := <-chatStream.Err; err != nil && sendErr == nil {
				sendErr = err
			}
		}
		errCh <- sendErr
	}()
	return Stream[Completion]{Ch: out, Err: errCh}
}

// FimStream 仅 Codestral 支持 FIM。
func (a *VertexAIApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	if !strings.Contains(body.Model, "codestral") {
		return errorStream[ChatCompletionChunk](fmt.Errorf("FIM is only supported for Codestral models, got: %s", body.Model))
	}
	headers, err := a.getAuthHeaders(ctx)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	endpoint := "publishers/mistralai/models/" + body.Model + ":streamRawPredict"
	payload := map[string]any{
		"model":       body.Model,
		"max_tokens":  body.MaxTokens,
		"temperature": body.Temperature,
		"top_p":       body.TopP,
		"stream":      true,
		"stop":        body.Stop,
		"prompt":      body.Prompt,
		"suffix":      body.Suffix,
	}
	resp, err := doRequest(ctx, http.MethodPost, a.buildURL(endpoint), headers, payload, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	raw := streamSSE(ctx, resp)
	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		for data := range raw.Ch {
			choices, _ := data["choices"].([]any)
			if len(choices) == 0 {
				continue
			}
			choice, _ := choices[0].(map[string]any)
			delta, _ := choice["delta"].(map[string]any)
			text := stringValue(delta["content"])
			if text == "" {
				continue
			}
			chunk := ChatChunk(ChatChunkOptions{Content: &text, Model: body.Model})
			select {
			case out <- chunk:
			case <-ctx.Done():
				sendErr = ctx.Err()
			}
			if sendErr != nil {
				break
			}
		}
		if raw.Err != nil {
			if err := <-raw.Err; err != nil && sendErr == nil {
				sendErr = err
			}
		}
		errCh <- sendErr
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}

// Embed 调用 Vertex 的 predict 端点做向量化。
func (a *VertexAIApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	headers, err := a.getAuthHeaders(ctx)
	if err != nil {
		return nil, err
	}
	var textInputs []string
	switch input := body.Input.(type) {
	case []string:
		for _, item := range input {
			textInputs = append(textInputs, item)
		}
	case []any:
		for _, item := range input {
			if s, ok := item.(string); ok {
				textInputs = append(textInputs, s)
			} else {
				raw, _ := json.Marshal(item)
				textInputs = append(textInputs, string(raw))
			}
		}
	default:
		if s, ok := body.Input.(string); ok {
			textInputs = []string{s}
		} else {
			raw, _ := json.Marshal(body.Input)
			textInputs = []string{string(raw)}
		}
	}
	instances := make([]any, 0, len(textInputs))
	for _, text := range textInputs {
		instances = append(instances, map[string]any{"content": text})
	}
	endpoint := "publishers/google/models/" + body.Model + ":predict"
	resp, err := doRequest(ctx, http.MethodPost, a.buildURL(endpoint), headers, map[string]any{"instances": instances}, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[struct {
		Predictions []struct {
			Embeddings struct {
				Values []float64 `json:"values"`
			} `json:"embeddings"`
		} `json:"predictions"`
	}](resp)
	if err != nil {
		return nil, err
	}
	vectors := make([][]float64, 0, len(data.Predictions))
	for _, prediction := range data.Predictions {
		vectors = append(vectors, prediction.Embeddings.Values)
	}
	return Embedding(EmbeddingOptions{Data: vectors, Model: body.Model}), nil
}

// Rerank 不支持。
func (a *VertexAIApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	return nil, fmt.Errorf("Reranking is not supported by VertexAI")
}

// List 不支持。
func (a *VertexAIApi) List(ctx context.Context) ([]Model, error) {
	return nil, fmt.Errorf("VertexAI provider does not support model listing.")
}
