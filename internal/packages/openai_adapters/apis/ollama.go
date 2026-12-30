// 本文件：Ollama 适配器（OpenAI 兼容 + 探测本地服务器的上下文窗口）。
// 来源：packages/openai-adapters/src/apis/Ollama.ts
package apis

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// DefaultOllamaContextLength 是服务器没有返回上下文窗口时的兜底值。
const DefaultOllamaContextLength = 8192

// ollamaShowTimeout 是 /api/show 探测的超时。
const ollamaShowTimeout = 3 * time.Second

var (
	ollamaContextKeyPattern  = regexp.MustCompile(`(^|\.)context_length$`)
	ollamaNumCtxParamPattern = regexp.MustCompile(`(?:^|\n)\s*num_ctx\s+(\d+)`)
)

// OllamaShowURL 由 OpenAI 兼容基地址反推 /api/show 地址。
func OllamaShowURL(apiBase string) string {
	if apiBase == "" {
		apiBase = "http://localhost:11434/v1"
	}
	base := strings.TrimRight(apiBase, "/")
	root := strings.TrimSuffix(base, "/v1")
	return root + "/api/show"
}

// ExtractOllamaContextLength 从 /api/show 响应里读上下文窗口；读不到返回 0。
func ExtractOllamaContextLength(show any) int {
	obj, ok := show.(map[string]any)
	if !ok || obj == nil {
		return 0
	}
	if info, ok := obj["model_info"].(map[string]any); ok && info != nil {
		if direct, ok := info["num_ctx"].(float64); ok && direct > 0 {
			return int(direct)
		}
		for key, value := range info {
			if ollamaContextKeyPattern.MatchString(key) {
				if v, ok := value.(float64); ok && v > 0 {
					return int(v)
				}
			}
		}
	}
	if parameters, ok := obj["parameters"].(string); ok {
		if match := ollamaNumCtxParamPattern.FindStringSubmatch(parameters); match != nil {
			if parsed, err := strconv.Atoi(match[1]); err == nil && parsed > 0 {
				return parsed
			}
		}
	}
	return 0
}

// FetchOllamaContextLength 询问 Ollama 服务器模型实际运行的上下文窗口；
// 不可达、超时或没有窗口时返回 0。
func FetchOllamaContextLength(apiBase, model string) int {
	ctx, cancel := context.WithTimeout(context.Background(), ollamaShowTimeout)
	defer cancel()
	payload, _ := json.Marshal(map[string]string{"model": model})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, OllamaShowURL(apiBase), bytes.NewReader(payload))
	if err != nil {
		return 0
	}
	req.Header.Set("Content-Type", "application/json")
	client, err := httpClientFor(nil)
	if err != nil {
		return 0
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0
	}
	var decoded any
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return 0
	}
	return ExtractOllamaContextLength(decoded)
}

// OllamaApi 复用 OpenAI 适配器，构造时异步探测上下文窗口。
type OllamaApi struct {
	*OpenAIApi
	contextLengthDiscovery chan int
}

// NewOllamaApi 构造 Ollama 适配器并启动上下文窗口探测。
func NewOllamaApi(config LlmConfig) *OllamaApi {
	api := &OllamaApi{OpenAIApi: NewOpenAIApi(config), contextLengthDiscovery: make(chan int, 1)}
	go func() {
		api.contextLengthDiscovery <- FetchOllamaContextLength(config.APIBase, config.Model)
	}()
	return api
}

// DiscoverContextLength 等待并返回服务器报告的上下文窗口；探测失败返回 0。
func (a *OllamaApi) DiscoverContextLength() int {
	return <-a.contextLengthDiscovery
}
