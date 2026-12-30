// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：Anthropic 适配器的纯函数工具——错误文案、Azure 端点识别、请求头、
// 缓存断点计数与补位、OpenAI→Anthropic 的 tool/tool_choice 转换、图片 MIME 推断。
// 来源：packages/openai-adapters/src/apis/AnthropicUtils.ts
package apis

import (
	"fmt"
	"net/url"
	"os"
	"strings"
)

// anthropicWarn 是告警输出钩子，测试可替换以捕获告警。
var anthropicWarn = func(msg string) { fmt.Fprintln(os.Stderr, msg) }

// GetAnthropicErrorMessage 把 Anthropic 错误类型映射为可读文案；未知类型回退原始 message。
func GetAnthropicErrorMessage(errorType, message string) string {
	switch errorType {
	case "api_error":
		return "An unexpected error has occurred internal to Anthropic's systems."
	case "invalid_request_error":
		return "There was an issue with the format or content of your request."
	case "authentication_error":
		return "There's an issue with your API key."
	case "permission_error":
		return "Your API key does not have permission to use the specified resource."
	case "not_found_error":
		return "The requested resource was not found."
	case "rate_limit_error":
		return "Your account has hit a rate limit."
	case "overloaded_error":
		return "Anthropic's API is temporarily overloaded. Please check their status page: https://status.anthropic.com/#past-incidents"
	case "timeout_error":
		return "Anthropic API timed out. Please check their status page: https://status.anthropic.com/#past-incidents"
	case "billing_error":
		return message
	default:
		return message
	}
}

// IsAzureAnthropicEndpoint 判断 apiBase 是否为 Azure 托管的 Anthropic 端点。
// 只认主机名后缀（路径里出现同样字样不算），与 TS 的 URL 解析语义一致。
func IsAzureAnthropicEndpoint(apiBase string) bool {
	if apiBase == "" {
		return false
	}
	parsed, err := url.Parse(apiBase)
	if err != nil || parsed.Hostname() == "" {
		return false
	}
	hostname := strings.ToLower(parsed.Hostname())
	return strings.HasSuffix(hostname, ".services.ai.azure.com") ||
		strings.HasSuffix(hostname, ".cognitiveservices.azure.com")
}

// GetAnthropicHeaders 构造 Anthropic 请求头；Azure 认知服务端点改用 api-key 头。
// enableContextManagement 可选，为 true 时追加 context-management beta。
func GetAnthropicHeaders(apiKey string, enableCaching bool, apiBase string, enableContextManagement ...bool) map[string]string {
	isAzure := IsAzureAnthropicEndpoint(apiBase)

	if isAzure && strings.HasPrefix(apiKey, "sk-ant-") {
		anthropicWarn("[TNT] Azure endpoint detected but API key appears to be a standard Anthropic key (sk-ant-*). " +
			"Azure endpoints require Azure API keys from your AI Foundry resource.")
	}

	authHeaderName := "x-api-key"
	if isAzure && strings.Contains(strings.ToLower(apiBase), "cognitiveservices.azure.com") {
		authHeaderName = "api-key"
	}

	headers := map[string]string{
		"Content-Type":      "application/json",
		"Accept":            "application/json",
		"anthropic-version": "2023-06-01",
		authHeaderName:      apiKey,
	}

	// beta 能力用逗号分隔；context management 只在显式开启时声明。
	var betas []string
	if enableCaching {
		betas = append(betas, "prompt-caching-2024-07-31")
	}
	if len(enableContextManagement) > 0 && enableContextManagement[0] {
		betas = append(betas, "context-management-2025-06-27")
	}
	if len(betas) > 0 {
		headers["anthropic-beta"] = strings.Join(betas, ",")
	}
	return headers
}

// AnthropicMaxCacheBreakpoints 是 Anthropic 单请求最多接受的 cache_control 断点数，
// 由 system、tools、messages 共享——超出是 400 而不是被静默丢弃。
const AnthropicMaxCacheBreakpoints = 4

// CountCacheBreakpoints 统计请求体（system/tools/messages 各处）已有的断点数。
func CountCacheBreakpoints(body map[string]any) int {
	blocksOf := func(value any) []any {
		items, _ := value.([]any)
		return items
	}
	total := 0
	for _, block := range blocksOf(body["system"]) {
		if m, ok := block.(map[string]any); ok && m["cache_control"] != nil {
			total++
		}
	}
	for _, tool := range blocksOf(body["tools"]) {
		if m, ok := tool.(map[string]any); ok && m["cache_control"] != nil {
			total++
		}
	}
	for _, message := range blocksOf(body["messages"]) {
		msg, ok := message.(map[string]any)
		if !ok {
			continue
		}
		for _, block := range blocksOf(msg["content"]) {
			if m, ok := block.(map[string]any); ok && m["cache_control"] != nil {
				total++
			}
		}
	}
	return total
}

// AddCacheControlToLastTwoUserMessages 从最新往旧给用户消息补缓存断点直到 limit。
// 只统计真实落下的断点（字符串 content 无处可放），并且幂等：已有的断点计入 limit。
// messages 接受 []any（或出现在 map 值里的 any），非法时直接返回。
func AddCacheControlToLastTwoUserMessages(messagesArg any, limitArg ...int) {
	messages, ok := messagesArg.([]any)
	if !ok {
		return
	}
	limit := 2
	if len(limitArg) > 0 {
		limit = limitArg[0]
	}
	countBreakpoints := func(msg map[string]any) int {
		content, ok := msg["content"].([]any)
		if !ok {
			return 0
		}
		count := 0
		for _, block := range content {
			if m, ok := block.(map[string]any); ok && m["cache_control"] != nil {
				count++
			}
		}
		return count
	}

	placed := 0
	for _, raw := range messages {
		if msg, ok := raw.(map[string]any); ok {
			placed += countBreakpoints(msg)
		}
	}

	for i := len(messages) - 1; i >= 0 && placed < limit; i-- {
		msg, ok := messages[i].(map[string]any)
		if !ok || msg["role"] != "user" {
			continue
		}
		content, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		if countBreakpoints(msg) > 0 {
			placed++
			continue
		}
		for j := len(content) - 1; j >= 0; j-- {
			part, ok := content[j].(map[string]any)
			if !ok || part["type"] != "text" {
				continue
			}
			part["cache_control"] = map[string]any{"type": "ephemeral"}
			placed++
			break
		}
	}
}

// OpenAIToolChoiceToAnthropicToolChoice 把 OpenAI 的 tool_choice 映射为 Anthropic 形态。
// "none" 与 custom 返回 nil（"none" 由上层剔除 tools 处理）。
func OpenAIToolChoiceToAnthropicToolChoice(toolChoice any) map[string]any {
	if toolChoice == nil {
		return nil
	}
	if s, ok := toolChoice.(string); ok {
		switch s {
		case "none":
			return nil
		case "required":
			return map[string]any{"type": "any"}
		case "auto":
			return map[string]any{"type": "auto"}
		default:
			return nil
		}
	}
	m, ok := toolChoice.(map[string]any)
	if !ok {
		return nil
	}
	switch m["type"] {
	case "allowed_tools":
		mode := "any"
		if allowed, ok := m["allowed_tools"].(map[string]any); ok {
			if allowed["mode"] == "auto" {
				mode = "auto"
			}
		}
		return map[string]any{"type": mode}
	case "custom":
		return nil
	case "function":
		name := ""
		if fn, ok := m["function"].(map[string]any); ok {
			name, _ = fn["name"].(string)
		}
		return map[string]any{"type": "tool", "name": name}
	default:
		return nil
	}
}

// OpenAIToolToAnthropicTool 把 OpenAI function 工具转成 Anthropic 工具定义；
// 非 function 类型按 TS 的抛错语义返回 nil（调用方在调用前应已过滤）。
func OpenAIToolToAnthropicTool(tool ChatCompletionTool) map[string]any {
	if tool.Type != "function" {
		anthropicWarn(fmt.Sprintf("Unsupported tool type in Anthropic: %s", tool.Type))
		return nil
	}
	return map[string]any{
		"name":         tool.Function.Name,
		"description":  tool.Function.Description,
		"input_schema": tool.Function.Parameters,
	}
}

// GetAnthropicMediaTypeFromDataUrl 从 data URL 推断图片 MIME；无法识别时回退 image/jpeg。
func GetAnthropicMediaTypeFromDataUrl(dataUrl string) string {
	if strings.HasPrefix(dataUrl, "data:") {
		rest := dataUrl[len("data:"):]
		if semi := strings.Index(rest, ";base64,"); semi > 0 {
			switch mime := rest[:semi]; mime {
			case "image/png", "image/gif", "image/webp":
				return mime
			}
		}
	}
	return "image/jpeg"
}

// DeepSeekAcceptsNoBreakpoints 描述 DeepSeek：工具与消息都不读断点，上限 0。
var DeepSeekAcceptsNoBreakpoints = func() *CacheControlFormat {
	accepts := false
	max := 0
	return &CacheControlFormat{
		AcceptsCacheControlOnTools:    &accepts,
		AcceptsCacheControlOnMessages: &accepts,
		MaxBreakpoints:                &max,
	}
}()

// IsDeepSeekEndpoint 按 apiBase 或模型名判断请求发往 DeepSeek。
func IsDeepSeekEndpoint(apiBase, model string) bool {
	return strings.Contains(strings.ToLower(apiBase), "api.deepseek.com") ||
		strings.Contains(strings.ToLower(model), "deepseek")
}
