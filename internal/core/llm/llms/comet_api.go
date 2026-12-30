// 文件用途：CometAPI provider（聚合多家模型的 OpenAI 兼容端点，带配置校验、模型过滤与错误映射）。
// 来源：core/llm/llms/CometAPI.ts
package llms

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/packages/llm_info"
)

// CometAPIError 是 CometAPI 的通用错误。
type CometAPIError struct {
	Message    string
	Code       string
	StatusCode int
}

// Error 实现 error。
func (e *CometAPIError) Error() string { return e.Message }

// NewCometAPIError 构造带 code/status 的错误。
func NewCometAPIError(message, code string, statusCode int) *CometAPIError {
	return &CometAPIError{Message: message, Code: code, StatusCode: statusCode}
}

// CometAPIAuthenticationError 是鉴权失败错误。
type CometAPIAuthenticationError struct {
	CometAPIError
}

// NewCometAPIAuthenticationError 构造默认文案的鉴权错误。
func NewCometAPIAuthenticationError(message string) *CometAPIAuthenticationError {
	if message == "" {
		message = "Invalid CometAPI API key"
	}
	return &CometAPIAuthenticationError{CometAPIError: CometAPIError{Message: message, Code: "AUTHENTICATION_ERROR", StatusCode: 401}}
}

// CometAPIQuotaExceededError 是配额/限流错误。
type CometAPIQuotaExceededError struct {
	CometAPIError
}

// NewCometAPIQuotaExceededError 构造默认文案的配额错误。
func NewCometAPIQuotaExceededError(message string) *CometAPIQuotaExceededError {
	if message == "" {
		message = "CometAPI quota exceeded"
	}
	return &CometAPIQuotaExceededError{CometAPIError: CometAPIError{Message: message, Code: "QUOTA_EXCEEDED", StatusCode: 429}}
}

var cometAPIIgnorePatterns = []string{
	// 图片生成模型
	"dall-e", "dalle", "midjourney", "mj_", "stable-diffusion", "sd-", "flux-",
	"playground-v", "ideogram", "recraft-", "black-forest-labs", "/recraft-v3",
	"recraftv3", "stability-ai/", "sdxl",
	// 音频生成模型
	"suno_", "tts", "whisper",
	// 视频生成模型
	"runway", "luma_", "luma-", "veo", "kling_", "minimax_video", "hunyuan-t1",
	// 工具类模型
	"embedding", "search-gpts", "files_retrieve", "moderation",
}

var cometAPIRecommendedModels = []string{
	"gpt-5.1", "gpt-5-chat-latest", "chatgpt-4o-latest", "gpt-5-mini", "gpt-5-nano",
	"gpt-5", "gpt-4.1-mini", "gpt-4.1-nano", "gpt-4.1", "gpt-4o-mini",
	"o4-mini-2025-04-16", "o3-pro-2025-06-10",
	"claude-sonnet-4-6", "claude-opus-4-6", "claude-opus-4-1-20250805",
	"claude-opus-4-1-20250805-thinking", "claude-sonnet-4-20250514",
	"claude-sonnet-4-20250514-thinking", "claude-3-7-sonnet-latest", "claude-3-5-haiku-latest",
	"gemini-3.1-pro-preview", "gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.5-flash-lite",
	"grok-4-0709", "grok-3", "grok-3-mini", "grok-2-image-1212",
	"deepseek-v3.1", "deepseek-v3", "deepseek-r1-0528", "deepseek-chat", "deepseek-reasoner",
	"qwen3-30b-a3b", "qwen3-coder-plus-2025-07-22",
}

var cometAPIModelPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^gpt-`),
	regexp.MustCompile(`(?i)^claude-`),
	regexp.MustCompile(`(?i)^gemini-`),
	regexp.MustCompile(`(?i)^grok`),
	regexp.MustCompile(`(?i)^deepseek`),
	regexp.MustCompile(`(?i)^qwen`),
	regexp.MustCompile(`(?i)^text-`),
	regexp.MustCompile(`(?i)^chat`),
}

// NewCometAPI 构造 CometAPI provider。
func NewCometAPI(options core.LLMOptions) *OpenAI {
	cometAPIValidateConfig(options)
	defaults := core.LLMOptions{
		APIBase: "https://api.cometapi.com/v1/",
		Model:   "gpt-4o-mini",
	}
	o := NewOpenAIWithDefaults("cometapi", defaults, options)

	// 用 cometapi 专属目录元数据对齐上下文窗口（尽量精确匹配，失败忽略）。
	for _, p := range llm_info.AllModelProviders {
		if p.ID != "cometapi" {
			continue
		}
		for _, m := range p.Models {
			matched := false
			if m.Regex != nil {
				matched = m.Regex.MatchString(o.Model)
			} else {
				matched = m.Model == o.Model
			}
			if matched && m.ContextLength > 0 {
				o.ContextLengthValue = m.ContextLength
				break
			}
		}
	}

	o.ListModelsFn = func(self *OpenAI, ctx context.Context) ([]string, error) {
		allModels, err := cometAPIListModels(self, ctx)
		if err != nil {
			statusCode := cometAPIStatusOf(err)
			errorMessage := err.Error()
			switch {
			case statusCode == 401:
				return nil, NewCometAPIAuthenticationError("CometAPI authentication failed. Please check your API key.")
			case statusCode == 429:
				return nil, NewCometAPIQuotaExceededError("CometAPI rate limit exceeded. Please try again later.")
			case statusCode >= 400 && statusCode < 500:
				return nil, NewCometAPIError("CometAPI client error: "+errorMessage, "CLIENT_ERROR", statusCode)
			case statusCode >= 500:
				fmt.Println("CometAPI server error, falling back to recommended models:", errorMessage)
				return append([]string{}, cometAPIRecommendedModels...), nil
			default:
				fmt.Println("CometAPI: Failed to fetch model list, using recommended models", errorMessage)
				return append([]string{}, cometAPIRecommendedModels...), nil
			}
		}
		filtered := cometAPIFilterChatModels(allModels)
		if len(filtered) < 5 {
			fmt.Println("CometAPI: Limited models available, using recommended set")
			return append([]string{}, cometAPIRecommendedModels...), nil
		}
		return filtered, nil
	}

	o.StreamChatFn = func(self *OpenAI, ctx context.Context, messages []core.ChatMessage, opts core.CompletionOptions, emit func(core.ChatMessage) error) error {
		err := self.DefaultStreamChat(ctx, messages, opts, emit)
		if err == nil {
			return nil
		}
		statusCode := llm.HTTPStatus(err)
		errorMessage := err.Error()
		switch {
		case statusCode == 401:
			return NewCometAPIAuthenticationError("CometAPI authentication failed during chat completion")
		case statusCode == 429:
			return NewCometAPIQuotaExceededError("CometAPI rate limit exceeded during chat completion")
		case strings.Contains(errorMessage, "model") && strings.Contains(errorMessage, "not found"):
			return NewCometAPIError(fmt.Sprintf("Model %q is not available on CometAPI. Please check available models.", self.Model), "MODEL_NOT_FOUND", 404)
		default:
			return NewCometAPIError("CometAPI chat completion failed: "+errorMessage, "COMPLETION_ERROR", statusCode)
		}
	}
	return o
}

func cometAPIValidateConfig(options core.LLMOptions) {
	if options.APIKey == "" {
		if os.Getenv("NODE_ENV") != "test" {
			fmt.Println("CometAPI: No API key provided. Requests will fail until an API key is configured. Get one at https://api.cometapi.com/console/token")
		}
		return
	}
	if options.APIBase != "" && !cometAPIIsValidAPIBase(options.APIBase) {
		panic(fmt.Sprintf("Invalid CometAPI base URL: %s. Expected https://api.cometapi.com/v1/ or compatible endpoint", options.APIBase))
	}
	if options.Model != "" && !cometAPIIsValidModelFormat(options.Model) && os.Getenv("NODE_ENV") != "test" {
		fmt.Printf("CometAPI: Model %q may not be supported. Check CometAPI documentation for available models.\n", options.Model)
	}
}

func cometAPIIsValidAPIBase(apiBase string) bool {
	parsed, err := url.Parse(apiBase)
	if err != nil {
		return false
	}
	return parsed.Scheme == "https" &&
		(parsed.Hostname() == "api.cometapi.com" ||
			strings.HasSuffix(parsed.Hostname(), ".cometapi.com") ||
			strings.Contains(apiBase, "v1"))
}

func cometAPIIsValidModelFormat(model string) bool {
	for _, pattern := range cometAPIModelPatterns {
		if pattern.MatchString(model) {
			return true
		}
	}
	return false
}

func cometAPIFilterChatModels(models []string) []string {
	filtered := make([]string, 0, len(models))
	for _, model := range models {
		name := strings.ToLower(model)
		ignore := false
		for _, pattern := range cometAPIIgnorePatterns {
			if strings.Contains(name, strings.ToLower(pattern)) {
				ignore = true
				break
			}
		}
		if !ignore {
			filtered = append(filtered, model)
		}
	}
	return filtered
}

// cometAPIListModels 发 GET models 并返回模型 id 列表。
func cometAPIListModels(self *OpenAI, ctx context.Context) ([]string, error) {
	endpoint, err := self.GetEndpoint("models")
	if err != nil {
		return nil, err
	}
	resp, err := fetchWithClient(ctx, self.HTTPClient, "GET", endpoint.String(), nil, self.GetHeaders())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return nil, &statusError{status: resp.StatusCode, message: text}
	}
	text, err := responseText(resp)
	if err != nil {
		return nil, err
	}
	parsed := decodeJSONMap([]byte(text))
	items, ok := parsed["data"].([]any)
	if !ok {
		return []string{}, nil
	}
	ids := make([]string, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			if id := str(m["id"]); id != "" {
				ids = append(ids, id)
			}
		}
	}
	return ids, nil
}

// statusError 携带 HTTP 状态码的错误，配合 llm.HTTPStatus 之外的自有路径使用。
type statusError struct {
	status  int
	message string
}

// Error 实现 error。
func (e *statusError) Error() string { return e.message }

// cometAPIStatusOf 取错误的 HTTP 状态码（兼容 annotated 与自有错误）。
func cometAPIStatusOf(err error) int {
	if status := llm.HTTPStatus(err); status != 0 {
		return status
	}
	var se *statusError
	if errors.As(err, &se) {
		return se.status
	}
	return 0
}
