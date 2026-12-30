// 文件用途：AskSage provider：token 获取与缓存、请求参数转换、JSON/表单调用与响应解析。
// 来源：core/llm/llms/Asksage.ts
package llms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
)

const (
	askSageDefaultAPIURL     = "https://api.asksage.ai/server"
	askSageDefaultUserAPIURL = "https://api.asksage.ai/user"
	askSageTokenTTL          = time.Hour
)

// askSageCompletionOptions 是 AskSage 的扩展补全参数。
type askSageCompletionOptions struct {
	core.CompletionOptions
	Mode         string
	Persona      *int
	SystemPrompt string
	// AskSage 只在 low/medium/high 里取值，其他级别原样传给 provider。
	ReasoningEffort string
	DeepAgentID     *int
	Streaming       *bool
	File            any
}

// Asksage 是 AskSage provider。
type Asksage struct {
	llm.BaseLLM
	email      string
	userAPIURL string
	tokenMu    sync.Mutex
	sessionTok string
	tokenAt    time.Time
}

// NewAsksage 创建 AskSage provider。
func NewAsksage(options llm.LLMOptions) *Asksage {
	if options.APIBase == "" {
		options.APIBase = askSageDefaultAPIURL
	}
	if options.Model == "" {
		options.Model = "gpt-4o"
	}
	a := &Asksage{BaseLLM: llm.NewBaseLLM("askSage", options)}
	if a.APIVersion == "" {
		a.APIVersion = "v1.2.4"
	}
	a.email = os.Getenv("ASKSAGE_EMAIL")
	a.userAPIURL = os.Getenv("ASKSAGE_USER_API_URL")
	if a.userAPIURL == "" {
		a.userAPIURL = askSageDefaultUserAPIURL
	}
	a.StreamChatHook = a.streamChat
	a.StreamCompleteHook = a.streamComplete
	return a
}

func (a *Asksage) getSessionToken(ctx context.Context) (string, error) {
	if a.APIKey == "" {
		return "", errors.New("AskSage adapter: missing ASKSAGE_API_KEY. Provide it in your environment variables or .env file.")
	}
	if a.email == "" {
		return a.APIKey, nil
	}
	url := strings.TrimSuffix(a.userAPIURL, "/") + "/get-token-with-api-key"
	payload, _ := json.Marshal(map[string]string{"email": a.email, "api_key": a.APIKey})
	resp, err := a.Fetch(ctx, http.MethodPost, url, payload, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var data struct {
		Status   any `json:"status"`
		Response struct {
			AccessToken string `json:"access_token"`
		} `json:"response"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return "", err
	}
	if fmt.Sprint(data.Status) != "200" {
		return "", errors.New("Error getting access token: " + fmt.Sprintf("%v", data))
	}
	return data.Response.AccessToken, nil
}

func (a *Asksage) getToken(ctx context.Context) (string, error) {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	if a.sessionTok != "" && time.Since(a.tokenAt) <= askSageTokenTTL {
		return a.sessionTok, nil
	}
	token, err := a.getSessionToken(ctx)
	if err != nil {
		return "", err
	}
	a.sessionTok = token
	a.tokenAt = time.Now()
	return token, nil
}

func (a *Asksage) clearToken() {
	a.tokenMu.Lock()
	defer a.tokenMu.Unlock()
	a.sessionTok = ""
	a.tokenAt = time.Time{}
}

func isFileLike(value any) bool {
	if value == nil {
		return false
	}
	switch v := value.(type) {
	case []byte:
		return true
	case string:
		return true
	case map[string]any:
		for _, key := range []string{"path", "name", "type"} {
			if _, ok := v[key]; ok {
				return true
			}
		}
	}
	return false
}

func (a *Asksage) toFormData(args map[string]any) ([]byte, string, error) {
	var buf bytes.Buffer
	form := multipart.NewWriter(&buf)
	for key, value := range args {
		if value == nil {
			continue
		}
		switch v := value.(type) {
		case []byte:
			part, err := form.CreateFormFile(key, "file")
			if err != nil {
				return nil, "", err
			}
			part.Write(v)
		case string:
			if err := form.WriteField(key, v); err != nil {
				return nil, "", err
			}
		default:
			raw, err := json.Marshal(v)
			if err != nil {
				return nil, "", err
			}
			if err := form.WriteField(key, string(raw)); err != nil {
				return nil, "", err
			}
		}
	}
	if err := form.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), form.FormDataContentType(), nil
}

func (a *Asksage) convertMessage(message core.ChatMessage) map[string]string {
	user := "me"
	if message.Role == "assistant" {
		user = "gpt"
	}
	content := ""
	if text, ok := message.Content.(string); ok {
		content = text
	} else {
		parts, _ := llm.ContentParts(message.Content)
		var sb strings.Builder
		for _, part := range parts {
			if part.Type == "text" {
				sb.WriteString(part.Text)
			}
		}
		content = sb.String()
	}
	return map[string]string{"user": user, "message": content}
}

func (a *Asksage) convertToolToAskSageTool(tool core.Tool) map[string]any {
	return map[string]any{
		"type": tool.Type,
		"function": map[string]any{
			"name":        tool.Function.Name,
			"description": tool.Function.Description,
			"parameters":  tool.Function.Parameters,
		},
	}
}

func (a *Asksage) convertArgs(options askSageCompletionOptions, messages []core.ChatMessage) map[string]any {
	var formattedMessage any
	if len(messages) == 1 {
		formattedMessage = messages[0].Content
	} else {
		converted := make([]map[string]string, 0, len(messages))
		for _, message := range messages {
			converted = append(converted, a.convertMessage(message))
		}
		formattedMessage = converted
	}

	args := map[string]any{
		"message":          formattedMessage,
		"model":            options.Model,
		"mode":             "chat",
		"limit_references": 0,
		"system_prompt":    firstNonEmpty(options.SystemPrompt, os.Getenv("ASKSAGE_SYSTEM_PROMPT"), "You are an expert software developer. You give helpful and concise responses."),
	}
	if options.Temperature != nil {
		args["temperature"] = *options.Temperature
	} else {
		args["temperature"] = 0.0
	}
	if len(options.Tools) > 0 {
		tools := make([]map[string]any, 0, len(options.Tools))
		for _, tool := range options.Tools {
			tools = append(tools, a.convertToolToAskSageTool(tool))
		}
		args["tools"] = tools
	}
	if options.ToolChoice != nil {
		args["tool_choice"] = options.ToolChoice
	}
	if options.Persona != nil {
		args["persona"] = *options.Persona
	}
	if options.ReasoningEffort != "" {
		args["reasoning_effort"] = options.ReasoningEffort
	}
	if options.DeepAgentID != nil {
		args["deep_agent_id"] = *options.DeepAgentID
	}
	if options.Streaming != nil {
		args["streaming"] = *options.Streaming
	}
	if options.File != nil {
		args["file"] = options.File
	}
	return args
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func (a *Asksage) getHeaders(ctx context.Context, hasFile bool) (map[string]string, error) {
	token, err := a.getToken(ctx)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{
		"accept":          "application/json",
		"x-access-tokens": token,
	}
	if !hasFile {
		headers["Content-Type"] = "application/json"
	}
	return headers, nil
}

func (a *Asksage) getEndpoint(endpoint string) (string, error) {
	if a.APIBase == "" {
		return "", errors.New("No API base URL provided. Please set the 'apiBase' option.")
	}
	return strings.TrimSuffix(a.APIBase, "/") + "/" + endpoint, nil
}

type askSageToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type askSageResponse struct {
	Text    string `json:"text"`
	Answer  string `json:"answer"`
	Message string `json:"message"`
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	ToolCalls []askSageToolCall `json:"tool_calls"`
}

func (r askSageResponse) content() string {
	if r.Text != "" {
		return r.Text
	}
	if r.Answer != "" {
		return r.Answer
	}
	if r.Message != "" {
		return r.Message
	}
	if len(r.Choices) > 0 {
		return r.Choices[0].Message.Content
	}
	return ""
}

func (r askSageResponse) toolCalls() []askSageToolCall {
	if len(r.ToolCalls) > 0 {
		return r.ToolCalls
	}
	return nil
}

// doQuery 发一次 AskSage 请求并返回解析结果。
func (a *Asksage) doQuery(ctx context.Context, args map[string]any) (*askSageResponse, error) {
	hasFile := isFileLike(args["file"])
	endpoint, err := a.getEndpoint(map[bool]string{true: "query_with_file", false: "query"}[hasFile])
	if err != nil {
		return nil, err
	}
	var body []byte
	headers, err := a.getHeaders(ctx, hasFile)
	if err != nil {
		return nil, err
	}
	if hasFile {
		var contentType string
		body, contentType, err = a.toFormData(args)
		if err != nil {
			return nil, err
		}
		headers["Content-Type"] = contentType
	} else {
		body, err = json.Marshal(args)
		if err != nil {
			return nil, err
		}
	}

	resp, err := a.Fetch(ctx, http.MethodPost, endpoint, body, headers)
	if err != nil {
		return nil, fmt.Errorf("AskSage client error: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 499 {
		return &askSageResponse{}, nil // 用户中止
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if resp.StatusCode == 401 {
			a.clearToken()
		}
		return nil, fmt.Errorf("AskSage client error: AskSage API error: %d %s", resp.StatusCode, resp.Status)
	}
	var data askSageResponse
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, fmt.Errorf("AskSage client error: %w", err)
	}
	return &data, nil
}

func (a *Asksage) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	if strings.TrimSpace(prompt) == "" {
		return core.PromptLog{}, errors.New("Prompt must be a non-empty string.")
	}
	messages := []core.ChatMessage{{Role: "user", Content: prompt}}
	args := a.convertArgs(askSageCompletionOptions{CompletionOptions: options}, messages)
	data, err := a.doQuery(ctx, args)
	if err != nil {
		return core.PromptLog{}, err
	}
	return core.PromptLog{}, emit(data.content())
}

func (a *Asksage) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	args := a.convertArgs(askSageCompletionOptions{CompletionOptions: options}, messages)
	data, err := a.doQuery(ctx, args)
	if err != nil {
		return core.PromptLog{}, err
	}
	message := core.ChatMessage{Role: "assistant", Content: data.content()}
	for _, call := range data.toolCalls() {
		fn := core.ToolCallFunction{Name: call.Function.Name, Arguments: call.Function.Arguments}
		message.ToolCalls = append(message.ToolCalls, core.ToolCallDelta{ID: call.ID, Type: call.Type, Function: &fn})
	}
	return core.PromptLog{}, emit(message)
}
