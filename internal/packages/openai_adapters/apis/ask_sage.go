// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：AskSage 适配器——OpenAI 协议 ↔ AskSage /query 接口，含会话令牌缓存
// 与把非流式响应包装成流式块。
// 来源：packages/openai-adapters/src/apis/AskSage.ts
package apis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	askSageDefaultAPIURL     = "https://api.asksage.ai/server"
	askSageDefaultUserAPIURL = "https://api.asksage.ai/user"
	askSageTokenTTL          = 3600000 // 1 小时（毫秒）
)

// AskSageApi 实现 BaseLlmApi；模型配置为显式给定。
type AskSageApi struct {
	Config     LlmConfig
	APIBase    string
	UserAPIURL string
	apiKey     string
	email      string

	mu             sync.Mutex
	sessionToken   string
	tokenTimestamp int64
}

// NewAskSageApi 构造 AskSage 适配器。
func NewAskSageApi(config LlmConfig) *AskSageApi {
	apiBase := config.APIBase
	if apiBase == "" {
		apiBase = askSageDefaultAPIURL
	}
	userAPIURL := config.Env["userApiUrl"]
	if userAPIURL == "" {
		userAPIURL = askSageDefaultUserAPIURL
	}
	return &AskSageApi{
		Config:     config,
		APIBase:    apiBase,
		UserAPIURL: userAPIURL,
		apiKey:     config.APIKey,
		email:      config.Env["email"],
	}
}

func (a *AskSageApi) clearTokenCache() {
	a.mu.Lock()
	a.sessionToken = ""
	a.tokenTimestamp = 0
	a.mu.Unlock()
}

// getSessionToken 用 apiKey + email 换会话令牌；无 email 时直接用 apiKey。
func (a *AskSageApi) getSessionToken(ctx context.Context) (string, error) {
	if a.apiKey == "" {
		return "", errors.New("AskSage adapter: missing apiKey. Provide it in your configuration.")
	}
	if a.email == "" {
		return a.apiKey, nil
	}
	endpoint := strings.TrimRight(a.UserAPIURL, "/") + "/get-token-with-api-key"
	payload := map[string]any{"email": a.email, "api_key": a.apiKey}
	resp, err := doRequest(ctx, http.MethodPost, endpoint, map[string]string{"Content-Type": "application/json"}, payload, a.Config.RequestOptions)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return "", err
	}
	status := askSageStatusValue(data["status"])
	if status != 200 {
		return "", errors.New("Error getting access token: " + string(raw))
	}
	response, _ := data["response"].(map[string]any)
	token, _ := response["access_token"].(string)
	return token, nil
}

// askSageStatusValue 接受数字或字符串形式的 status。
func askSageStatusValue(raw any) int {
	switch v := raw.(type) {
	case float64:
		return int(v)
	case string:
		var parsed int
		fmt.Sscanf(v, "%d", &parsed)
		return parsed
	}
	return 0
}

// getToken 返回缓存令牌，过期或缺失时重新获取；失败不缓存，便于重试。
func (a *AskSageApi) getToken(ctx context.Context) (string, error) {
	a.mu.Lock()
	if a.sessionToken != "" && time.Now().UnixMilli()-a.tokenTimestamp <= askSageTokenTTL {
		token := a.sessionToken
		a.mu.Unlock()
		return token, nil
	}
	a.mu.Unlock()

	token, err := a.getSessionToken(ctx)
	if err != nil {
		a.clearTokenCache()
		return "", err
	}
	a.mu.Lock()
	a.sessionToken = token
	a.tokenTimestamp = time.Now().UnixMilli()
	a.mu.Unlock()
	return token, nil
}

func (a *AskSageApi) getHeaders(ctx context.Context) (map[string]string, error) {
	token, err := a.getToken(ctx)
	if err != nil {
		return nil, err
	}
	return map[string]string{
		"accept":          "application/json",
		"Content-Type":    "application/json",
		"x-access-tokens": token,
	}, nil
}

// askSageContentText 把字符串或文本块数组压成纯文本。
func askSageContentText(content any) (string, bool) {
	switch c := content.(type) {
	case string:
		return c, true
	case []any:
		var parts []string
		for _, raw := range c {
			if part, ok := raw.(map[string]any); ok && part["type"] == "text" {
				if text, ok := part["text"].(string); ok {
					parts = append(parts, text)
				}
			}
		}
		return strings.Join(parts, "\n"), true
	}
	return "", false
}

// convertMessages 把 OpenAI 消息转成 AskSage 的 system_prompt 与消息数组。
func (a *AskSageApi) convertMessages(messages []ChatCompletionMessageParam) (string, []map[string]any) {
	systemPrompt := ""
	messageArray := []map[string]any{}
	for _, msg := range messages {
		switch msg.Role {
		case "system":
			if text, ok := askSageContentText(msg.Content); ok {
				systemPrompt = text
			}
		case "user":
			content, _ := askSageContentText(msg.Content)
			messageArray = append(messageArray, map[string]any{"user": "me", "message": content})
		case "assistant":
			content, _ := askSageContentText(msg.Content)
			if content != "" {
				messageArray = append(messageArray, map[string]any{"user": "gpt", "message": content})
			}
		case "tool":
			content := ""
			if s, ok := msg.Content.(string); ok {
				content = s
			} else if raw, err := json.Marshal(msg.Content); err == nil {
				content = string(raw)
			}
			messageArray = append(messageArray, map[string]any{
				"user":    "me",
				"message": fmt.Sprintf("Tool result for %s:\n%s", msg.ToolCallID, content),
			})
		}
	}
	return systemPrompt, messageArray
}

// convertTools 把 OpenAI 工具转成 AskSage 工具；非 function 工具报错。
func (a *AskSageApi) convertTools(tools []ChatCompletionTool) ([]map[string]any, error) {
	if len(tools) == 0 {
		return nil, nil
	}
	out := make([]map[string]any, 0, len(tools))
	for _, tool := range tools {
		if tool.Type != "function" {
			return nil, fmt.Errorf("Unsupported tool type: %s", tool.Type)
		}
		out = append(out, map[string]any{
			"type": tool.Type,
			"function": map[string]any{
				"name":        tool.Function.Name,
				"description": tool.Function.Description,
				"parameters":  tool.Function.Parameters,
			},
		})
	}
	return out, nil
}

// convertToolChoice 把 OpenAI tool_choice 转成 AskSage 形态。
func (a *AskSageApi) convertToolChoice(toolChoice any) any {
	if toolChoice == nil {
		return nil
	}
	if s, ok := toolChoice.(string); ok {
		if s == "auto" || s == "none" {
			return s
		}
		return nil
	}
	if m, ok := toolChoice.(map[string]any); ok {
		if fn, ok := m["function"].(map[string]any); ok {
			return map[string]any{
				"type":     "function",
				"function": map[string]any{"name": fn["name"]},
			}
		}
	}
	return nil
}

// buildRequestBody 从 OpenAI 参数构造 AskSage 请求体。
func (a *AskSageApi) buildRequestBody(body ChatCompletionCreateParams) (map[string]any, error) {
	systemPrompt, messageArray := a.convertMessages(body.Messages)

	var message any = messageArray
	if len(messageArray) == 1 && systemPrompt == "" {
		message = messageArray[0]["message"]
	}
	temperature := 0.0
	if body.Temperature != nil {
		temperature = *body.Temperature
	}
	requestBody := map[string]any{
		"message":          message,
		"model":            body.Model,
		"temperature":      temperature,
		"mode":             "chat",
		"limit_references": 0,
	}
	if systemPrompt != "" {
		requestBody["system_prompt"] = systemPrompt
	}
	tools, err := a.convertTools(body.Tools)
	if err != nil {
		return nil, err
	}
	if tools != nil {
		requestBody["tools"] = tools
	}
	if toolChoice := a.convertToolChoice(body.ToolChoice); toolChoice != nil {
		requestBody["tool_choice"] = toolChoice
	}
	return requestBody, nil
}

// askSageRawToolCalls 从响应里取出工具调用列表（顶层 tool_calls 或 choices[0].message.tool_calls）。
func askSageRawToolCalls(data map[string]any) []map[string]any {
	var raw any
	if v, ok := data["tool_calls"]; ok && v != nil {
		raw = v
	} else if choices, ok := data["choices"].([]any); ok && len(choices) > 0 {
		if choice, ok := choices[0].(map[string]any); ok {
			if message, ok := choice["message"].(map[string]any); ok {
				raw = message["tool_calls"]
			}
		}
	}
	items, _ := raw.([]any)
	out := []map[string]any{}
	for _, item := range items {
		tc, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if fn, ok := tc["function"].(map[string]any); ok {
			if name, _ := fn["name"].(string); name != "" {
				out = append(out, tc)
			}
		}
	}
	return out
}

// askSageFinishReason 读取 choices[0].finish_reason。
func askSageFinishReason(data map[string]any) string {
	if choices, ok := data["choices"].([]any); ok && len(choices) > 0 {
		if choice, ok := choices[0].(map[string]any); ok {
			reason, _ := choice["finish_reason"].(string)
			return reason
		}
	}
	return ""
}

// askSageContent 从各种响应形态里取正文。
func askSageContent(data map[string]any) string {
	for _, key := range []string{"text", "answer", "message"} {
		if s, ok := data[key].(string); ok && s != "" {
			return s
		}
	}
	if choices, ok := data["choices"].([]any); ok && len(choices) > 0 {
		if choice, ok := choices[0].(map[string]any); ok {
			if message, ok := choice["message"].(map[string]any); ok {
				if s, ok := message["content"].(string); ok {
					return s
				}
			}
		}
	}
	return ""
}

// askSageToolCalls 把原始工具调用转换成 OpenAI 形态。
func askSageToolCalls(raw []map[string]any) []ChatCompletionMessageToolCall {
	out := make([]ChatCompletionMessageToolCall, 0, len(raw))
	for _, tc := range raw {
		fn, _ := tc["function"].(map[string]any)
		id, _ := tc["id"].(string)
		name, _ := fn["name"].(string)
		arguments, _ := fn["arguments"].(string)
		out = append(out, ChatCompletionMessageToolCall{
			ID:   id,
			Type: "function",
			Function: ToolCallFunction{
				Name:      name,
				Arguments: arguments,
			},
		})
	}
	return out
}

// parseResponse 把 AskSage 响应转成 OpenAI ChatCompletion。
func (a *AskSageApi) parseResponse(data map[string]any, model string) *ChatCompletion {
	content := askSageContent(data)
	toolCalls := askSageToolCalls(askSageRawToolCalls(data))
	finishReason := FinishReasonFromProvider(askSageFinishReason(data), len(toolCalls) > 0)
	if finishReason == nil {
		if len(toolCalls) > 0 {
			finishReason = stringPtr("tool_calls")
		} else {
			finishReason = stringPtr("stop")
		}
	}
	var contentPtr *string
	if content != "" {
		contentPtr = &content
	}
	return &ChatCompletion{
		ID:      uuid.NewString(),
		Object:  "chat.completion",
		Model:   model,
		Created: time.Now().Unix(),
		Choices: []ChatCompletionChoice{{
			Index:        0,
			FinishReason: finishReason,
			Message: ChatCompletionMessage{
				Role:      "assistant",
				Content:   contentPtr,
				ToolCalls: toolCalls,
			},
		}},
	}
}

// query 发送 AskSage /query 请求并解析 JSON；错误统一带 AskSage 前缀。
func (a *AskSageApi) query(ctx context.Context, body ChatCompletionCreateParams) (map[string]any, error) {
	requestBody, err := a.buildRequestBody(body)
	if err != nil {
		return nil, err
	}
	endpoint := strings.TrimRight(a.APIBase, "/") + "/query"
	headers, err := a.getHeaders(ctx)
	if err != nil {
		return nil, fmt.Errorf("AskSage client error: %w", err)
	}
	resp, err := doRequest(ctx, http.MethodPost, endpoint, headers, requestBody, a.Config.RequestOptions)
	if err != nil {
		return nil, fmt.Errorf("AskSage client error: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("AskSage client error: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == 401 {
			a.clearTokenCache()
		}
		apiErr := fmt.Errorf("AskSage API error: %d %s: %s", resp.StatusCode, http.StatusText(resp.StatusCode), strings.TrimSpace(string(raw)))
		return nil, fmt.Errorf("AskSage client error: %w", apiErr)
	}
	var data map[string]any
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, fmt.Errorf("AskSage client error: %w", err)
	}
	return data, nil
}

// ChatCompletionNonStream 非流式对话补全。
func (a *AskSageApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	data, err := a.query(ctx, body)
	if err != nil {
		return nil, err
	}
	return a.parseResponse(data, body.Model), nil
}

// ChatCompletionStream AskSage 无真正 SSE：把非流式响应拆成内容块、工具块与结束块。
func (a *AskSageApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	data, err := a.query(ctx, body)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	content := askSageContent(data)
	validToolCalls := askSageRawToolCalls(data)

	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		if content != "" {
			text := content
			out <- ChatChunk(ChatChunkOptions{Content: &text, Model: body.Model})
		}
		for i, tc := range validToolCalls {
			fn, _ := tc["function"].(map[string]any)
			id, _ := tc["id"].(string)
			name, _ := fn["name"].(string)
			arguments, _ := fn["arguments"].(string)
			index := i
			out <- chunkFromDelta(body.Model, ChatCompletionDelta{
				ToolCalls: []ChatCompletionMessageToolCall{{
					ID:       id,
					Type:     "function",
					Index:    &index,
					Function: ToolCallFunction{Name: name, Arguments: arguments},
				}},
			})
		}
		finishReason := FinishReasonFromProvider(askSageFinishReason(data), len(validToolCalls) > 0)
		if finishReason == nil {
			if len(validToolCalls) > 0 {
				finishReason = stringPtr("tool_calls")
			} else {
				finishReason = stringPtr("stop")
			}
		}
		out <- ChatChunk(ChatChunkOptions{Content: nil, Model: body.Model, FinishReason: finishReason})
		errCh <- nil
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}

// CompletionNonStream 不支持旧版补全接口。
func (a *AskSageApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errors.New("AskSage does not support legacy completions API")
}

// CompletionStream 不支持旧版补全接口。
func (a *AskSageApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	return errorStream[Completion](errors.New("AskSage does not support legacy completions API"))
}

// FimStream 不支持 FIM。
func (a *AskSageApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errors.New("AskSage does not support FIM"))
}

// Embed 不支持向量化。
func (a *AskSageApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	return nil, errors.New("AskSage does not support embeddings")
}

// Rerank 不支持重排。
func (a *AskSageApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	return nil, errors.New("AskSage does not support reranking")
}

// List 返回空列表（模型由配置显式给出）。
func (a *AskSageApi) List(ctx context.Context) ([]Model, error) {
	return []Model{}, nil
}
