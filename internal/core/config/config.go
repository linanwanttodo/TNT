// 配置层对外入口：由 ModelConfig 构造 LLM API、填充 Ollama 上下文窗口、
// 取出 chat 模型并创建平台 API 客户端。
// 来源：core/config/index.ts
package config

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// 67: 模型配置最小投影（对应 @tnt/config-yaml 的 ModelConfig 中被本层用到的字段）。
// shortcut: @tnt/config-yaml（batch 04）尚未落盘，先定义本地最小结构；落盘后改为引用 packages/config_yaml.ModelConfig。
type ModelConfig struct {
	Name                     string                 `json:"name,omitempty"`
	Title                    string                 `json:"title,omitempty"`
	Provider                 string                 `json:"provider"`
	Model                    string                 `json:"model"`
	APIKey                   string                 `json:"apiKey,omitempty"`
	APIBase                  string                 `json:"apiBase,omitempty"`
	ContextLength            *int                   `json:"contextLength,omitempty"`
	MaxTokens                *int                   `json:"maxTokens,omitempty"`
	DefaultCompletionOptions *YamlCompletionOptions `json:"defaultCompletionOptions,omitempty"`
	Roles                    []string               `json:"roles,omitempty"`
	Capabilities             []string               `json:"capabilities,omitempty"`
	Env                      map[string]string      `json:"env,omitempty"`
	RequestOptions           *core.RequestOptions   `json:"requestOptions,omitempty"`
	SourceFile               string                 `json:"sourceFile,omitempty"`
	IsFromAutoDetect         bool                   `json:"isFromAutoDetect,omitempty"`
}

// YamlCompletionOptions 是 config.yaml 模型上的 defaultCompletionOptions 投影。
type YamlCompletionOptions struct {
	ContextLength *int `json:"contextLength,omitempty"`
	MaxTokens     *int `json:"maxTokens,omitempty"`
}

// AssistantUnrolled 是展开后的 assistant 配置（对应 @tnt/config-yaml 的 AssistantUnrolled）。
// shortcut: batch 04 落盘后改为引用 packages/config_yaml.AssistantUnrolled。
type AssistantUnrolled struct {
	Name    string        `json:"name,omitempty"`
	Models  []ModelConfig `json:"models,omitempty"`
	Version string        `json:"version,omitempty"`
}

// LLMConfig 对应 @tnt/openai-adapters 的 LLMConfig。
type LLMConfig struct {
	Provider       string               `json:"provider"`
	Model          string               `json:"model"`
	APIKey         string               `json:"apiKey,omitempty"`
	APIBase        string               `json:"apiBase,omitempty"`
	RequestOptions *core.RequestOptions `json:"requestOptions,omitempty"`
	Env            map[string]string    `json:"env,omitempty"`
}

// BaseLlmApi 对应 @tnt/openai-adapters 的 BaseLlmApi。
// shortcut: batch 05（openai-adapters）尚未落盘，先用空接口占位；调用方只做透传。
type BaseLlmApi any

// DefaultApi 对应 @tnt/sdk 的 DefaultApi（仅保留调用方会用到的连接参数）。
// shortcut: batch 05（SDK 客户端）尚未落盘，先保留 basePath/accessToken。
type DefaultApi struct {
	BasePath    string
	AccessToken string
}

// constructLlmApiHook 允许在 openai-adapters 落盘后注入真实实现；默认无适配器返回 nil。
// shortcut: 待 batch 05 constructLlmApi 落盘后改为直接调用。
var constructLlmApiHook = func(config LLMConfig) BaseLlmApi { return nil }

// fetchOllamaContextLengthHook 允许测试替换 Ollama /api/show 探测；默认走真实 HTTP。
var fetchOllamaContextLengthHook = fetchOllamaContextLength

// withCorrelationHeader 附加支持排查用的安装标识请求头（只添加这一个头，
// 不覆盖 SDK 自己的 User-Agent）。
func withCorrelationHeader(requestOptions *core.RequestOptions) *core.RequestOptions {
	out := &core.RequestOptions{}
	if requestOptions != nil {
		*out = *requestOptions
	}
	headers := make(map[string]string, len(out.Headers)+1)
	for key, value := range out.Headers {
		headers[key] = value
	}
	headers["x-tnt-unique-id"] = utils.GetUniqueId()
	out.Headers = headers
	return out
}

// CreateLlmApi 由 ModelConfig 创建 LLM API 实例，无适配器时返回 nil。
func CreateLlmApi(model ModelConfig) BaseLlmApi {
	config := LLMConfig{
		Provider:       model.Provider,
		Model:          model.Model,
		APIKey:         model.APIKey,
		APIBase:        model.APIBase,
		RequestOptions: withCorrelationHeader(model.RequestOptions),
		Env:            model.Env,
	}
	return constructLlmApiHook(config)
}

// ApplyOllamaContextWindow 从 Ollama 服务端探测上下文窗口并就地写入 model。
// 只探测未显式配置窗口的 ollama 模型；探测失败时保持原值（回退 8192）。
func ApplyOllamaContextWindow(ctx context.Context, model ModelConfig) ModelConfig {
	if model.Provider != "ollama" {
		return model
	}
	if model.ContextLength != nil {
		return model
	}
	if model.DefaultCompletionOptions != nil && model.DefaultCompletionOptions.ContextLength != nil {
		return model
	}
	discovered := fetchOllamaContextLengthHook(ctx, model.APIBase, model.Model)
	if discovered == nil {
		util.GetLogger().Warn(
			"Could not read the Ollama context window from /api/show; falling back to 8192",
			"model", model.Model, "apiBase", model.APIBase,
		)
		return model
	}
	window := *discovered
	model.ContextLength = &window
	util.GetLogger().Info("Discovered the Ollama context window", "model", model.Model, "contextLength", window)
	return model
}

// GetLlmApi 取出 chat 模型并创建 API；无模型/无 chat 模型/初始化失败均报错。
func GetLlmApi(assistant AssistantUnrolled) (BaseLlmApi, ModelConfig, error) {
	if len(assistant.Models) == 0 {
		return nil, ModelConfig{}, fmt.Errorf("%s", i18n.T("config.noModels", nil))
	}
	var model *ModelConfig
	for i := range assistant.Models {
		candidate := &assistant.Models[i]
		if len(candidate.Roles) == 0 || containsString(candidate.Roles, "chat") {
			model = candidate
			break
		}
	}
	if model == nil {
		return nil, ModelConfig{}, fmt.Errorf("%s", i18n.T("config.noChatModels", nil))
	}
	if err := AssertModelChoices([]ModelEntry{{Provider: model.Provider, Model: model.Model}}); err != nil {
		return nil, ModelConfig{}, err
	}
	llmApi := CreateLlmApi(*model)
	if llmApi == nil {
		return nil, ModelConfig{}, fmt.Errorf("%s", i18n.T("config.llmInitFailed", nil))
	}
	return llmApi, *model, nil
}

// GetAPIClient 创建平台 API 客户端（basePath 去掉尾部斜杠）。
func GetAPIClient(accessToken string) *DefaultApi {
	return &DefaultApi{
		BasePath:    strings.TrimRight(util.Env.APIBase, "/"),
		AccessToken: accessToken,
	}
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// fetchOllamaContextLength 向 Ollama 的 /api/show 发送 POST 请求读取上下文窗口。
func fetchOllamaContextLength(ctx context.Context, apiBase, model string) *int {
	requestCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	body, err := json.Marshal(map[string]string{"model": model})
	if err != nil {
		return nil
	}
	req, err := http.NewRequestWithContext(requestCtx, http.MethodPost, ollamaShowURL(apiBase), strings.NewReader(string(body)))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	var payload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return nil
	}
	return extractOllamaContextLength(payload)
}

func ollamaShowURL(apiBase string) string {
	base := apiBase
	if base == "" {
		base = "http://localhost:11434/v1"
	}
	base = strings.TrimRight(base, "/")
	if strings.HasSuffix(base, "/v1") {
		base = base[:len(base)-3]
	}
	return base + "/api/show"
}

func extractOllamaContextLength(show map[string]any) *int {
	if show == nil {
		return nil
	}
	if info, ok := show["model_info"].(map[string]any); ok {
		if direct, ok := numberValue(info["num_ctx"]); ok && direct > 0 {
			return &direct
		}
		for key, value := range info {
			if strings.HasSuffix(key, "context_length") {
				if parsed, ok := numberValue(value); ok && parsed > 0 {
					return &parsed
				}
			}
		}
	}
	if parameters, ok := show["parameters"].(string); ok {
		lines := strings.Split(parameters, "\n")
		for _, line := range lines {
			fields := strings.Fields(line)
			if len(fields) == 2 && fields[0] == "num_ctx" {
				var parsed int
				if _, err := fmt.Sscanf(fields[1], "%d", &parsed); err == nil && parsed > 0 {
					return &parsed
				}
			}
		}
	}
	return nil
}

func numberValue(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		return int(typed), true
	case int:
		return typed, true
	case json.Number:
		parsed, err := typed.Int64()
		return int(parsed), err == nil
	default:
		return 0, false
	}
}
