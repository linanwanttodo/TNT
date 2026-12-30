// GenerateImage 工具：通过 OpenAI 兼容的 images 端点按文字提示生成一张图片并内联返回。
// 默认关闭：需要 TNT_IMAGE_GENERATION=1 与兼容端点（会话模型或 TNT_IMAGE_API_BASE/KEY/MODEL）。
//
// 来源：core/tools/generateImage.ts
package tools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// IsImageGenerationEnabled 报告图片生成开关是否打开（TNT_IMAGE_GENERATION=1/true）。
func IsImageGenerationEnabled() bool {
	flag := os.Getenv("TNT_IMAGE_GENERATION")
	return flag == "1" || strings.ToLower(flag) == "true"
}

var openAICompatibleProviders = map[string]bool{
	"openai":     true,
	"groq":       true,
	"deepseek":   true,
	"openrouter": true,
	"together":   true,
	"mistral":    true,
	"xai":        true,
	"lmstudio":   true,
	"ollama":     true,
	"llama.cpp":  true,
	"vllm":       true,
	"sglang":     true,
}

// ImageModelConfig 是生成图片所需的会话模型信息。
type ImageModelConfig struct {
	Provider string
	APIBase  string
	APIKey   string
}

// ImageEndpoint 是解析后的图片端点。
type ImageEndpoint struct {
	APIBase string
	APIKey  string
	Model   string
}

// ImageNotConfigured 是未配置时的说明文案。
const ImageNotConfigured = "Image generation is not configured. Enable it with TNT_IMAGE_GENERATION=1 and either use an OpenAI-compatible chat model or set TNT_IMAGE_API_BASE and TNT_IMAGE_API_KEY (optionally TNT_IMAGE_MODEL)."

// ResolveImageEndpoint 与会话模型/环境变量解析出图片端点。
func ResolveImageEndpoint(env func(string) string, chatModel *ImageModelConfig) ImageEndpoint {
	provider := ""
	if chatModel != nil {
		provider = strings.ToLower(chatModel.Provider)
	}
	explicitBase := strings.TrimSpace(env("TNT_IMAGE_API_BASE"))
	apiBase := explicitBase
	if apiBase == "" && chatModel != nil {
		if provider != "" && openAICompatibleProviders[provider] {
			apiBase = chatModel.APIBase
		} else if provider == "openai" && chatModel.APIKey != "" {
			apiBase = "https://api.openai.com/v1"
		} else if provider == "groq" && chatModel.APIKey != "" {
			apiBase = "https://api.groq.com/openai/v1"
		}
	}
	apiBase = strings.TrimSuffix(apiBase, "/")
	// 会话密钥只发给会话模型自己的端点；显式图片 base 是不同 origin，需要自己的密钥。
	apiKey := env("TNT_IMAGE_API_KEY")
	if apiKey == "" && explicitBase == "" && chatModel != nil {
		apiKey = chatModel.APIKey
	}
	model := strings.TrimSpace(env("TNT_IMAGE_MODEL"))
	if model == "" {
		model = "gpt-image-1"
	}
	return ImageEndpoint{APIBase: apiBase, APIKey: apiKey, Model: model}
}

// defaultGenerateFetch 用标准库 http 客户端发请求。
func defaultGenerateFetch(ctx context.Context, request *http.Request) (*http.Response, error) {
	return http.DefaultClient.Do(request.WithContext(ctx))
}

func defaultGenerateModelState(ctx context.Context) *ImageModelConfig {
	services, ok := engine.TryEngineServices(ctx)
	if !ok || services.Model == nil {
		return nil
	}
	state := services.Model.GetState()
	if state.Model == nil {
		return nil
	}
	return &ImageModelConfig{Provider: state.Model.Provider}
}

// GenerateImageDeps 允许替换网络请求、环境读取与模型状态（测试与集成用）。
var GenerateImageDeps = struct {
	FetchFn    func(ctx context.Context, request *http.Request) (*http.Response, error)
	Env        func(name string) string
	ModelState func(ctx context.Context) *ImageModelConfig
}{
	FetchFn:    defaultGenerateFetch,
	Env:        os.Getenv,
	ModelState: defaultGenerateModelState,
}

func imageSaveError(message string) error {
	return util.NewTntError(util.TntErrorReasonUnspecified, message)
}

var imageExtensions = map[string][]string{
	"image/png":  {".png"},
	"image/jpeg": {".jpg", ".jpeg"},
	"image/webp": {".webp"},
}

func writeGeneratedImage(data []byte, filepathValue string) (string, error) {
	if filepathValue == "" {
		return "", nil
	}
	absolute := resolveWithinWorkspace(filepathValue)
	if absolute == nil || *absolute == "" || !isWithinWorkspace(*absolute, "") {
		return "", imageSaveError(fmt.Sprintf("Generated images must be written inside the workspace: %s", filepathValue))
	}
	mime := imageMime(data)
	allowed := imageExtensions[mime]
	lower := strings.ToLower(*absolute)
	matched := false
	for _, extension := range allowed {
		if strings.HasSuffix(lower, extension) {
			matched = true
			break
		}
	}
	if !matched {
		return "", imageSaveError(fmt.Sprintf("The generated image is %s; use a filepath ending in %s.", mime, strings.Join(allowed, " or ")))
	}
	if err := os.MkdirAll(filepath.Dir(*absolute), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(*absolute, data, 0o644); err != nil {
		return "", err
	}
	relative, err := filepath.Rel(workspaceRoot(), *absolute)
	if err != nil || relative == "" {
		return *absolute, nil
	}
	return relative, nil
}

func imageMime(data []byte) string {
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 {
		return "image/jpeg"
	}
	if len(data) >= 12 && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	return "image/png"
}

const (
	maxImageInlineBytes   = 3 * 1024 * 1024
	maxImageDownloadBytes = 32 * 1024 * 1024
	maxImageRedirects     = 5
	generationTimeout     = 120 * time.Second
)

var (
	privateV4Pattern       = regexp.MustCompile(`^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$`)
	ipv4MappedPattern      = regexp.MustCompile(`^::ffff:(.+)$`)
	privateV6PrefixPattern = regexp.MustCompile(`^(?:fc|fd|fe[89ab])[0-9a-f]?:`)
)

func isPrivateHost(hostname string) bool {
	host := strings.ToLower(hostname)
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if host == "::" || host == "::1" || host == "0.0.0.0" {
		return true
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") ||
		host == "metadata.google.internal" || host == "metadata" || host == "instance-data" {
		return true
	}
	candidate := host
	if mapped := ipv4MappedPattern.FindStringSubmatch(host); mapped != nil {
		candidate = mapped[1]
	}
	if v4 := privateV4Pattern.FindStringSubmatch(candidate); v4 != nil {
		a, _ := strconv.Atoi(v4[1])
		b, _ := strconv.Atoi(v4[2])
		return a == 0 || a == 10 || a == 127 ||
			(a == 100 && b >= 64 && b <= 127) ||
			(a == 169 && b == 254) ||
			(a == 172 && b >= 16 && b <= 31) ||
			(a == 192 && b == 168)
	}
	return privateV6PrefixPattern.MatchString(host)
}

// ImageURLRefusal 判断端点返回的图片 URL 能否下载：同 origin 的与端点同等信任；
// 其它下载必须 HTTPS 且不能指向 loopback/私有/链路本地（元数据）地址。
func ImageURLRefusal(raw, endpointBase string) string {
	base, err := url.Parse(strings.TrimSuffix(endpointBase, "/") + "/")
	if err != nil {
		return "the image URL is not an absolute URL"
	}
	parsed, err := base.Parse(raw)
	if err != nil {
		return "the image URL is not an absolute URL"
	}
	if parsed.Scheme != "https" && parsed.Scheme != "http" {
		return "the image URL uses " + parsed.Scheme
	}
	sameOrigin := false
	if endpointURL, endpointErr := url.Parse(endpointBase); endpointErr == nil {
		sameOrigin = normalizedOrigin(parsed) == normalizedOrigin(endpointURL)
	}
	if sameOrigin {
		return ""
	}
	if parsed.Scheme != "https" {
		return "image URLs from another origin must use https"
	}
	if isPrivateHost(parsed.Hostname()) {
		return fmt.Sprintf("the image URL points at the private or metadata address %s", parsed.Hostname())
	}
	return ""
}

func normalizedOrigin(parsed *url.URL) string {
	scheme := strings.ToLower(parsed.Scheme)
	host := strings.ToLower(parsed.Hostname())
	port := parsed.Port()
	if (scheme == "http" && port == "80") || (scheme == "https" && port == "443") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + host + ":" + port
	}
	return scheme + "://" + host
}

func downloadImage(ctx context.Context, rawURL, endpointBase string, fetchFn func(context.Context, *http.Request) (*http.Response, error)) (*http.Response, error) {
	target := rawURL
	for hop := 0; hop <= maxImageRedirects; hop++ {
		if refusal := ImageURLRefusal(target, endpointBase); refusal != "" {
			return nil, errors.New(refusal)
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
		if err != nil {
			return nil, err
		}
		response, err := fetchFn(ctx, request)
		if err != nil {
			return nil, err
		}
		if isRedirectStatus(response.StatusCode) {
			location := response.Header.Get("Location")
			if location == "" {
				return response, nil
			}
			if response.Body != nil {
				_, _ = io.Copy(io.Discard, response.Body)
				_ = response.Body.Close()
			}
			resolved, ok := resolveRedirect(location, target)
			if !ok {
				return response, nil
			}
			target = resolved
			continue
		}
		return response, nil
	}
	return nil, errors.New("the image URL redirected too many times")
}

func readBoundedBody(response *http.Response, limit int) ([]byte, error) {
	tooLarge := fmt.Sprintf("the downloaded image is larger than %d bytes", limit)
	if declared, err := strconv.ParseFloat(response.Header.Get("Content-Length"), 64); err == nil && declared > float64(limit) {
		if response.Body != nil {
			_ = response.Body.Close()
		}
		return nil, errors.New(tooLarge)
	}
	if response.Body == nil {
		return nil, nil
	}
	defer response.Body.Close()
	limited := io.LimitReader(response.Body, int64(limit)+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if len(data) > limit {
		return nil, errors.New(tooLarge)
	}
	return data, nil
}

// GenerateImageTool 是 GenerateImage 工具定义。
var GenerateImageTool = &Tool{
	Name:        "GenerateImage",
	DisplayName: "GenerateImage",
	Description: `Generate one image from a prose prompt through an OpenAI-compatible images endpoint and return it inline.
Off by default: the operator enables it with TNT_IMAGE_GENERATION=1 and configures a compatible endpoint. An optional filepath writes a .png, .jpg or .webp copy matching the returned image inside the workspace; the image is returned either way.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"prompt"},
		Properties: map[string]ParameterSchema{
			"prompt": {
				Type:        "string",
				Description: "What the image should contain, described in prose",
			},
			"size": {
				Type:        "string",
				Description: `Optional image dimensions such as "1024x1024"`,
			},
			"filepath": {
				Type:        "string",
				Description: "Optional workspace path ending in .png, .jpg or .webp to save a copy; the image is returned inline with or without it",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySignal,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		prompt := ""
		if text, ok := args["prompt"].(string); ok {
			prompt = strings.TrimSpace(text)
		}
		nextArgs := copyAnyMap(args)
		nextArgs["prompt"] = prompt
		return PreprocessToolCallResult{
			Args: nextArgs,
			Preview: []ToolCallPreview{
				{Type: "text", Content: "Will generate an image for " + FormatToolArgument(prompt)},
			},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		if err := ThrowIfAborted(ctx); err != nil {
			return nil, err
		}
		prompt := ""
		if text, ok := args["prompt"].(string); ok {
			prompt = strings.TrimSpace(text)
		}
		if prompt == "" {
			return formatToolError(
				"prompt is empty",
				"an image request needs a description of what to draw",
				"pass a non-empty prompt",
			), nil
		}
		if !IsImageGenerationEnabled() {
			return formatToolError(
				"image generation is disabled",
				"GenerateImage is opt-in and off by default",
				"set TNT_IMAGE_GENERATION=1 to enable it for this run",
			), nil
		}
		modelState := GenerateImageDeps.ModelState(ctx)
		endpoint := ResolveImageEndpoint(GenerateImageDeps.Env, modelState)
		if endpoint.APIBase == "" {
			return formatToolError(
				"no image endpoint is configured",
				ImageNotConfigured,
				"configure an OpenAI-compatible chat model, or set TNT_IMAGE_API_BASE/TNT_IMAGE_API_KEY/TNT_IMAGE_MODEL",
			), nil
		}
		body := map[string]any{
			"model":  endpoint.Model,
			"prompt": prompt,
			"n":      1,
		}
		if size, ok := args["size"].(string); ok && strings.TrimSpace(size) != "" {
			body["size"] = strings.TrimSpace(size)
		}
		encodedBody, _ := json.Marshal(body)

		result, err := requestGeneratedImage(ctx, endpoint, string(encodedBody), prompt, args)
		if err != nil {
			return formatToolError(
				"image generation request failed",
				errorMessage(err),
				"check network access and the configured TNT_IMAGE_API_BASE, then retry",
			), nil
		}
		return result, nil
	},
}

// requestGeneratedImage 发起生成请求、下载/解码图片并按需落盘。
// 返回的错误由调用方包装成统一的“request failed”三段式文案。
func requestGeneratedImage(ctx context.Context, endpoint ImageEndpoint, requestBody, prompt string, args map[string]any) (ToolRunResult, error) {
	requestCtx, cancel := context.WithTimeout(ctx, generationTimeout)
	defer cancel()
	request, err := http.NewRequestWithContext(requestCtx, http.MethodPost, endpoint.APIBase+"/images/generations", strings.NewReader(requestBody))
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	if endpoint.APIKey != "" {
		request.Header.Set("Authorization", "Bearer "+endpoint.APIKey)
	}
	response, err := GenerateImageDeps.FetchFn(requestCtx, request)
	if err != nil {
		return nil, err
	}
	if response.Body != nil {
		defer response.Body.Close()
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		detail := ""
		if response.Body != nil {
			raw, _ := io.ReadAll(io.LimitReader(response.Body, 4096))
			detail = string(raw)
			if len(detail) > 300 {
				detail = detail[:300]
			}
		}
		if detail == "" {
			detail = response.Status
		}
		return formatToolError(
			fmt.Sprintf("image generation failed (%d)", response.StatusCode),
			detail,
			"check that the configured endpoint supports /images/generations and that the model name is valid",
		), nil
	}

	var payload struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
			URL     string `json:"url"`
		} `json:"data"`
	}
	if response.Body != nil {
		if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
			return nil, err
		}
	}
	var data []byte
	if len(payload.Data) > 0 {
		item := payload.Data[0]
		if item.B64JSON != "" {
			decoded, decodeErr := base64.StdEncoding.DecodeString(item.B64JSON)
			if decodeErr != nil {
				return nil, decodeErr
			}
			data = decoded
		} else if item.URL != "" {
			imageResponse, downloadErr := downloadImage(ctx, item.URL, endpoint.APIBase, GenerateImageDeps.FetchFn)
			if downloadErr != nil {
				return formatToolError(
					"refused to download the generated image",
					downloadErr.Error(),
					"configure an endpoint that returns b64_json, or one whose image URLs are on the same origin",
				), nil
			}
			if imageResponse.Body != nil {
				defer imageResponse.Body.Close()
			}
			if imageResponse.StatusCode < 200 || imageResponse.StatusCode >= 300 {
				return formatToolError(
					fmt.Sprintf("downloading the generated image failed (%d)", imageResponse.StatusCode),
					"the endpoint returned an image URL that could not be fetched",
					"retry the generation, or configure an endpoint that returns b64_json",
				), nil
			}
			bounded, readErr := readBoundedBody(imageResponse, maxImageDownloadBytes)
			if readErr != nil {
				return formatToolError(
					"the generated image download was rejected",
					readErr.Error(),
					"retry the generation, or configure an endpoint that returns b64_json",
				), nil
			}
			data = bounded
		}
	}
	if len(data) == 0 {
		return formatToolError(
			"the image endpoint returned no image data",
			"the response contained neither b64_json nor a fetchable url",
			"check the endpoint and model; some models use different response fields",
		), nil
	}
	filepathValue, _ := args["filepath"].(string)
	saved, saveErr := writeGeneratedImage(data, filepathValue)
	if saveErr != nil {
		return nil, saveErr
	}
	mimeType := imageMime(data)
	summary := fmt.Sprintf("Generated an image for %s (%d bytes, model %s)", FormatToolArgument(prompt), len(data), endpoint.Model)
	if saved != "" {
		summary += ", saved to " + saved
	}
	summary += "."
	if len(data) > maxImageInlineBytes {
		return summary + " The image is too large to attach inline (limit 3 MB); use the saved file instead.", nil
	}
	return ToolResult{
		Content: summary,
		Images:  []ToolImage{{MimeType: mimeType, Data: base64.StdEncoding.EncodeToString(data)}},
	}, nil
}
