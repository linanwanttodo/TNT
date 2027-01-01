// 文件用途：LLM 基类 BaseLLM（构造、窗口、补全/对话/嵌入/重排、HTTP 抓取与错误映射）。
// 来源：core/llm/index.ts
package llm

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/attachments"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/util/handlebars"
	"github.com/linanwanttodo/TNT/internal/packages/fetch"
	"github.com/linanwanttodo/TNT/internal/packages/llm_info"
)

// LLMOptions 是模型实例的构造参数（与 core.LLMOptions 同一类型）。
type LLMOptions = core.LLMOptions

// LLMError 是带模型实例上下文的错误。
type LLMError struct {
	Message string
	LLM     *BaseLLM
}

func (e *LLMError) Error() string { return e.Message }

// IsModelInstaller 判断 provider 是否实现了模型安装接口。
func IsModelInstaller(provider any) bool {
	if provider == nil {
		return false
	}
	_, okInstall := provider.(interface{ InstallModel(any) })
	_, okInstalling := provider.(interface{ IsInstallingModel() bool })
	return okInstall && okInstalling
}

// InteractionStatus 是一次交互的终态。
type InteractionStatus = string

const (
	interactionInProgress InteractionStatus = "in_progress"
	interactionSuccess    InteractionStatus = "success"
	interactionError      InteractionStatus = "error"
	interactionCancelled  InteractionStatus = "cancelled"
)

// StreamChatHook 是子类实现的非模板对话流；emit 每片回调一次。
type StreamChatHook func(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error)

// StreamCompleteHook 是子类实现的原始提示词补全流。
type StreamCompleteHook func(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error)

// StreamFimHook 是子类实现的 FIM 流。
type StreamFimHook func(ctx context.Context, prefix, suffix string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error)

// BaseLLM 是各 provider 共用的基类（嵌入使用）。
type BaseLLM struct {
	// 由 NewBaseLLM 设置、子类可读写的公开字段。
	Model                  string
	Title                  string
	UniqueID               string
	BaseChatSystemMessage  string
	BasePlanSystemMessage  string
	BaseAgentSystemMessage string
	APIKey                 string
	APIBase                string
	APIKeyLocation         string
	EnvSecretLocations     map[string]string
	OnPremProxyURL         *string
	AIGatewaySlug          string
	CacheBehavior          *core.CacheBehavior
	Capabilities           *core.ModelCapability
	Roles                  []core.ModelRole
	MaxStopWords           int
	MaxEmbeddingBatchSize  int
	MaxEmbeddingChunkSize  int
	EmbeddingID            string
	CompletionOptions      core.CompletionOptions
	RequestOptions         *core.RequestOptions
	Template               core.TemplateType
	PromptTemplates        map[string]core.PromptTemplate
	TemplateMessages       func(messages []core.ChatMessage) string
	Logger                 core.ILLMLogger
	LLMRequestHook         func(model, prompt string) any
	SourceFile             string
	IsFromAutoDetect       bool
	ToolOverrides          []core.ToolOverride
	Deployment             string
	APIVersion             string
	APIType                string
	Region                 string
	ProjectID              string
	AccountID              string
	Profile                string
	DeploymentID           string
	AccessKeyID            string
	SecretAccessKey        string
	AutocompleteOptions    *core.TabAutocompleteOptions
	LastRequestID          string
	ContextLengthOverride  int
	// HTTPClient 可注入用于测试；nil 时按 RequestOptions 构造。
	HTTPClient *http.Client

	// 子类钩子（零值表示未实现）。
	StreamChatHook        StreamChatHook
	StreamCompleteHook    StreamCompleteHook
	StreamFimHook         StreamFimHook
	EmbedHook             func(ctx context.Context, chunks []string) ([][]float64, error)
	RerankHook            func(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error)
	ListModelsHook        func(ctx context.Context) ([]string, error)
	SupportsFimFn         func() bool
	SupportsCompletionsFn func() bool
	SupportsPrefillFn     func() bool

	providerName   string
	llmOptions     LLMOptions
	declaredWindow int // options.contextLength（0=未声明）
	catalogue      int // 目录元数据窗口（0=未知）
}

// NewBaseLLM 按 wasm 字段规则初始化基类：窗口、补全参数、提示词模板与嵌入批大小。
func NewBaseLLM(providerName string, options LLMOptions) BaseLLM {
	b := BaseLLM{providerName: providerName, llmOptions: options}
	b.Model = options.Model
	b.Title = options.Title
	if b.Title == "" {
		b.Title = providerName
	}
	b.UniqueID = options.UniqueID
	if b.UniqueID == "" {
		b.UniqueID = "None"
	}
	b.BaseAgentSystemMessage = options.BaseAgentSystemMessage
	b.BasePlanSystemMessage = options.BasePlanSystemMessage
	b.BaseChatSystemMessage = options.BaseChatSystemMessage
	b.declaredWindow = options.ContextLength
	b.ContextLengthOverride = options.ContextLength
	b.MaxStopWords = options.MaxStopWords
	b.APIKey = options.APIKey
	b.APIKeyLocation = options.APIKeyLocation
	b.EnvSecretLocations = options.EnvSecretLocations
	b.APIBase = options.APIBase

	info := llm_info.FindLlmInfo(b.Model, b.UnderlyingProviderName())
	if info != nil && info.ContextLength > 0 {
		b.catalogue = info.ContextLength
	}

	templateType := options.Template
	if templateType == "" {
		templateType = AutodetectTemplateType(options.Model)
	}
	b.Template = templateType

	// 补全参数：用户 maxTokens 优先，其次目录上限（不超过窗口的 1/4），否则按窗口缩放。
	completionOptions := core.CompletionOptions{Model: options.Model}
	if options.CompletionOptions != nil {
		completionOptions = *options.CompletionOptions
	}
	if completionOptions.Model == "" {
		if options.Model != "" {
			completionOptions.Model = options.Model
		} else {
			completionOptions.Model = "gpt-4"
		}
	}
	if completionOptions.MaxTokens == nil {
		var cap int
		if info != nil && info.MaxCompletionTokens > 0 {
			cap = min(info.MaxCompletionTokens, b.ContextLength()/4)
		} else {
			cap = DefaultMaxOutputTokens(b.ContextLength())
		}
		completionOptions.MaxTokens = &cap
	}
	b.CompletionOptions = completionOptions
	b.RequestOptions = options.RequestOptions

	b.PromptTemplates = map[string]core.PromptTemplate{}
	for name, tpl := range AutodetectPromptTemplates(options.Model, templateType) {
		b.PromptTemplates[name] = tpl
	}
	for name, tpl := range options.PromptTemplates {
		b.PromptTemplates[name] = tpl
	}

	b.TemplateMessages = options.TemplateMessages
	if b.TemplateMessages == nil {
		b.TemplateMessages = AutodetectTemplateFunction(options.Model, b.ProviderName(), options.Template)
	}
	b.Logger = options.Logger
	b.LLMRequestHook = options.LLMRequestHook

	b.OnPremProxyURL = options.OnPremProxyURL
	b.AIGatewaySlug = options.AIGatewaySlug
	b.CacheBehavior = options.CacheBehavior
	b.DeploymentID = options.DeploymentID

	if b.APIBase != "" && !strings.HasSuffix(b.APIBase, "/") {
		b.APIBase = b.APIBase + "/"
	}
	b.AccountID = options.AccountID
	b.Capabilities = options.Capabilities
	b.Roles = options.Roles
	b.Deployment = options.Deployment
	b.APIVersion = options.APIVersion
	b.APIType = options.APIType
	b.Region = options.Region
	b.ProjectID = options.ProjectID
	b.Profile = options.Profile
	b.AccessKeyID = options.AccessKeyID
	b.SecretAccessKey = options.SecretAccessKey

	b.MaxEmbeddingBatchSize = options.MaxEmbeddingBatchSize
	if b.MaxEmbeddingBatchSize == 0 {
		b.MaxEmbeddingBatchSize = DefaultMaxBatchSize
	}
	b.MaxEmbeddingChunkSize = options.MaxEmbeddingChunkSize
	if b.MaxEmbeddingChunkSize == 0 {
		b.MaxEmbeddingChunkSize = DefaultMaxChunkSize
	}
	b.EmbeddingID = fmt.Sprintf("%s::%s::%d", providerName, b.Model, b.MaxEmbeddingChunkSize)
	b.AutocompleteOptions = options.AutocompleteOptions
	b.SourceFile = options.SourceFile
	b.IsFromAutoDetect = options.IsFromAutoDetect
	b.ToolOverrides = options.ToolOverrides
	return b
}

// ProviderName 返回 provider 名。
func (b *BaseLLM) ProviderName() string { return b.providerName }

// UnderlyingProviderName 返回底层 provider 名（默认同 ProviderName）。
func (b *BaseLLM) UnderlyingProviderName() string { return b.ProviderName() }

// SupportsFim 默认不支持 FIM，子类可用 SupportsFimFn 打开。
func (b *BaseLLM) SupportsFim() bool {
	if b.SupportsFimFn != nil {
		return b.SupportsFimFn()
	}
	return false
}

// SupportsImages 判断模型是否支持图片（能力声明优先，其次 provider 白名单与模型正则）。
func (b *BaseLLM) SupportsImages() bool {
	return ModelSupportsImages(b.ProviderName(), b.Model, b.Title, b.Capabilities)
}

// SupportsCompletions 判断模型是否仍支持 legacy completions 端点。
func (b *BaseLLM) SupportsCompletions() bool {
	if b.SupportsCompletionsFn != nil {
		return b.SupportsCompletionsFn()
	}
	if b.ProviderName() == "openai" || b.ProviderName() == "azure" {
		// shortcut: TS 还检查 options.useLegacyCompletionsEndpoint === false；Go bool 零值无法区分“未设置”，
		// 需要调用方显式关闭时再改为 *bool。
		if strings.Contains(b.APIBase, "api.groq.com") ||
			strings.Contains(b.APIBase, "api.mistral.ai") ||
			strings.Contains(b.APIBase, ":1337") ||
			strings.Contains(b.APIBase, "integrate.api.nvidia.com") {
			return false
		}
	}
	switch b.ProviderName() {
	case "groq", "mistral", "deepseek":
		return false
	}
	return true
}

// SupportsPrefill 判断是否支持 assistant 预填。
func (b *BaseLLM) SupportsPrefill() bool {
	if b.SupportsPrefillFn != nil {
		return b.SupportsPrefillFn()
	}
	switch b.ProviderName() {
	case "ollama", "anthropic", "mistral":
		return true
	}
	return false
}

func (b *BaseLLM) effectiveDeclaredContextLength() int {
	if b.declaredWindow > 0 {
		return b.declaredWindow
	}
	if b.ContextLengthOverride > 0 {
		return b.ContextLengthOverride
	}
	if global := GetGlobalContextWindow(); global > 0 {
		return global
	}
	return 0
}

// ContextLength 是实际使用的窗口：声明 → 全局设置 → 目录元数据 → 默认 200k。
func (b *BaseLLM) ContextLength() int {
	if v := b.effectiveDeclaredContextLength(); v > 0 {
		return v
	}
	if b.catalogue > 0 {
		return b.catalogue
	}
	return DefaultContextLength
}

// KnownContextLength 只返回配置/全局/目录可知的窗口，不含本地兜底值。
func (b *BaseLLM) KnownContextLength() (int, bool) {
	if v := b.effectiveDeclaredContextLength(); v > 0 {
		return v, true
	}
	if b.catalogue > 0 {
		return b.catalogue, true
	}
	return 0, false
}

// CountTokens 用本模型名估算文本 token 数。
func (b *BaseLLM) CountTokens(text string) int {
	return CountTokens(text, b.Model)
}

// ListModels 默认返回空列表，子类可用 ListModelsHook 实现。
func (b *BaseLLM) ListModels(ctx context.Context) ([]string, error) {
	if b.ListModelsHook != nil {
		return b.ListModelsHook(ctx)
	}
	return []string{}, nil
}

// ParseError 把 HTTP 响应映射为带状态码与响应头的错误（供退避逻辑读取 retry-after）。
func (b *BaseLLM) ParseError(resp *http.Response, bodyText string) error {
	err := b.buildError(resp, bodyText)
	return annotateError(err, resp)
}

// AnnotatedError 携带 HTTP 状态码与响应头。
type AnnotatedError struct {
	Err     error
	Status  int
	Headers map[string]string
}

func (e *AnnotatedError) Error() string { return e.Err.Error() }
func (e *AnnotatedError) Unwrap() error { return e.Err }

// HTTPStatus 返回该错误关联的 HTTP 状态码（非 HTTP 错误为 0）。
func HTTPStatus(err error) int {
	var annotated *AnnotatedError
	if errors.As(err, &annotated) {
		return annotated.Status
	}
	return 0
}

// HTTPHeaders 返回该错误关联的小写响应头（无则 nil）。
func HTTPHeaders(err error) map[string]string {
	var annotated *AnnotatedError
	if errors.As(err, &annotated) {
		return annotated.Headers
	}
	return nil
}

func annotateError(err error, resp *http.Response) error {
	annotated := &AnnotatedError{Err: err}
	if resp != nil {
		annotated.Status = resp.StatusCode
		headers := map[string]string{}
		for name, values := range resp.Header {
			if len(values) > 0 {
				headers[strings.ToLower(name)] = values[0]
			}
		}
		if len(headers) > 0 {
			annotated.Headers = headers
		}
	}
	return annotated
}

var (
	errModelNotFound = func(body string) (string, bool) {
		const prefix = "model '"
		i := strings.Index(body, prefix)
		if i < 0 {
			return "", false
		}
		rest := body[i+len(prefix):]
		const suffix = "' not found"
		j := strings.Index(rest, suffix)
		if j < 0 {
			return "", false
		}
		return rest[:j], true
	}
)

// buildError 把 provider 的 HTTP 错误映射成更可读的提示，语义对照 TS buildError。
func (b *BaseLLM) buildError(resp *http.Response, text string) error {
	if resp == nil {
		return errors.New(text)
	}
	status := resp.StatusCode
	rawURL := ""
	if resp.Request != nil && resp.Request.URL != nil {
		rawURL = resp.Request.URL.String()
	}

	if status == 404 && !strings.Contains(rawURL, "/v1") {
		var parsed map[string]any
		errorMessageRaw := ""
		if json.Unmarshal([]byte(text), &parsed) == nil {
			if s, ok := parsed["error"].(string); ok {
				errorMessageRaw = s
			} else if s, ok := parsed["message"].(string); ok {
				errorMessageRaw = s
			}
		}
		if model, ok := errModelNotFound(strings.ReplaceAll(errorMessageRaw, `"`, "'")); ok {
			if strings.Contains(rawURL, "127.0.0.1:11434") {
				return &LLMError{
					Message: fmt.Sprintf("The model %q was not found. To download it, run `ollama run %s`.", model, model),
					LLM:     b,
				}
			}
		}
		if strings.Contains(text, "/api/chat") {
			text = "The /api/chat endpoint was not found. This may mean that you are using an older version of Ollama that does not support /api/chat. Upgrading to the latest version will solve the issue."
		} else {
			text = "This may mean that you forgot to add '/v1' to the end of your 'apiBase' in config.json."
		}
	} else if status == 404 && strings.Contains(rawURL, "api.openai.com") {
		text = "You may need to add pre-paid credits before using the OpenAI API."
	} else if status == 401 && (strings.Contains(rawURL, "api.mistral.ai") || strings.Contains(rawURL, "codestral.mistral.ai")) {
		if strings.Contains(rawURL, "codestral.mistral.ai") {
			return errors.New("You are using a Mistral API key, which is not compatible with the Codestral API. Please either obtain a Codestral API key, or use the Mistral API by setting 'apiBase' to 'https://api.mistral.ai/v1' in config.json.")
		}
		return errors.New("You are using a Codestral API key, which is not compatible with the Mistral API. Please either obtain a Mistral API key, or use the the Codestral API by setting 'apiBase' to 'https://codestral.mistral.ai/v1' in config.json.")
	}
	return errors.New(fmt.Sprintf("HTTP %d %s from %s\n\n%s", status, httpStatusText(resp), rawURL, text))
}

func httpStatusText(resp *http.Response) string {
	if resp.Status != "" {
		parts := strings.SplitN(resp.Status, " ", 2)
		if len(parts) == 2 {
			return parts[1]
		}
	}
	return http.StatusText(resp.StatusCode)
}

// Fetch 发起带 RequestOptions 与指数退避的 HTTP 请求；错误会被映射和标注。
func (b *BaseLLM) Fetch(ctx context.Context, method, rawURL string, body []byte, headers map[string]string) (*http.Response, error) {
	if method == "" {
		method = http.MethodGet
	}
	client, err := b.httpClient()
	if err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := 0; attempt <= 5; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var reader io.Reader
		if body != nil {
			reader = bytes.NewReader(body)
		}
		req, reqErr := http.NewRequestWithContext(ctx, method, rawURL, reader)
		if reqErr != nil {
			return nil, reqErr
		}
		for name, value := range headers {
			req.Header.Set(name, value)
		}
		if b.RequestOptions != nil {
			for name, value := range b.RequestOptions.Headers {
				if req.Header.Get(name) == "" {
					req.Header.Set(name, value)
				}
			}
		}
		req.Header.Set("User-Agent", "TNT/1.0")
		resp, doErr := client.Do(req)
		if doErr == nil {
			if resp.StatusCode == 499 {
				return resp, nil
			}
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				return resp, nil
			}
			text, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			lastErr = b.ParseError(resp, string(text))
			if !retryableStatus(resp.StatusCode) {
				lastErr = b.mapConnectionMessage(ctx, doErr, rawURL, lastErr)
				return nil, lastErr
			}
		} else {
			util.GetLogger().Error(doErr, map[string]any{
				"context":  "llm_fetch",
				"url":      rawURL,
				"method":   method,
				"model":    b.Model,
				"provider": b.ProviderName(),
			})
			if util.IsAbortError(doErr) || ctx.Err() != nil {
				return nil, doErr
			}
			if mapped := b.mapConnectionError(doErr, rawURL); mapped != nil {
				return nil, mapped
			}
			lastErr = doErr
			if !isRetryableNetworkError(doErr) {
				return nil, doErr
			}
		}
		if attempt == 5 {
			break
		}
		delay := time.Duration(float64(500*time.Millisecond) * pow(2, attempt))
		if headers := HTTPHeaders(lastErr); headers != nil {
			if retryAfter, ok := headers["retry-after"]; ok {
				if secs, err := time.ParseDuration(retryAfter + "s"); err == nil && secs > 0 {
					delay = secs
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(delay):
		}
	}
	return nil, lastErr
}

func (b *BaseLLM) mapConnectionMessage(_ context.Context, _ error, _ string, fallback error) error {
	return fallback
}

// mapConnectionError 把本地服务拒绝连接翻译成可操作的提示（Ollama / Lemonade）。
func (b *BaseLLM) mapConnectionError(err error, rawURL string) error {
	message := err.Error()
	if !strings.Contains(message, "connection refused") {
		return nil
	}
	if strings.Contains(rawURL, "http://127.0.0.1:11434") {
		if util.IsOllamaInstalled() {
			return errors.New("Unable to connect to local Ollama instance. Ollama may not be running.")
		}
		return errors.New("Unable to connect to local Ollama instance. Ollama may not be installed or may not running.")
	}
	if strings.Contains(rawURL, "http://localhost:8000") {
		installed := util.IsLemonadeInstalled()
		return errors.New(lemonadeConnectionMessage(installed))
	}
	return nil
}

func retryableStatus(status int) bool {
	return status == 429 || status == 408 || status >= 500
}

func isRetryableNetworkError(err error) bool {
	message := err.Error()
	return strings.Contains(message, "connection refused") || strings.Contains(message, "timeout") || strings.Contains(message, "EOF")
}

func pow(base float64, exp int) float64 {
	result := 1.0
	for i := 0; i < exp; i++ {
		result *= base
	}
	return result
}

// httpClient 按 RequestOptions 构造客户端（超时、代理、TLS、客户端证书）。
func (b *BaseLLM) httpClient() (*http.Client, error) {
	if b.HTTPClient != nil {
		return b.HTTPClient, nil
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	if b.RequestOptions != nil {
		if b.RequestOptions.Proxy != "" {
			if proxyURL, err := url.Parse(b.RequestOptions.Proxy); err == nil {
				noProxy := append(fetch.GetEnvNoProxyPatterns(), b.RequestOptions.NoProxy...)
				transport.Proxy = func(req *http.Request) (*url.URL, error) {
					for _, pattern := range noProxy {
						if fetch.PatternMatchesHostname(req.URL.Hostname(), pattern) {
							return nil, nil
						}
					}
					return proxyURL, nil
				}
			}
		}
		cfg := &tls.Config{}
		tlsChanged := false
		if b.RequestOptions.VerifySSL != nil && !*b.RequestOptions.VerifySSL {
			cfg.InsecureSkipVerify = true //nolint:gosec // 用户显式关闭校验
			tlsChanged = true
		}
		if caPaths := caBundlePaths(b.RequestOptions.CABundlePath); len(caPaths) > 0 {
			pool, err := loadCertPool(caPaths, cfg)
			if err == nil {
				cfg.RootCAs = pool
				tlsChanged = true
			}
		}
		if b.RequestOptions.ClientCertificate != nil {
			certPEM, err := fetch.GetCertificateContent(b.RequestOptions.ClientCertificate.Cert)
			if err != nil {
				return nil, err
			}
			keyPEM, err := fetch.GetCertificateContent(b.RequestOptions.ClientCertificate.Key)
			if err != nil {
				return nil, err
			}
			cert, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
			if err != nil {
				return nil, err
			}
			cfg.Certificates = append(cfg.Certificates, cert)
			tlsChanged = true
		}
		if tlsChanged {
			transport.TLSClientConfig = cfg
		}
	}
	client := &http.Client{Transport: transport}
	if b.RequestOptions != nil && b.RequestOptions.Timeout > 0 {
		client.Timeout = time.Duration(b.RequestOptions.Timeout) * time.Millisecond
	}
	return client, nil
}

// caBundlePaths 把 string / []string / []any 形态的 caBundlePath 归一为路径列表。
func caBundlePaths(raw any) []string {
	switch v := raw.(type) {
	case string:
		if v != "" {
			return []string{v}
		}
	case []string:
		return v
	case []any:
		paths := make([]string, 0, len(v))
		for _, item := range v {
			if s, ok := item.(string); ok && s != "" {
				paths = append(paths, s)
			}
		}
		return paths
	}
	return nil
}

func loadCertPool(caPaths []string, cfg *tls.Config) (*x509.CertPool, error) {
	pool, err := x509.SystemCertPool()
	if err != nil || pool == nil {
		pool = x509.NewCertPool()
	}
	if cfg != nil && cfg.RootCAs != nil {
		pool = cfg.RootCAs
	}
	loaded := false
	for _, caPath := range caPaths {
		pemData, err := os.ReadFile(caPath)
		if err != nil {
			return nil, err
		}
		pool.AppendCertsFromPEM(pemData)
		loaded = true
	}
	if !loaded {
		return nil, errors.New("no CA bundle paths")
	}
	return pool, nil
}

// parseCompletionOptions 合并默认补全参数与调用覆盖项，并分离 log/raw 开关。
func (b *BaseLLM) parseCompletionOptions(options *core.LLMFullCompletionOptions) (core.CompletionOptions, bool, bool) {
	overlayOptions := core.LLMFullCompletionOptions{}
	if options != nil {
		overlayOptions = *options
	}
	logEnabled := true
	if overlayOptions.Log != nil {
		logEnabled = *overlayOptions.Log
	}
	raw := overlayOptions.Raw != nil && *overlayOptions.Raw

	merged := b.CompletionOptions
	overlay, _ := json.Marshal(core.CompletionOptions{
		BaseCompletionOptions: overlayOptions.BaseCompletionOptions,
		Model:                 overlayOptions.Model,
	})
	baseJSON, _ := json.Marshal(merged)
	var baseMap, overlayMap map[string]any
	_ = json.Unmarshal(baseJSON, &baseMap)
	_ = json.Unmarshal(overlay, &overlayMap)
	if baseMap == nil {
		baseMap = map[string]any{}
	}
	if overlayOptions.Model == "" {
		// CompletionOptions.Model 无 omitempty，空串会覆盖默认模型。
		delete(overlayMap, "model")
	}
	for key, value := range overlayMap {
		if key == "log" {
			continue
		}
		baseMap[key] = value
	}
	finalJSON, _ := json.Marshal(baseMap)
	var result core.CompletionOptions
	_ = json.Unmarshal(finalJSON, &result)
	return result, logEnabled, raw
}

// modifyCompletionOptions 复现 TS 的特殊处理：o1 模型不支持流式。
func modifyCompletionOptions(options core.CompletionOptions) core.CompletionOptions {
	if options.Model == "o1" {
		stream := false
		options.Stream = &stream
	}
	return options
}

func (b *BaseLLM) formatChatMessages(messages []core.ChatMessage) string {
	var sb strings.Builder
	for _, msg := range messages {
		sb.WriteString(b.formatChatMessage(msg))
	}
	return sb.String()
}

func (b *BaseLLM) formatChatMessage(msg core.ChatMessage) string {
	content := util.RenderChatMessage(msg)
	if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
		parts := make([]string, 0, len(msg.ToolCalls))
		for _, call := range msg.ToolCalls {
			name := ""
			args := ""
			if call.Function != nil {
				name = call.Function.Name
				args = call.Function.Arguments
			}
			parts = append(parts, name+"("+args+")")
		}
		content += "\n" + strings.Join(parts, "\n")
	}
	return "<" + msg.Role + ">\n" + content + "\n\n"
}

// logEnd 记录交互结束状态并返回终态。
func (b *BaseLLM) logEnd(model, prompt, completion, thinking string, interaction core.ILLMInteractionLog, usage *core.Usage, runErr error) InteractionStatus {
	promptTokens := b.CountTokens(prompt)
	generatedTokens := b.CountTokens(completion)
	thinkingTokens := 0
	if thinking != "" {
		thinkingTokens = b.CountTokens(thinking)
	}
	if interaction != nil {
		item := core.LLMInteractionItem{
			Kind:            "success",
			PromptTokens:    promptTokens,
			GeneratedTokens: generatedTokens,
			ThinkingTokens:  thinkingTokens,
			Usage:           usage,
		}
		if runErr != nil {
			if util.IsAbortError(runErr) {
				item.Kind = "cancel"
			} else {
				item.Kind = "error"
				item.ErrorMessage = runErr.Error()
				item.Name = "error"
			}
		}
		interaction.LogItem(item)
	}
	if runErr == nil {
		return interactionSuccess
	}
	if util.IsAbortError(runErr) {
		return interactionCancelled
	}
	return interactionError
}

func (b *BaseLLM) createInteractionLog(logEnabled bool) core.ILLMInteractionLog {
	if !logEnabled || b.Logger == nil {
		return nil
	}
	return b.Logger.CreateInteractionLog()
}

// templatePromptLikeMessages 把原始提示词包成单条 user 消息后套用模板。
func (b *BaseLLM) templatePromptLikeMessages(prompt string) string {
	if b.TemplateMessages == nil {
		return prompt
	}
	return b.TemplateMessages([]core.ChatMessage{{Role: "user", Content: prompt}})
}

// StreamFim 流式 FIM 补全；未实现 FIM 钩子时返回错误。
func (b *BaseLLM) StreamFim(ctx context.Context, prefix, suffix string, options *core.LLMFullCompletionOptions, emit func(string) error) (core.PromptLog, error) {
	b.LastRequestID = ""
	completionOptions, logEnabled, _ := b.parseCompletionOptions(options)
	interaction := b.createInteractionLog(logEnabled)
	status := interactionInProgress
	fimLog := "Prefix: " + prefix + "\nSuffix: " + suffix
	if interaction != nil {
		interaction.LogItem(core.LLMInteractionItem{
			Kind:     "startFim",
			Prefix:   prefix,
			Suffix:   suffix,
			Options:  &completionOptions,
			Provider: b.ProviderName(),
		})
	}
	if logEnabled && b.LLMRequestHook != nil {
		b.LLMRequestHook(completionOptions.Model, fimLog)
	}

	var completion strings.Builder
	if b.StreamFimHook == nil {
		return core.PromptLog{ModelTitle: b.titleOr(completionOptions.Model), ModelProvider: b.UnderlyingProviderName(), Prompt: fimLog}, errors.New("Not implemented")
	}
	err := func() error {
		_, hookErr := b.StreamFimHook(ctx, prefix, suffix, completionOptions, func(chunk string) error {
			completion.WriteString(chunk)
			if interaction != nil {
				interaction.LogItem(core.LLMInteractionItem{Kind: "chunk", Chunk: chunk})
			}
			return emit(chunk)
		})
		return hookErr
	}()
	if err != nil {
		util.GetLogger().Error(err, map[string]any{
			"context":  "llm_stream_fim",
			"model":    completionOptions.Model,
			"provider": b.ProviderName(),
		})
		status = b.logEnd(completionOptions.Model, fimLog, completion.String(), "", interaction, nil, err)
		_ = status
		return core.PromptLog{}, err
	}
	b.logEnd(completionOptions.Model, fimLog, completion.String(), "", interaction, nil, nil)
	return core.PromptLog{
		ModelTitle:    b.titleOr(completionOptions.Model),
		ModelProvider: b.UnderlyingProviderName(),
		Prompt:        fimLog,
		Completion:    completion.String(),
	}, nil
}

func (b *BaseLLM) titleOr(model string) string {
	if b.Title != "" {
		return b.Title
	}
	return model
}

// StreamComplete 流式原始补全：裁剪提示词、套模板、走补全钩子。
func (b *BaseLLM) StreamComplete(ctx context.Context, rawPrompt string, options *core.LLMFullCompletionOptions, emit func(string) error) (core.PromptLog, error) {
	b.LastRequestID = ""
	completionOptions, logEnabled, raw := b.parseCompletionOptions(options)
	interaction := b.createInteractionLog(logEnabled)

	maxTokens := DefaultMaxOutputTokens(b.ContextLength())
	if completionOptions.MaxTokens != nil {
		maxTokens = *completionOptions.MaxTokens
	}
	prompt := PruneRawPromptFromTop(completionOptions.Model, b.ContextLength(), rawPrompt, maxTokens)
	if !raw {
		prompt = b.templatePromptLikeMessages(prompt)
	}
	if interaction != nil {
		interaction.LogItem(core.LLMInteractionItem{
			Kind:     "startComplete",
			Prompt:   prompt,
			Options:  &completionOptions,
			Provider: b.ProviderName(),
		})
	}
	if logEnabled && b.LLMRequestHook != nil {
		b.LLMRequestHook(completionOptions.Model, prompt)
	}

	var completion strings.Builder
	if b.StreamCompleteHook == nil {
		return core.PromptLog{}, errors.New("Not implemented")
	}
	_, err := b.StreamCompleteHook(ctx, prompt, completionOptions, func(chunk string) error {
		completion.WriteString(chunk)
		if interaction != nil {
			interaction.LogItem(core.LLMInteractionItem{Kind: "chunk", Chunk: chunk})
		}
		return emit(chunk)
	})
	if err != nil {
		util.GetLogger().Error(err, map[string]any{
			"context":  "llm_stream_complete",
			"model":    completionOptions.Model,
			"provider": b.ProviderName(),
		})
		b.logEnd(completionOptions.Model, prompt, completion.String(), "", interaction, nil, err)
		return core.PromptLog{}, err
	}
	b.logEnd(completionOptions.Model, prompt, completion.String(), "", interaction, nil, nil)
	return core.PromptLog{
		ModelTitle:    b.titleOr(completionOptions.Model),
		ModelProvider: b.UnderlyingProviderName(),
		Prompt:        prompt,
		Completion:    completion.String(),
	}, nil
}

// Complete 收集补全分片返回完整字符串。
func (b *BaseLLM) Complete(ctx context.Context, prompt string, options *core.LLMFullCompletionOptions) (string, error) {
	var completion strings.Builder
	_, err := b.StreamComplete(ctx, prompt, options, func(chunk string) error {
		completion.WriteString(chunk)
		return nil
	})
	if err != nil {
		return completion.String(), err
	}
	return completion.String(), nil
}

// StreamChat 是对话主流程：编译消息、套模板、走钩子，并把分片回调给调用方。
func (b *BaseLLM) StreamChat(ctx context.Context, messages []core.ChatMessage, options *core.LLMFullCompletionOptions, _ *core.MessageOption, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	b.LastRequestID = ""
	completionOptions, logEnabled, _ := b.parseCompletionOptions(options)
	interaction := b.createInteractionLog(logEnabled)
	completionOptions = modifyCompletionOptions(completionOptions)

	maxTokens := DefaultMaxOutputTokens(b.ContextLength())
	if completionOptions.MaxTokens != nil {
		maxTokens = *completionOptions.MaxTokens
	}
	known, hasKnown := b.KnownContextLength()
	var knownPtr *int
	if hasKnown {
		knownPtr = &known
	}
	compiled, compileErr := CompileChatMessages(CompileChatMessagesArgs{
		ModelName:          completionOptions.Model,
		Msgs:               messages,
		KnownContextLength: knownPtr,
		MaxTokens:          maxTokens,
		SupportsImages:     b.SupportsImages(),
		Tools:              completionOptions.Tools,
	})
	if compileErr != nil {
		return core.PromptLog{}, compileErr
	}
	messages = compiled.CompiledChatMessages

	// 附件按路径引用交给模型自行读取；只有模型能看图且未提供 Read 工具时才内联图片。
	inlineImages := attachments.ShouldInlineImages(toolsAsAny(completionOptions.Tools), b.SupportsImages())
	messages = attachments.MaterializeMessages(messages, &attachments.MaterializeOptions{InlineImages: inlineImages})
	messagesCopy := append([]core.ChatMessage(nil), messages...)
	var prompt string
	if b.TemplateMessages != nil {
		prompt = b.TemplateMessages(messagesCopy)
	} else {
		prompt = b.formatChatMessages(messagesCopy)
	}
	if interaction != nil {
		interaction.LogItem(core.LLMInteractionItem{
			Kind:     "startChat",
			Messages: messages,
			Options:  &completionOptions,
			Provider: b.ProviderName(),
		})
	}
	if logEnabled && b.LLMRequestHook != nil {
		b.LLMRequestHook(completionOptions.Model, prompt)
	}

	var completion strings.Builder
	var thinking strings.Builder
	var usage *core.Usage

	processChunk := func(chunk core.ChatMessage) error {
		switch chunk.Role {
		case "assistant":
			completion.WriteString(b.formatChatMessage(chunk))
			if chunk.Usage != nil {
				usage = chunk.Usage
			}
		case "thinking":
			if text, ok := chunk.Content.(string); ok {
				thinking.WriteString(text)
			}
		}
		if interaction != nil {
			messageCopy := chunk
			interaction.LogItem(core.LLMInteractionItem{Kind: "message", Message: &messageCopy})
		}
		return emit(chunk)
	}

	var err error
	if b.TemplateMessages != nil {
		if b.StreamCompleteHook == nil {
			err = errors.New("Not implemented")
		} else {
			_, err = b.StreamCompleteHook(ctx, prompt, completionOptions, func(chunk string) error {
				return processChunk(core.ChatMessage{Role: "assistant", Content: chunk})
			})
		}
	} else if b.StreamChatHook != nil {
		_, err = b.StreamChatHook(ctx, messages, completionOptions, processChunk)
	} else {
		err = errors.New("You must either implement templateMessages or _streamChat")
	}

	if err != nil {
		util.GetLogger().Error(err, map[string]any{
			"context":          "llm_stream_chat",
			"model":            completionOptions.Model,
			"provider":         b.ProviderName(),
			"templateMessages": b.TemplateMessages != nil,
		})
		b.logEnd(completionOptions.Model, prompt, completion.String(), thinking.String(), interaction, usage, err)
		return core.PromptLog{}, err
	}
	b.logEnd(completionOptions.Model, prompt, completion.String(), thinking.String(), interaction, usage, nil)
	return core.PromptLog{
		ModelTitle:    b.titleOr(completionOptions.Model),
		ModelProvider: b.UnderlyingProviderName(),
		Prompt:        prompt,
		Completion:    completion.String(),
	}, nil
}

// Chat 收集对话流，只拼接 assistant 文本，不泄漏 thinking 分片。
func (b *BaseLLM) Chat(ctx context.Context, messages []core.ChatMessage, options *core.LLMFullCompletionOptions) (core.ChatMessage, error) {
	var completion strings.Builder
	_, err := b.StreamChat(ctx, messages, options, nil, func(message core.ChatMessage) error {
		if message.Role == "thinking" {
			return nil
		}
		completion.WriteString(util.RenderChatMessage(message))
		return nil
	})
	if err != nil {
		return core.ChatMessage{}, err
	}
	return core.ChatMessage{Role: "assistant", Content: completion.String()}, nil
}

// CompileChatMessages 编译消息（对外透传，便于调用方预览上下文占用）。
func (b *BaseLLM) CompileChatMessages(_ context.Context, messages []core.ChatMessage, options core.LLMFullCompletionOptions) (core.CompiledChatMessagesReport, error) {
	completionOptions, _, _ := b.parseCompletionOptions(&options)
	completionOptions = modifyCompletionOptions(completionOptions)
	maxTokens := DefaultMaxOutputTokens(b.ContextLength())
	if completionOptions.MaxTokens != nil {
		maxTokens = *completionOptions.MaxTokens
	}
	known, hasKnown := b.KnownContextLength()
	var knownPtr *int
	if hasKnown {
		knownPtr = &known
	}
	return CompileChatMessages(CompileChatMessagesArgs{
		ModelName:          completionOptions.Model,
		Msgs:               messages,
		KnownContextLength: knownPtr,
		MaxTokens:          maxTokens,
		SupportsImages:     b.SupportsImages(),
		Tools:              completionOptions.Tools,
	})
}

// GetBatchedChunks 按嵌入批大小切分输入。
func (b *BaseLLM) GetBatchedChunks(chunks []string) [][]string {
	size := b.MaxEmbeddingBatchSize
	if size <= 0 {
		size = DefaultMaxBatchSize
	}
	batches := make([][]string, 0, (len(chunks)+size-1)/size)
	for i := 0; i < len(chunks); i += size {
		end := min(i+size, len(chunks))
		batches = append(batches, chunks[i:end])
	}
	return batches
}

// Embed 分批嵌入，带指数退避重试。
func (b *BaseLLM) Embed(ctx context.Context, chunks []string) ([][]float64, error) {
	out := make([][]float64, 0, len(chunks))
	for _, batch := range b.GetBatchedChunks(chunks) {
		if len(batch) == 0 {
			continue
		}
		embeddings, err := b.embedBatchWithBackoff(ctx, batch)
		if err != nil {
			return nil, err
		}
		out = append(out, embeddings...)
	}
	return out, nil
}

func (b *BaseLLM) embedBatchWithBackoff(ctx context.Context, batch []string) ([][]float64, error) {
	var lastErr error
	for attempt := 0; attempt <= 5; attempt++ {
		if b.EmbedHook == nil {
			return nil, errors.New("Embedding is not supported for provider type " + b.ProviderName())
		}
		embeddings, err := b.EmbedHook(ctx, batch)
		if err == nil {
			return embeddings, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(float64(500*time.Millisecond) * pow(2, attempt))):
		}
	}
	return nil, lastErr
}

// Rerank 重排；不支持时返回错误（与 TS 行为一致）。
func (b *BaseLLM) Rerank(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	if b.RerankHook != nil {
		return b.RerankHook(ctx, query, chunks)
	}
	return nil, errors.New("Reranking is not supported for provider type " + b.ProviderName())
}

// RenderPromptTemplate 渲染提示词模板（字符串走 handlebars，函数由模板自己处理）。
func (b *BaseLLM) RenderPromptTemplate(template core.PromptTemplate, history []core.ChatMessage, otherData map[string]string, canPutWordsInModelsMouth bool) any {
	if text, ok := template.(string); ok {
		data := map[string]string{}
		for key, value := range otherData {
			data[key] = value
		}
		if len(history) > 0 && history[0].Role == "system" {
			if content, ok := history[0].Content.(string); ok {
				data["system_message"] = content
			}
		}
		// shortcut: handlebars 渲染只注入 system_message 与 otherData，history 数组不参与变量替换。
		rendered, err := renderHandlebars(text, data)
		if err != nil {
			return text
		}
		return rendered
	}
	fn, ok := template.(core.PromptTemplateFunction)
	if !ok {
		return template
	}
	merged := map[string]string{}
	for key, value := range otherData {
		merged[key] = value
	}
	merged["supportsCompletions"] = boolString(b.SupportsCompletions())
	merged["supportsPrefill"] = boolString(b.SupportsPrefill())
	rendered := fn(history, merged)
	if messages, ok := rendered.([]core.ChatMessage); ok && len(messages) > 0 {
		last := messages[len(messages)-1]
		if last.Role == "assistant" && !canPutWordsInModelsMouth {
			if templateMessages := AutodetectTemplateFunction(b.Model, b.ProviderName(), AutodetectTemplateType(b.Model)); templateMessages != nil {
				return templateMessages(messages)
			}
		}
	}
	return rendered
}

func boolString(value bool) string {
	if value {
		return "true"
	}
	return "false"
}

// renderHandlebars 用 core/util/handlebars 渲染模板（无异步 helper）。
func renderHandlebars(template string, data map[string]string) (string, error) {
	return handlebars.RenderTemplatedString(template, data, nil, func(string) (string, error) { return "", nil }, func(string) (string, bool) { return "", false })
}

// lemonadeConnectionMessage 给出本地 Lemonade 连接失败时的提示。
func lemonadeConnectionMessage(installed bool) string {
	if runtimeGOOS() == "linux" {
		return "Unable to connect to local Lemonade instance. Please ensure Lemonade is running. Visit http://lemonade-server.ai for setup instructions."
	}
	if installed {
		return "Unable to connect to local Lemonade instance. Lemonade server may not be running."
	}
	return "Unable to connect to local Lemonade instance. Lemonade may not be installed or may not be running."
}

func runtimeGOOS() string { return runtime.GOOS }

// GetConfigurationStatus 默认返回 valid。
func (b *BaseLLM) GetConfigurationStatus() core.LLMConfigurationStatuses {
	return LLMConfigurationStatusValid
}

// ConfigTitle 返回配置里的模型标题（与 TS 的 title 字段对齐）。
func (b *BaseLLM) ConfigTitle() string { return b.Title }

// ConfigModel 返回配置里的模型名。
func (b *BaseLLM) ConfigModel() string { return b.Model }

// ConfigProviderName 返回配置里的 provider 名。
func (b *BaseLLM) ConfigProviderName() string { return b.ProviderName() }

// toolsAsAny 把工具列表转为 []any，供附件物化按名字识别 Read 工具。
func toolsAsAny(tools []core.Tool) []any {
	out := make([]any, len(tools))
	for i, tool := range tools {
		out[i] = tool
	}
	return out
}
