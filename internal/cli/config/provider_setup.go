// 首次运行的交互式 provider 配置：依次询问协议、接口地址、API key 与模型，
// 并把结果写成唯一的 config.yaml。所有字段均可在保存前修改，配置文件是唯一记录处。
//
// 来源：extensions/cli/src/config/providerSetup.ts
package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// DefaultContextLength 是新配置模型默认写入的上下文窗口（20 万）。
// 单条覆盖写在配置文件的 contextLength 键。
const DefaultContextLength = 200_000

// ProtocolOption 是 CLI 支持的一种协议；apiBase 只是默认值，setup 每次都会询问 URL。
type ProtocolOption struct {
	ID             string
	Label          string
	DefaultAPIBase string
	ExampleAPIBase string
	DefaultModel   string
	ExampleModel   string
	ModelsPath     string
	Login          string
	FreeTier       bool
	ContextLength  int
	MaxTokens      *int
}

func intPtr(value int) *int { return &value }

// PROTOCOLS 是厂商与协议预设；顺序稳定，协议菜单可预测。
var PROTOCOLS = []ProtocolOption{
	{
		ID:             "openai-chat-completions",
		Label:          "OpenAI Chat Completions",
		DefaultAPIBase: "https://api.openai.com/v1/",
		DefaultModel:   "gpt-4.1",
		ModelsPath:     "/v1/models",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "openai-responses",
		Label:          "OpenAI Responses",
		DefaultAPIBase: "https://api.openai.com/v1/",
		DefaultModel:   "gpt-4.1",
		ModelsPath:     "/v1/models",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "anthropic-messages",
		Label:          "Anthropic Messages",
		DefaultAPIBase: "https://api.anthropic.com/v1",
		DefaultModel:   "claude-sonnet-4-5",
		ModelsPath:     "/v1/models",
		ContextLength:  200_000,
		MaxTokens:      intPtr(64_000),
	},
	{
		ID:             "google-generative-ai",
		Label:          "Google Generative AI",
		DefaultAPIBase: "https://generativelanguage.googleapis.com/v1beta",
		DefaultModel:   "gemini-2.5-pro",
		ModelsPath:     "/v1beta/models",
		ContextLength:  200_000,
		MaxTokens:      intPtr(65_536),
	},
	{
		ID:             "openai-compatible",
		Label:          "OpenAI compatible / local model",
		DefaultAPIBase: "http://localhost:11434/v1/",
		DefaultModel:   "",
		ModelsPath:     "/v1/models",
		ExampleModel:   "llama3.2",
		ContextLength:  200_000,
		MaxTokens:      intPtr(8_192),
	},
	{
		// DeepSeek 的 Anthropic 兼容端点支持原生 thinking、会话中工具变更与 Files API。
		ID:             "deepseek-global-preset",
		Label:          "DeepSeek (Global)",
		DefaultAPIBase: "https://api.deepseek.com/anthropic/v1",
		DefaultModel:   "",
		ModelsPath:     "/models",
		ContextLength:  1_000_000,
		MaxTokens:      intPtr(393_216),
	},
	{
		ID:             "zhipu-global-preset",
		Label:          "Zhipu GLM (Global)",
		DefaultAPIBase: "https://api.z.ai/api/anthropic/v1",
		DefaultModel:   "",
		ModelsPath:     "/api/anthropic/v1/models",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "zhipu-cn-preset",
		Label:          "Zhipu GLM (CN)",
		DefaultAPIBase: "https://open.bigmodel.cn/api/paas/v4",
		DefaultModel:   "",
		ModelsPath:     "/api/paas/v4/models",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "moonshot-cn-preset",
		Label:          "Moonshot Kimi (CN)",
		DefaultAPIBase: "https://api.moonshot.cn/v1",
		DefaultModel:   "kimi-k2.5",
		ModelsPath:     "/v1/models",
		ContextLength:  200_000,
	},
	{
		ID:             "qwen-cn-preset",
		Label:          "Qwen / DashScope (CN)",
		DefaultAPIBase: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		DefaultModel:   "qwen3.5-plus",
		ModelsPath:     "/compatible-mode/v1/models",
		ContextLength:  200_000,
		MaxTokens:      intPtr(8_192),
	},
	{
		ID:             "siliconflow-cn-preset",
		Label:          "SiliconFlow (CN)",
		DefaultAPIBase: "https://api.siliconflow.cn/v1",
		DefaultModel:   "deepseek-ai/DeepSeek-V3.2",
		ModelsPath:     "/v1/models",
		ContextLength:  200_000,
		MaxTokens:      intPtr(8_192),
	},
	{
		ID:             "minimax-global-preset",
		Label:          "MiniMax (Global)",
		DefaultAPIBase: "https://api.minimaxi.com/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "minimax-cn-preset",
		Label:          "MiniMax (CN)",
		DefaultAPIBase: "https://api.minimax.cn/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "xiaomi-mimo-cn-preset",
		Label:          "Xiaomi MiMo (CN)",
		DefaultAPIBase: "https://api.xiaomimimo.com/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "openrouter-global-preset",
		Label:          "OpenRouter (Global)",
		DefaultAPIBase: "https://openrouter.ai/api/v1",
		DefaultModel:   "",
		ModelsPath:     "/api/v1/models",
		Login:          "openrouter",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "opencode-zen-preset",
		Label:          "OpenCode Zen (free tier, no key)",
		DefaultAPIBase: "https://opencode.ai/zen/v1",
		DefaultModel:   "big-pickle",
		ModelsPath:     "/v1/models",
		FreeTier:       true,
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "opencode-go-preset",
		Label:          "OpenCode Go (browser login)",
		DefaultAPIBase: "https://opencode.ai/zen/go/v1",
		DefaultModel:   "",
		ModelsPath:     "/v1/models",
		Login:          "opencode",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "groq-global-preset",
		Label:          "Groq (Global)",
		DefaultAPIBase: "https://api.groq.com/openai/v1",
		DefaultModel:   "",
		ModelsPath:     "/openai/v1/models",
		ContextLength:  128_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "together-global-preset",
		Label:          "Together AI (Global)",
		DefaultAPIBase: "https://api.together.xyz/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "fireworks-global-preset",
		Label:          "Fireworks AI (Global)",
		DefaultAPIBase: "https://api.fireworks.ai/inference/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "mistral-global-preset",
		Label:          "Mistral AI (Global)",
		DefaultAPIBase: "https://api.mistral.ai/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "nebius-global-preset",
		Label:          "Nebius AI (Global)",
		DefaultAPIBase: "https://api.tokenfactory.nebius.com/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "step-cn-preset",
		Label:          "StepFun (CN)",
		DefaultAPIBase: "https://api.stepfun.com/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "baichuan-cn-preset",
		Label:          "Baichuan (CN)",
		DefaultAPIBase: "https://api.baichuan-ai.com/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
	{
		ID:             "zero-one-cn-preset",
		Label:          "01.AI (CN)",
		DefaultAPIBase: "https://api.lingyiwanwu.com/v1",
		DefaultModel:   "",
		ContextLength:  200_000,
		MaxTokens:      intPtr(32_768),
	},
}

// CUSTOM_PROTOCOL_ID 是自定义端点的协议标识。
const CUSTOM_PROTOCOL_ID = "custom"

// CUSTOM_PROTOCOL 是 setup 列表第一行：不预填任何地址与模型。
var CUSTOM_PROTOCOL = ProtocolOption{
	ID:             CUSTOM_PROTOCOL_ID,
	Label:          "Custom",
	DefaultAPIBase: "",
	DefaultModel:   "",
	ModelsPath:     "/models",
	ContextLength:  200_000,
	MaxTokens:      intPtr(32_768),
}

// SETUP_PROTOCOL_CHOICES 是 setup 列表展示内容：自定义端点排在厂商前面。
var SETUP_PROTOCOL_CHOICES = append([]ProtocolOption{CUSTOM_PROTOCOL}, PROTOCOLS...)

// CUSTOM_WIRE_PROTOCOLS 是自定义端点可选的线协议，按菜单顺序。
var CUSTOM_WIRE_PROTOCOLS = func() []ProtocolOption {
	ids := []string{
		"openai-chat-completions",
		"openai-responses",
		"anthropic-messages",
		"google-generative-ai",
		"openai-compatible",
	}
	choices := make([]ProtocolOption, 0, len(ids))
	for _, id := range ids {
		for _, option := range PROTOCOLS {
			if option.ID == id {
				choices = append(choices, option)
				break
			}
		}
	}
	return choices
}()

// HasAPIPath 报告 URL 是否已带路径；解析失败视为没有路径。
func HasAPIPath(apiBase string) bool {
	parsed, err := url.Parse(apiBase)
	if err != nil {
		return false
	}
	return strings.TrimRight(parsed.Path, "/") != ""
}

// ProbeAPIBasePath 用模型列表探测裸主机应该使用 /v1 还是根路径。
// 401/403 仍证明路由存在；只有完全不可达才回退 /v1。用户已写路径时原样返回。
func ProbeAPIBasePath(apiBase, modelsPath string, timeoutMs int) string {
	if modelsPath == "" {
		modelsPath = "/models"
	}
	if timeoutMs <= 0 {
		timeoutMs = 4_000
	}
	base := strings.TrimSpace(apiBase)
	if base != "" && !strings.HasPrefix(strings.ToLower(base), "http://") && !strings.HasPrefix(strings.ToLower(base), "https://") {
		base = "https://" + base
	}
	parsed, err := url.Parse(base)
	if err != nil || parsed.Host == "" {
		return base
	}
	if HasAPIPath(base) {
		return base
	}
	candidates := []string{parsed.Scheme + "://" + parsed.Host + "/v1/", parsed.Scheme + "://" + parsed.Host + "/"}
	client := &http.Client{}
	for _, candidate := range candidates {
		reqCtx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
		request, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, strings.TrimRight(candidate, "/")+modelsPath, nil)
		if reqErr != nil {
			cancel()
			continue
		}
		request.Header.Set("accept", "application/json")
		response, doErr := client.Do(request)
		cancel()
		if doErr != nil {
			continue
		}
		_, _ = io.Copy(io.Discard, response.Body)
		_ = response.Body.Close()
		if response.StatusCode >= 200 && response.StatusCode < 300 || response.StatusCode == 401 || response.StatusCode == 403 {
			return candidate
		}
	}
	return candidates[0]
}

// ProviderSetup 是 setup 流程收集到的答案。
type ProviderSetup struct {
	Protocol string
	APIBase  string
	APIKey   string
	Model    string
}

// questionFunc 是交互提问的测试替换点。
var questionFunc = utils.Question

func renderProtocolMenu() {
	fmt.Println("\n" + i18n.T("setup.protocol", nil) + ":")
	for index, protocol := range PROTOCOLS {
		hint := "  (bring your own URL)"
		if protocol.DefaultAPIBase != "" {
			hint = "  " + protocol.DefaultAPIBase
		} else if protocol.ExampleAPIBase != "" {
			hint = "  e.g. " + protocol.ExampleAPIBase
		}
		fmt.Printf("  %d) %s%s\n", index+1, protocol.Label, hint)
	}
}

func askProtocol() (ProtocolOption, error) {
	renderProtocolMenu()
	prompt := fmt.Sprintf("\nProtocol [1-%d]: ", len(PROTOCOLS))
	raw, err := questionFunc(prompt)
	if err != nil {
		return ProtocolOption{}, err
	}
	answer := strings.TrimSpace(raw)
	if answer == "" {
		return ProtocolOption{}, errors.New(i18n.T("setup.protocolRequired", nil))
	}
	index, convErr := strconv.Atoi(answer)
	if convErr != nil || index < 1 || index > len(PROTOCOLS) {
		return ProtocolOption{}, errors.New(i18n.T("setup.invalidProtocol", map[string]any{"count": len(PROTOCOLS)}))
	}
	return PROTOCOLS[index-1], nil
}

func askApiBase(protocol ProtocolOption) (string, error) {
	prompt := "\n" + i18n.T("setup.baseUrl", nil) + ": "
	if protocol.DefaultAPIBase != "" {
		prompt = "\n" + i18n.T("setup.baseUrl", nil) + " [" + protocol.DefaultAPIBase + "]: "
	}
	raw, err := questionFunc(prompt)
	if err != nil {
		return "", err
	}
	answer := strings.TrimSpace(raw)
	if answer == "" {
		answer = protocol.DefaultAPIBase
	}
	return NormalizeAPIBase(protocol.ID, answer), nil
}

func askApiKey() (string, error) {
	for {
		raw, err := questionFunc("\n" + i18n.T("setup.apiKey", nil) + ": ")
		if err != nil {
			return "", err
		}
		answer := strings.TrimSpace(raw)
		if answer != "" {
			return answer, nil
		}
		fmt.Println(i18n.T("setup.apiKeyRequired", nil))
	}
}

func askModel(protocol ProtocolOption, apiBase string) (string, error) {
	defaultModel := GetDefaultModel(protocol.ID, apiBase)
	prompt := "\n" + i18n.T("setup.model", nil) + ": "
	if defaultModel != "" {
		prompt = "\n" + i18n.T("setup.model", nil) + " [" + defaultModel + "]: "
	}
	raw, err := questionFunc(prompt)
	if err != nil {
		return "", err
	}
	answer := strings.TrimSpace(raw)
	if answer == "" {
		answer = defaultModel
	}
	return answer, nil
}

// RunProviderSetup 执行完整的交互式 setup。
func RunProviderSetup() (ProviderSetup, error) {
	fmt.Println(i18n.T("setup.intro", nil))
	protocol, err := askProtocol()
	if err != nil {
		return ProviderSetup{}, err
	}
	apiBase, err := askApiBase(protocol)
	if err != nil {
		return ProviderSetup{}, err
	}
	apiKey, err := askApiKey()
	if err != nil {
		return ProviderSetup{}, err
	}
	model, err := askModel(protocol, apiBase)
	if err != nil {
		return ProviderSetup{}, err
	}
	return ProviderSetup{
		Protocol: protocol.ID,
		APIBase:  apiBase,
		APIKey:   apiKey,
		Model:    model,
	}, nil
}

func escapeYAML(value string) string {
	return strings.ReplaceAll(strings.ReplaceAll(value, "\\", "\\\\"), "\"", "\\\"")
}

func isDeepSeekBase(apiBase string) bool {
	parsed, err := url.Parse(apiBase)
	if err != nil {
		return false
	}
	return strings.EqualFold(parsed.Hostname(), "api.deepseek.com")
}

// NormalizeAPIBase 把 DeepSeek 的旧路径统一到根路径，其余协议原样返回。
func NormalizeAPIBase(protocolID, apiBase string) string {
	if protocolID != "openai-compatible" && protocolID != "openai-chat-completions" {
		return apiBase
	}
	parsed, err := url.Parse(apiBase)
	if err != nil {
		return apiBase
	}
	if strings.EqualFold(parsed.Hostname(), "api.deepseek.com") &&
		(parsed.Path == "" || parsed.Path == "/" || parsed.Path == "/v1") {
		parsed.Path = "/"
		parsed.RawQuery = ""
		parsed.Fragment = ""
		return parsed.String()
	}
	return apiBase
}

// GetDefaultModel 返回协议的默认模型；DeepSeek 端点改用 deepseek-chat。
func GetDefaultModel(protocolID, apiBase string) string {
	if (protocolID == "openai-compatible" || protocolID == "openai-chat-completions") && isDeepSeekBase(apiBase) {
		return "deepseek-chat"
	}
	for _, protocol := range PROTOCOLS {
		if protocol.ID == protocolID {
			return protocol.DefaultModel
		}
	}
	return ""
}

// MapProtocolToProvider 把 setup 协议映射成适配层理解的 provider。
func MapProtocolToProvider(protocolID string, apiBase string) string {
	if (protocolID == "openai-compatible" || protocolID == "openai-chat-completions") && isDeepSeekBase(apiBase) {
		return "deepseek"
	}
	switch protocolID {
	case "anthropic-messages":
		return "anthropic"
	case "google-generative-ai":
		return "gemini"
	case "deepseek-global-preset", "zhipu-global-preset":
		return "anthropic"
	case "moonshot-cn-preset":
		return "moonshot"
	case "qwen-cn-preset", "siliconflow-cn-preset", "minimax-global-preset",
		"minimax-cn-preset", "zhipu-cn-preset", "xiaomi-mimo-cn-preset",
		"openrouter-global-preset", "groq-global-preset", "together-global-preset",
		"fireworks-global-preset", "mistral-global-preset", "nebius-global-preset",
		"step-cn-preset", "baichuan-cn-preset", "zero-one-cn-preset":
		return "openai"
	case "opencode-zen-preset", "opencode-go-preset":
		return "opencode"
	case "openai-chat-completions", "openai-responses", "openai-compatible":
		return "openai"
	default:
		return protocolID
	}
}

// ResponsesAPIFlagFor 返回 OpenAI 形状协议的 useResponsesApi 开关；无该路由返回 nil。
func ResponsesAPIFlagFor(protocolID, apiBase string) *bool {
	openAIShaped := protocolID == "openai-chat-completions" ||
		protocolID == "openai-responses" ||
		protocolID == "openai-compatible"
	if !openAIShaped && !strings.HasSuffix(protocolID, "-preset") {
		return nil
	}
	if MapProtocolToProvider(protocolID, apiBase) != "openai" {
		return nil
	}
	value := protocolID == "openai-responses"
	return &value
}

// FetchModelIDsOptions 是列出模型列表的参数。
type FetchModelIDsOptions struct {
	APIBase    string
	APIKey     string
	ModelsPath string
}

// FetchModelIDs 从厂商的模型列表端点读取模型 id；先 Bearer 再 x-api-key。
func FetchModelIDs(ctx context.Context, options FetchModelIDsOptions) ([]string, error) {
	base, err := url.Parse(options.APIBase)
	if err != nil {
		return nil, err
	}
	// 厂商列表通常与请求共享版本前缀；DeepSeek 例外，列表在源站根路径。
	prefix := strings.TrimRight(base.Path, "/")
	listingPath := options.ModelsPath
	if listingPath == "" {
		if prefix == "" {
			listingPath = "/models"
		} else {
			listingPath = prefix + "/models"
		}
	}
	reference, err := url.Parse(listingPath)
	if err != nil {
		return nil, err
	}
	listingURL := base.ResolveReference(reference)
	origin := base.Scheme + "://" + base.Host
	if resolved, err := url.Parse(origin); err == nil {
		listingURL = resolved.ResolveReference(reference)
	}

	headerSets := []map[string]string{
		{"Authorization": "Bearer " + options.APIKey},
		{
			"x-api-key":         options.APIKey,
			"anthropic-version": "2023-06-01",
		},
	}
	if ctx == nil {
		ctx = context.Background()
	}
	reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()

	client := &http.Client{}
	failure := ""
	answered := false
	for _, headers := range headerSets {
		request, reqErr := http.NewRequestWithContext(reqCtx, http.MethodGet, listingURL.String(), nil)
		if reqErr != nil {
			failure = reqErr.Error()
			continue
		}
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		response, doErr := client.Do(request)
		if doErr != nil {
			failure = doErr.Error()
			continue
		}
		if response.StatusCode < 200 || response.StatusCode >= 300 {
			failure = fmt.Sprintf("HTTP %d", response.StatusCode)
			_, _ = io.Copy(io.Discard, response.Body)
			_ = response.Body.Close()
			continue
		}
		answered = true
		raw, _ := io.ReadAll(io.LimitReader(response.Body, 8<<20))
		_ = response.Body.Close()
		var body struct {
			Data []struct {
				ID any `json:"id"`
			} `json:"data"`
		}
		_ = json.Unmarshal(raw, &body)
		ids := make([]string, 0, len(body.Data))
		for _, item := range body.Data {
			if id, ok := item.ID.(string); ok && id != "" {
				ids = append(ids, id)
			}
		}
		sort.Strings(ids)
		if len(ids) > 0 {
			return ids, nil
		}
	}
	if !answered {
		if failure == "" {
			failure = "no attempt succeeded"
		}
		return nil, fmt.Errorf("Could not list models at %s: %s", listingURL.String(), failure)
	}
	return []string{}, nil
}

// ContextLengthFor 返回该 setup 协议写入配置的上下文窗口。
func ContextLengthFor(setup ProviderSetup) int {
	for _, protocol := range PROTOCOLS {
		if protocol.ID == setup.Protocol {
			if protocol.ContextLength > 0 {
				return protocol.ContextLength
			}
			return DefaultContextLength
		}
	}
	return DefaultContextLength
}

// MaxTokensFor 返回协议声明的输出上限；未声明返回 nil。
func MaxTokensFor(setup ProviderSetup) *int {
	for _, protocol := range PROTOCOLS {
		if protocol.ID == setup.Protocol {
			return protocol.MaxTokens
		}
	}
	return nil
}

// BuildConfigYAML 生成 config.yaml 文本。
func BuildConfigYAML(setup ProviderSetup) string {
	apiBase := NormalizeAPIBase(setup.Protocol, setup.APIBase)
	modelSpec := setup.Model
	if modelSpec == "" {
		modelSpec = GetDefaultModel(setup.Protocol, apiBase)
	}
	modelIDs := []string{}
	for _, id := range strings.Fields(modelSpec) {
		if id != "" {
			modelIDs = append(modelIDs, id)
		}
	}
	lines := []string{"name: TNT", "models:"}

	for _, model := range modelIDs {
		lines = append(lines,
			fmt.Sprintf("  - name: \"%s\"", escapeYAML(model)),
			fmt.Sprintf("    provider: %s", MapProtocolToProvider(setup.Protocol, apiBase)),
			fmt.Sprintf("    model: \"%s\"", escapeYAML(model)),
			fmt.Sprintf("    contextLength: %d", ContextLengthFor(setup)),
		)
		if maxTokens := MaxTokensFor(setup); maxTokens != nil {
			lines = append(lines, fmt.Sprintf("    maxTokens: %d", *maxTokens))
		}
		if responsesAPI := ResponsesAPIFlagFor(setup.Protocol, apiBase); responsesAPI != nil {
			lines = append(lines, fmt.Sprintf("    useResponsesApi: %t", *responsesAPI))
		}
		if apiBase != "" {
			lines = append(lines, fmt.Sprintf("    apiBase: \"%s\"", escapeYAML(apiBase)))
		}
		if setup.APIKey != "" {
			lines = append(lines, fmt.Sprintf("    apiKey: \"%s\"", escapeYAML(setup.APIKey)))
		}
	}
	lines = append(lines, "")
	return strings.Join(lines, "\n")
}

// ConfigPath 返回默认 config.yaml 路径。
func ConfigPath() string {
	return filepath.Join(util.Env.ContinueHome(), "config.yaml")
}

// writeFileAtomicallyFunc 与 setConfigFilePermissionsFunc 是测试替换点。
var writeFileAtomicallyFunc = util.WriteFileAtomically
var setConfigFilePermissionsFunc = util.SetConfigFilePermissions

// WriteConfig 原子写入 config.yaml 并收紧权限。
func WriteConfig(contents string) error {
	configPath := ConfigPath()
	configDir := filepath.Dir(configPath)
	if err := os.MkdirAll(configDir, 0o755); err != nil {
		return err
	}
	if err := writeFileAtomicallyFunc(configPath, contents); err != nil {
		return err
	}
	setConfigFilePermissionsFunc(configPath)
	return nil
}

// ConfigExists 报告 config.yaml 是否存在。
func ConfigExists() bool {
	_, err := os.Stat(ConfigPath())
	return err == nil
}

// CheckHasAcceptableModel 报告安装中是否至少有一个可运行的 chat 模型。
// 默认配置会合并 settings.json 的模型；显式 --config 只看文件自身。
func CheckHasAcceptableModel(configPath string) bool {
	if declaresYAMLModel(configPath) {
		return true
	}
	if configPath != coreconfig.DefaultConfigPath() {
		return false
	}
	return settingsDeclareChatModel()
}

func declaresYAMLModel(configPath string) bool {
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return false
	}
	var parsed any
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return false
	}
	root, ok := parsed.(map[string]any)
	if !ok {
		return false
	}
	models, ok := root["models"].([]any)
	if !ok {
		return false
	}
	for _, entry := range models {
		record, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		provider, ok := record["provider"].(string)
		if ok && strings.TrimSpace(provider) != "" {
			return true
		}
	}
	return false
}

// settingsDeclareChatModel 检查 settings.json 中同时有 provider 和 model 的条目。
func settingsDeclareChatModel() bool {
	var settings map[string]any
	func() {
		defer func() { _ = recover() }()
		settings = coreconfig.LoadSettings("")
	}()
	if settings == nil {
		return false
	}
	var entries []map[string]any
	switch list := settings["models"].(type) {
	case []any:
		for _, item := range list {
			if record, ok := item.(map[string]any); ok {
				entries = append(entries, record)
			}
		}
	case []map[string]any:
		entries = list
	}
	for _, entry := range entries {
		provider, providerOK := entry["provider"].(string)
		model, modelOK := entry["model"].(string)
		if providerOK && modelOK && strings.TrimSpace(provider) != "" && strings.TrimSpace(model) != "" {
			return true
		}
	}
	return false
}
