// 文件用途：按 provider 拉取可用模型列表（Ollama 库、OpenRouter、Anthropic、Gemini、通用 listModels）。
// 来源：core/llm/fetchModels.ts
package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

// FetchedModel 是拉取到的模型条目。
type FetchedModel struct {
	Name          string `json:"name"`
	ModelID       string `json:"modelId,omitempty"`
	Description   string `json:"description,omitempty"`
	Icon          string `json:"icon,omitempty"`
	ContextLength int    `json:"contextLength,omitempty"`
	MaxTokens     int    `json:"maxTokens,omitempty"`
	SupportsTools *bool  `json:"supportsTools,omitempty"`
}

var ollamaExcludedCapabilities = []string{"vision", "audio", "embedding"}

var ollamaIconMap = map[string]string{
	"llama": "meta.png", "codellama": "meta.png", "phind-codellama": "meta.png",
	"deepseek": "deepseek.png", "deepcoder": "deepseek.png", "deepscaler": "deepseek.png",
	"mistral": "mistral.png", "mixtral": "mistral.png", "codestral": "mistral.png",
	"devstral": "mistral.png", "magistral": "mistral.png", "mathstral": "mistral.png", "ministral": "mistral.png",
	"gemma": "gemini.png", "codegemma": "gemini.png", "gemini-": "gemini.png",
	"qwen": "qwen.png", "codeqwen": "qwen.png", "qwq": "qwen.png",
	"command": "cohere.png", "aya": "cohere.png",
	"granite": "ibm.png", "nemotron": "nvidia.png", "kimi": "moonshot.png",
	"glm": "zai.svg", "codegeex": "zai.svg",
	"wizardcoder": "wizardlm.png", "wizardlm": "wizardlm.png", "wizard-": "wizardlm.png",
	"olmo": "allenai.png", "tulu": "allenai.png",
	"firefunction": "fireworks.png", "gpt-oss": "openai.png",
}

func getOllamaIcon(modelName string) string {
	if icon, ok := ollamaIconMap[modelName]; ok {
		return icon
	}
	bestMatch := ""
	for prefix := range ollamaIconMap {
		if strings.HasPrefix(modelName, prefix) && len(prefix) > len(bestMatch) {
			bestMatch = prefix
		}
	}
	if bestMatch != "" {
		return ollamaIconMap[bestMatch]
	}
	return "ollama.png"
}

// ListProviderModels 是通用 listModels 的可注入钩子。
// shortcut: llms 注册表（batch 06.4，internal/core/llm/llms/llms.go）落盘后由其 init 注入
// LLMFromProviderAndOptions(...).ListModels；未注入时返回错误。
var ListProviderModels func(ctx context.Context, provider, apiKey, apiBase string) ([]string, error)

func getJSON(ctx context.Context, client *http.Client, rawURL string, headers map[string]string) (any, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, 0, err
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, resp.StatusCode, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var parsed any
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, resp.StatusCode, err
	}
	return parsed, resp.StatusCode, nil
}

func fetchOllamaModels(ctx context.Context, client *http.Client) []FetchedModel {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://ollama.com/library", nil)
	if err != nil {
		return []FetchedModel{}
	}
	resp, err := client.Do(req)
	if err != nil {
		return []FetchedModel{}
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return []FetchedModel{}
	}
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return []FetchedModel{}
	}
	html := string(raw)
	models := []FetchedModel{}
	items := strings.Split(html, "x-test-model class=")
	seen := map[string]struct{}{}
	nameRe := regexp.MustCompile(`href="/library/([^"]+)"`)
	capRe := regexp.MustCompile(`x-test-capability[^>]*>([^<]+)<`)
	sizeRe := regexp.MustCompile(`x-test-size[^>]*>([^<]+)<`)
	descRe := regexp.MustCompile(`<p class="max-w-lg[^"]*">([^<]+)<`)

	for i := 1; i < len(items); i++ {
		item := items[i]
		nameMatch := nameRe.FindStringSubmatch(item)
		if len(nameMatch) < 2 {
			continue
		}
		name := nameMatch[1]
		if _, dup := seen[name]; dup {
			continue
		}
		capabilities := []string{}
		for _, match := range capRe.FindAllStringSubmatch(item, -1) {
			capabilities = append(capabilities, strings.ToLower(strings.TrimSpace(match[1])))
		}
		excluded := false
		for _, capability := range capabilities {
			if containsString(ollamaExcludedCapabilities, capability) {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		sizes := []string{}
		for _, match := range sizeRe.FindAllStringSubmatch(item, -1) {
			sizes = append(sizes, strings.TrimSpace(match[1]))
		}
		description := ""
		if descMatch := descRe.FindStringSubmatch(item); len(descMatch) >= 2 {
			description = strings.TrimSpace(descMatch[1])
		} else {
			sizeLabel := ""
			if len(sizes) > 0 {
				sizeLabel = " (" + strings.Join(sizes, ", ") + ")"
			}
			description = "Ollama model: " + name + sizeLabel
		}
		seen[name] = struct{}{}
		supportsTools := containsString(capabilities, "tools")
		models = append(models, FetchedModel{
			Name:          name,
			Description:   description,
			Icon:          getOllamaIcon(name),
			SupportsTools: &supportsTools,
		})
	}
	return models
}

func fetchOpenRouterModels(ctx context.Context, client *http.Client) []FetchedModel {
	parsed, _, err := getJSON(ctx, client, "https://openrouter.ai/api/v1/models", nil)
	if err != nil {
		return []FetchedModel{}
	}
	root, ok := parsed.(map[string]any)
	if !ok {
		return []FetchedModel{}
	}
	dataList, ok := root["data"].([]any)
	if !ok {
		return []FetchedModel{}
	}
	models := make([]FetchedModel, 0, len(dataList))
	for _, item := range dataList {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := entry["id"].(string)
		name, _ := entry["name"].(string)
		if id == "" || name == "" {
			continue
		}
		model := FetchedModel{Name: name, ModelID: id, Icon: "openrouter.png"}
		model.ContextLength = intOf(entry["context_length"])
		if topProvider, ok := entry["top_provider"].(map[string]any); ok {
			model.MaxTokens = intOf(topProvider["max_completion_tokens"])
		}
		supportsTools := false
		if params, ok := entry["supported_parameters"].([]any); ok {
			for _, param := range params {
				if param == "tools" {
					supportsTools = true
				}
			}
		}
		model.SupportsTools = &supportsTools
		models = append(models, model)
	}
	return models
}

func fetchAnthropicModels(ctx context.Context, client *http.Client, apiKey string) ([]FetchedModel, error) {
	parsed, _, err := getJSON(ctx, client, "https://api.anthropic.com/v1/models?limit=100", map[string]string{
		"x-api-key":         apiKey,
		"anthropic-version": "2023-06-01",
	})
	if err != nil {
		return nil, fmt.Errorf("Failed to fetch Anthropic models: %w", err)
	}
	root, _ := parsed.(map[string]any)
	models := []FetchedModel{}
	if root == nil {
		return models, nil
	}
	dataList, _ := root["data"].([]any)
	for _, item := range dataList {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		id, _ := entry["id"].(string)
		name, _ := entry["display_name"].(string)
		if name == "" {
			name = id
		}
		supportsTools := true
		models = append(models, FetchedModel{
			Name:          name,
			ModelID:       id,
			Icon:          "anthropic.png",
			ContextLength: intOf(entry["max_input_tokens"]),
			MaxTokens:     intOf(entry["max_tokens"]),
			SupportsTools: &supportsTools,
		})
	}
	return models, nil
}

func fetchGeminiModels(ctx context.Context, client *http.Client, apiKey, apiBase string) ([]FetchedModel, error) {
	base := apiBase
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta/"
	}
	parsed, _, err := getJSON(ctx, client, geminiModelsURL(base, apiKey), nil)
	if err != nil {
		return nil, fmt.Errorf("Failed to fetch Gemini models: %w", err)
	}
	root, _ := parsed.(map[string]any)
	models := []FetchedModel{}
	if root == nil {
		return models, nil
	}
	dataList, _ := root["models"].([]any)
	for _, item := range dataList {
		entry, ok := item.(map[string]any)
		if !ok {
			continue
		}
		rawName, _ := entry["name"].(string)
		id := strings.Replace(rawName, "models/", "", 1)
		methods := []string{}
		if list, ok := entry["supportedGenerationMethods"].([]any); ok {
			for _, m := range list {
				if s, ok := m.(string); ok {
					methods = append(methods, s)
				}
			}
		}
		if strings.HasPrefix(id, "gemini-2.0") || strings.HasPrefix(id, "gemma-") ||
			strings.HasPrefix(id, "nano-banana") || strings.HasPrefix(id, "lyria") ||
			!containsString(methods, "generateContent") || containsString(methods, "embedContent") ||
			containsString(methods, "predict") || containsString(methods, "predictLongRunning") ||
			containsString(methods, "bidiGenerateContent") ||
			strings.Contains(id, "tts") || strings.Contains(id, "image") ||
			strings.Contains(id, "robotics") || strings.Contains(id, "computer-use") {
			continue
		}
		name, _ := entry["displayName"].(string)
		if name == "" {
			name = id
		}
		supportsTools := true
		models = append(models, FetchedModel{
			Name:          name,
			ModelID:       id,
			Icon:          "gemini.png",
			ContextLength: intOf(entry["inputTokenLimit"]),
			MaxTokens:     intOf(entry["outputTokenLimit"]),
			SupportsTools: &supportsTools,
		})
	}
	return models, nil
}

func geminiModelsURL(base, apiKey string) string {
	parsed, err := url.Parse(base)
	if err != nil {
		return base + "models?key=" + url.QueryEscape(apiKey)
	}
	if !strings.HasSuffix(parsed.Path, "/") {
		parsed.Path += "/"
	}
	parsed.Path += "models"
	query := parsed.Query()
	query.Set("key", apiKey)
	parsed.RawQuery = query.Encode()
	return parsed.String()
}

func fetchProviderModelsViaListModels(ctx context.Context, provider, apiKey, apiBase string) ([]FetchedModel, error) {
	if ListProviderModels == nil {
		return nil, errors.New("Failed to fetch models for " + provider + ": llms registry not wired")
	}
	ids, err := ListProviderModels(ctx, provider, apiKey, apiBase)
	if err != nil {
		return nil, fmt.Errorf("Failed to fetch models for %s: %w", provider, err)
	}
	models := make([]FetchedModel, 0, len(ids))
	for _, id := range ids {
		models = append(models, FetchedModel{Name: id})
	}
	return models, nil
}

// FetchModels 按 provider 拉取模型列表；网络类 provider 失败时返回错误，Ollama/OpenRouter 失败返回空列表。
func FetchModels(ctx context.Context, provider, apiKey, apiBase string) ([]FetchedModel, error) {
	client := &http.Client{}
	switch provider {
	case "ollama":
		return fetchOllamaModels(ctx, client), nil
	case "openrouter":
		return fetchOpenRouterModels(ctx, client), nil
	case "anthropic":
		return fetchAnthropicModels(ctx, client, apiKey)
	case "gemini":
		return fetchGeminiModels(ctx, client, apiKey, apiBase)
	default:
		return fetchProviderModelsViaListModels(ctx, provider, apiKey, apiBase)
	}
}

func intOf(value any) int {
	switch v := value.(type) {
	case float64:
		return int(v)
	case int:
		return v
	case int64:
		return int(v)
	}
	return 0
}
