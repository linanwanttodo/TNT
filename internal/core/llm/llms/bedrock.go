// 文件用途：AWS Bedrock provider（Converse 流式聊天、InvokeModel 嵌入与重排、思考块与提示词缓存）。
// 来源：core/llm/llms/Bedrock.ts
//
// 说明：TS 版依赖 @aws-sdk/client-bedrock-runtime；Go 版用标准库实现了最小 AWS SigV4 签名、
// Bearer token 鉴权与 aws-eventstream 二进制帧解析，避免引入 AWS SDK 依赖。
package llms

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/llm/utils"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// bedrockModelConfig 描述某一模型族在 InvokeModel 上的负载/响应格式。
type bedrockModelConfig struct {
	formatPayload    func(text string) map[string]any
	extractEmbedding func(responseBody map[string]any) [][]float64
}

// Bedrock 是 AWS Bedrock provider。
type Bedrock struct {
	llm.BaseLLM

	mu                 sync.Mutex
	requestOptionsHead map[string]string
	cacheReadTokens    int
	cacheWriteTokens   int
}

// memoryTokenSource 是 Bearer token 鉴权方式的占位（API key 即 token）。
type memoryTokenSource struct{ token string }

// Token 返回当前 token。
func (s memoryTokenSource) Token() (string, error) { return s.token, nil }

// NewBedrock 构造 Bedrock provider。
func NewBedrock(options llm.LLMOptions) *Bedrock {
	if options.Region == "" {
		options.Region = "us-east-1"
	}
	if options.Model == "" {
		options.Model = "anthropic.claude-3-sonnet-20240229-v1:0"
	}
	if options.Profile == "" {
		options.Profile = "bedrock"
	}
	if options.APIBase == "" {
		options.APIBase = fmt.Sprintf("https://bedrock-runtime.%s.amazonaws.com", options.Region)
	}
	b := &Bedrock{BaseLLM: llm.NewBaseLLM("bedrock", options), requestOptionsHead: map[string]string{}}
	b.StreamChatHook = b.streamChat
	b.StreamCompleteHook = b.streamComplete
	b.EmbedHook = b.embed
	b.RerankHook = b.rerank
	return b
}

// bedrockEndpoint 去掉 BaseLLM 统一补上的尾斜杠，拼出 REST 端点。
func bedrockEndpoint(apiBase, path string) string {
	return strings.TrimSuffix(apiBase, "/") + path
}

func (b *Bedrock) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	_, err := b.streamChat(ctx, []core.ChatMessage{{Role: "user", Content: prompt}}, options, func(update core.ChatMessage) error {
		return emit(util.RenderChatMessage(update))
	})
	return core.PromptLog{}, err
}

func (b *Bedrock) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	input := b.generateConverseInput(messages, options)

	body := encodeJSON(input)
	endpoint := bedrockEndpoint(b.APIBase, "/model/"+url.PathEscape(options.Model)+"/converse-stream")
	resp, err := b.doSignedRequest(ctx, "POST", endpoint, body, map[string]string{"Accept": "application/vnd.amazon.eventstream"})
	if err != nil {
		return core.PromptLog{}, err
	}
	defer resp.Body.Close()
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return core.PromptLog{}, fmt.Errorf("Bedrock converse-stream failed (%d): %s", resp.StatusCode, text)
	}

	// 新请求开始时重置缓存计数。
	b.mu.Lock()
	b.cacheReadTokens = 0
	b.cacheWriteTokens = 0
	b.mu.Unlock()

	err = streamEventStream(resp.Body, func(event map[string]any) error {
		if metadata, ok := event["metadata"].(map[string]any); ok {
			if usage, ok := metadata["usage"].(map[string]any); ok {
				fmt.Println(string(encodeJSON(usage)))
			}
		}
		if delta, ok := event["contentBlockDelta"].(map[string]any); ok {
			if inner, ok := delta["delta"].(map[string]any); ok {
				if text := str(inner["text"]); text != "" {
					return emit(core.ChatMessage{Role: "assistant", Content: text})
				}
				if reasoning, ok := inner["reasoningContent"].(map[string]any); ok {
					if text := str(reasoning["text"]); text != "" {
						return emit(core.ChatMessage{Role: "thinking", Content: text})
					}
					if sig := str(reasoning["signature"]); sig != "" {
						return emit(core.ChatMessage{Role: "thinking", Content: "", Signature: sig})
					}
				}
				if reasoning, ok := inner["reasoningContent"].(map[string]any); ok {
					if _, hasRedacted := reasoning["redactedContent"]; hasRedacted {
						// 与 TS 一致：redacted 分支沿用 reasoningDelta.text（通常为空串）。
						return emit(core.ChatMessage{Role: "thinking", Content: "", RedactedThinking: str(reasoning["text"])})
					}
				}
				if toolUse, ok := inner["toolUse"].(map[string]any); ok {
					return emit(core.ChatMessage{
						Role:    "assistant",
						Content: "",
						ToolCalls: []core.ToolCallDelta{{
							ID:   str(toolUse["toolUseId"]),
							Type: "function",
							Function: &core.ToolCallFunction{
								Name:      str(toolUse["name"]),
								Arguments: str(toolUse["input"]),
							},
						}},
					})
				}
			}
		}
		if start, ok := event["contentBlockStart"].(map[string]any); ok {
			if toolUse, ok := nestedMap(start, "start", "toolUse")["toolUseId"]; ok {
				_ = toolUse
			}
			if toolUse, ok := nestedMap(start, "start", "toolUse")["name"]; ok {
				_ = toolUse
			}
			if innerStart := nestedMap(start, "start", "toolUse"); len(innerStart) > 0 {
				if id := str(innerStart["toolUseId"]); id != "" && str(innerStart["name"]) != "" {
					return emit(core.ChatMessage{
						Role:    "assistant",
						Content: "",
						ToolCalls: []core.ToolCallDelta{{
							ID:   id,
							Type: "function",
							Function: &core.ToolCallFunction{
								Name:      str(innerStart["name"]),
								Arguments: "",
							},
						}},
					})
				}
			}
		}
		return nil
	})
	return core.PromptLog{}, err
}

// generateConverseInput 生成 Bedrock Converse API 请求体。
func (b *Bedrock) generateConverseInput(messages []core.ChatMessage, options core.CompletionOptions) map[string]any {
	var systemMessage string
	for _, m := range messages {
		if m.Role == "system" {
			systemMessage = util.StripImages(m.Content)
			break
		}
	}

	cacheSystemMessage := b.CacheBehavior != nil && b.CacheBehavior.CacheSystemMessage != nil && *b.CacheBehavior.CacheSystemMessage
	cacheConversation := b.CacheBehavior != nil && b.CacheBehavior.CacheConversation != nil && *b.CacheBehavior.CacheConversation
	promptCaching := b.CompletionOptions.PromptCaching != nil && *b.CompletionOptions.PromptCaching
	shouldCacheSystemMessage := (systemMessage != "" && cacheSystemMessage) || promptCaching
	enablePromptCaching := shouldCacheSystemMessage || cacheConversation || promptCaching

	if enablePromptCaching {
		b.mu.Lock()
		b.requestOptionsHead["x-amzn-bedrock-enablepromptcaching"] = "true"
		b.mu.Unlock()
	}

	supportsTools := (b.Capabilities != nil && b.Capabilities.Tools != nil && *b.Capabilities.Tools) || bedrockToolSupport(options.Model)
	availableTools := map[string]bool{}
	var toolConfig map[string]any
	if supportsTools && len(options.Tools) > 0 {
		tools := make([]any, 0, len(options.Tools)+1)
		for _, tool := range options.Tools {
			tools = append(tools, map[string]any{
				"toolSpec": map[string]any{
					"name":        tool.Function.Name,
					"description": tool.Function.Description,
					"inputSchema": map[string]any{"json": tool.Function.Parameters},
				},
			})
			availableTools[tool.Function.Name] = true
		}
		if promptCaching {
			tools = append(tools, map[string]any{"cachePoint": map[string]any{"type": "default"}})
		}
		toolConfig = map[string]any{"tools": tools}
	}

	convertedMessages, _ := b.convertMessages(messages, availableTools)

	var system any
	if systemMessage != "" {
		if shouldCacheSystemMessage {
			system = []any{
				map[string]any{"text": systemMessage},
				map[string]any{"cachePoint": map[string]any{"type": "default"}},
			}
		} else {
			system = []any{map[string]any{"text": systemMessage}}
		}
	}

	var stop []string
	for _, s := range options.Stop {
		if strings.TrimSpace(s) != "" && len(stop) < 4 {
			stop = append(stop, s)
		}
	}
	if options.Stop != nil && stop == nil {
		stop = []string{}
	}

	additional := map[string]any{}
	if options.Reasoning != nil && *options.Reasoning {
		budget := llm.ThinkingBudgetForEffort(options.ReasoningEffort)
		if options.ReasoningBudgetTokens != nil {
			budget = *options.ReasoningBudgetTokens
		}
		if budget < 1024 {
			budget = 1024
		}
		maxTokens := 4096
		if options.MaxTokens != nil {
			maxTokens = *options.MaxTokens
		}
		ceiling := maxTokens - 1024
		if ceiling < 1024 {
			ceiling = 1024
		}
		if budget > ceiling {
			budget = ceiling
		}
		additional["thinking"] = map[string]any{"type": "enabled", "budget_tokens": budget}
	}
	if strings.Contains(options.Model, "claude") {
		additional["anthropic_beta"] = []string{"fine-grained-tool-streaming-2025-05-14"}
	}

	input := map[string]any{
		"modelId":    options.Model,
		"messages":   convertedMessages,
		"toolConfig": nil,
		"inferenceConfig": func() map[string]any {
			cfg := map[string]any{}
			setPointer(cfg, "maxTokens", options.MaxTokens)
			setPointer(cfg, "temperature", options.Temperature)
			setPointer(cfg, "topP", options.TopP)
			if options.Stop != nil {
				cfg["stopSequences"] = stop
			}
			return cfg
		}(),
		"additionalModelRequestFields": additional,
	}
	if toolConfig != nil {
		input["toolConfig"] = toolConfig
	}
	if system != nil {
		input["system"] = system
	}
	return input
}

// convertMessages 把 TNT 消息转换为 Bedrock 的 message/contentBlock 结构。
func (b *Bedrock) convertMessages(messages []core.ChatMessage, availableTools map[string]bool) ([]map[string]any, error) {
	currentRole := "user"
	var currentBlocks []map[string]any
	var converted []map[string]any

	pushCurrentMessage := func() error {
		if len(currentBlocks) == 0 && len(converted) > 1 {
			return fmt.Errorf("Bedrock: no content in %s message before conversational turn change", currentRole)
		}
		if len(currentBlocks) > 0 {
			converted = append(converted, map[string]any{"role": currentRole, "content": currentBlocks})
		}
		currentBlocks = nil
		return nil
	}

	hasAddedToolCallIDs := map[string]bool{}
	for _, message := range messages {
		if message.Role == "system" {
			continue
		}
		if message.Role == "user" || message.Role == "tool" {
			if currentRole != "user" {
				if err := pushCurrentMessage(); err != nil {
					return nil, err
				}
				currentRole = "user"
			}
			if message.Role == "user" {
				trimmed := message.Content
				if s, ok := message.Content.(string); ok {
					trimmed = strings.TrimSpace(s)
				}
				if !isEmptyContent(trimmed) {
					currentBlocks = append(currentBlocks, b.convertMessageContentToBlocks(trimmed)...)
				}
			} else {
				trimmed := strings.TrimSpace(textOf(message.Content))
				if trimmed == "" {
					trimmed = "No tool output"
				}
				if hasAddedToolCallIDs[message.ToolCallID] {
					currentBlocks = append(currentBlocks, map[string]any{
						"toolResult": map[string]any{
							"toolUseId": message.ToolCallID,
							"content":   []any{map[string]any{"text": trimmed}},
						},
					})
				} else {
					currentBlocks = append(currentBlocks, map[string]any{
						"text": fmt.Sprintf("Tool call output for Tool Call ID %s:\n\n%s", message.ToolCallID, trimmed),
					})
				}
			}
		} else if message.Role == "assistant" || message.Role == "thinking" {
			if currentRole != "assistant" {
				if err := pushCurrentMessage(); err != nil {
					return nil, err
				}
				currentRole = "assistant"
			}
			if message.Role == "assistant" {
				trimmed := message.Content
				if s, ok := message.Content.(string); ok {
					trimmed = strings.TrimSpace(s)
				}
				if !isEmptyContent(trimmed) {
					currentBlocks = append(currentBlocks, b.convertMessageContentToBlocks(trimmed)...)
				}
				for _, toolCall := range message.ToolCalls {
					name := ""
					args := "{}"
					if toolCall.Function != nil {
						name = toolCall.Function.Name
						if toolCall.Function.Arguments != "" {
							args = toolCall.Function.Arguments
						}
					}
					if toolCall.ID != "" && name != "" {
						if availableTools[name] {
							currentBlocks = append(currentBlocks, map[string]any{
								"toolUse": map[string]any{
									"toolUseId": toolCall.ID,
									"name":      name,
									"input":     bedrockSafeParseToolCallArgs(toolCall),
								},
							})
							hasAddedToolCallIDs[toolCall.ID] = true
						} else {
							currentBlocks = append(currentBlocks, map[string]any{
								"text": fmt.Sprintf("Assistant tool call:\nTool name: %s\nTool Call ID: %s\nArguments: %s", name, toolCall.ID, args),
							})
						}
					} else {
						fmt.Printf("Bedrock: tool call missing id or name, skipping tool call: %s\n", string(encodeJSON(toolCall)))
					}
				}
			} else {
				if message.RedactedThinking != "" {
					currentBlocks = append(currentBlocks, map[string]any{
						"reasoningContent": map[string]any{
							"redactedContent": []byte(message.RedactedThinking),
						},
					})
				} else {
					currentBlocks = append(currentBlocks, map[string]any{
						"reasoningContent": map[string]any{
							"reasoningText": map[string]any{
								"text":      textOf(message.Content),
								"signature": message.Signature,
							},
						},
					})
				}
			}
		}
	}
	if len(currentBlocks) > 0 {
		if err := pushCurrentMessage(); err != nil {
			return nil, err
		}
	}

	cacheConversation := b.CacheBehavior != nil && b.CacheBehavior.CacheConversation != nil && *b.CacheBehavior.CacheConversation
	promptCaching := b.CompletionOptions.PromptCaching != nil && *b.CompletionOptions.PromptCaching
	if cacheConversation || promptCaching {
		addCachingToLastTwoUserMessages(converted)
	}
	return converted, nil
}

// addCachingToLastTwoUserMessages 给最后两条 user 消息的文本追加缓存 ID 并插入 cachePoint。
func addCachingToLastTwoUserMessages(converted []map[string]any) {
	numCached := 0
	for i := len(converted) - 1; i >= 0; i-- {
		message := converted[i]
		if str(message["role"]) != "user" {
			continue
		}
		blocks, _ := message["content"].([]map[string]any)
		for _, block := range blocks {
			if text, ok := block["text"].(string); ok && text != "" {
				block["text"] = text + utils.GetSecureID()
			}
		}
		blocks = append(blocks, map[string]any{"cachePoint": map[string]any{"type": "default"}})
		message["content"] = blocks
		numCached++
		if numCached == 2 {
			break
		}
	}
}

// convertMessageContentToBlocks 把文本/图片分片转为 Bedrock contentBlock。
func (b *Bedrock) convertMessageContentToBlocks(content any) []map[string]any {
	blocks := []map[string]any{}
	if text, ok := content.(string); ok {
		return append(blocks, map[string]any{"text": text})
	}
	for _, part := range messageContentParts(content) {
		switch part.Type {
		case "text":
			blocks = append(blocks, map[string]any{"text": part.Text})
		case "imageUrl":
			if part.ImageURL == nil {
				continue
			}
			mimeType, base64Data, ok := parseDataURLParts(part.ImageURL.URL)
			if !ok {
				fmt.Println("Bedrock: failed to process image part", part)
				continue
			}
			format := "jpeg"
			if pieces := strings.Split(mimeType, "/"); len(pieces) > 1 {
				format = strings.Split(pieces[1], ";")[0]
			}
			switch format {
			case "jpeg", "png", "webp", "gif":
				bytes, err := base64.StdEncoding.DecodeString(base64Data)
				if err != nil {
					fmt.Println("Bedrock: failed to process image part", part)
					continue
				}
				blocks = append(blocks, map[string]any{
					"image": map[string]any{
						"format": format,
						"source": map[string]any{"bytes": bytes},
					},
				})
			default:
				fmt.Printf("Bedrock: skipping unsupported image part format: %s\n", format)
			}
		}
	}
	return blocks
}

// parseDataURLParts 拆出 data URL 的 mimeType 与 base64 负载（与 TS parseDataUrl 一致，失败返回 false）。
func parseDataURLParts(dataURL string) (string, string, bool) {
	if !strings.HasPrefix(dataURL, "data:") {
		return "", "", false
	}
	comma := strings.Index(dataURL, ",")
	if comma < 0 {
		return "", "", false
	}
	meta := dataURL[len("data:"):comma]
	base64Data := dataURL[comma+1:]
	mimeType := strings.Split(meta, ";")[0]
	if mimeType == "" {
		return "", "", false
	}
	return mimeType, base64Data, true
}

// bedrockSafeParseToolCallArgs 解析工具调用参数，失败返回空对象。
func bedrockSafeParseToolCallArgs(toolCall core.ToolCallDelta) map[string]any {
	if toolCall.Function == nil {
		return map[string]any{}
	}
	raw := strings.TrimSpace(toolCall.Function.Arguments)
	if raw == "" {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return map[string]any{}
	}
	return out
}

// bedrockToolSupport 对应 toolSupport.ts 的 bedrock 分支。
func bedrockToolSupport(model string) bool {
	if strings.Contains(model, "claude-2") || strings.Contains(model, "claude-instant") {
		return false
	}
	lower := strings.ToLower(model)
	for _, part := range []string{"claude", "nova-lite", "nova-pro", "nova-micro", "nova-premier", "gpt-oss", "llama4", "llama-4", "deepseek"} {
		if strings.Contains(lower, part) {
			return true
		}
	}
	return false
}

// getModelConfig 按模型前缀返回 InvokeModel 的负载/提取规则。
func (b *Bedrock) getModelConfig() (bedrockModelConfig, error) {
	configs := map[string]bedrockModelConfig{
		"cohere": {
			formatPayload: func(text string) map[string]any {
				return map[string]any{
					"texts":      []string{text},
					"input_type": "search_document",
					"truncate":   "END",
				}
			},
			extractEmbedding: func(responseBody map[string]any) [][]float64 {
				return floatMatrix(responseBody["embeddings"])
			},
		},
		"amazon.titan-embed": {
			formatPayload: func(text string) map[string]any {
				return map[string]any{"inputText": text}
			},
			extractEmbedding: func(responseBody map[string]any) [][]float64 {
				if embedding, ok := responseBody["embedding"]; ok {
					return floatMatrix([]any{embedding})
				}
				return nil
			},
		},
	}
	for prefix, cfg := range configs {
		if strings.HasPrefix(b.Model, prefix) {
			return cfg, nil
		}
	}
	return bedrockModelConfig{}, fmt.Errorf("Unsupported model: %s", b.Model)
}

// floatMatrix 把 []any 的二维 float 转换出来。
func floatMatrix(value any) [][]float64 {
	items, ok := value.([]any)
	if !ok {
		if matrix, ok := value.([][]float64); ok {
			return matrix
		}
		return nil
	}
	out := make([][]float64, 0, len(items))
	for _, item := range items {
		row, _ := item.([]any)
		vec := make([]float64, len(row))
		for i, v := range row {
			vec[i] = number(v)
		}
		out = append(out, vec)
	}
	return out
}

func (b *Bedrock) embed(ctx context.Context, chunks []string) ([][]float64, error) {
	out := make([][]float64, 0, len(chunks))
	for _, chunk := range chunks {
		cfg, err := b.getModelConfig()
		if err != nil {
			return nil, err
		}
		payload := cfg.formatPayload(chunk)
		endpoint := bedrockEndpoint(b.APIBase, "/model/"+url.PathEscape(b.Model)+"/invoke")
		resp, err := b.doSignedRequest(ctx, "POST", endpoint, encodeJSON(payload), map[string]string{
			"Accept":       "*/*",
			"Content-Type": "application/json",
		})
		if err != nil {
			return nil, err
		}
		if !okResponse(resp) {
			text, _ := responseText(resp)
			return nil, fmt.Errorf("Bedrock invoke failed (%d): %s", resp.StatusCode, text)
		}
		data, err := responseText(resp)
		if err != nil {
			return nil, err
		}
		var responseBody map[string]any
		if err := json.Unmarshal([]byte(data), &responseBody); err != nil {
			fmt.Printf("Error parsing response body from:\n%s %v\n", data, err)
			continue
		}
		out = append(out, cfg.extractEmbedding(responseBody)...)
	}
	return out, nil
}

func (b *Bedrock) rerank(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	if query == "" || len(chunks) == 0 {
		return nil, errors.New("Query and chunks must not be empty")
	}
	documents := make([]string, len(chunks))
	for i, chunk := range chunks {
		documents[i] = chunk.Content
	}
	payload := map[string]any{
		"query":     query,
		"documents": documents,
		"top_n":     len(chunks),
	}
	if strings.HasPrefix(b.Model, "cohere.rerank") {
		payload["api_version"] = 2
	}
	endpoint := bedrockEndpoint(b.APIBase, "/model/"+url.PathEscape(b.Model)+"/invoke")
	resp, err := b.doSignedRequest(ctx, "POST", endpoint, encodeJSON(payload), map[string]string{
		"Accept":       "*/*",
		"Content-Type": "application/json",
	})
	if err != nil {
		return nil, fmt.Errorf("Error in BedrockReranker.rerank: %s", err.Error())
	}
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return nil, fmt.Errorf("Error in BedrockReranker.rerank: %s", text)
	}
	if resp.Body == nil {
		return nil, errors.New("Empty response received from Bedrock")
	}
	data, err := responseText(resp)
	if err != nil {
		return nil, fmt.Errorf("Error in BedrockReranker.rerank: %s", err.Error())
	}
	var responseBody map[string]any
	if err := json.Unmarshal([]byte(data), &responseBody); err != nil {
		return nil, fmt.Errorf("Error parsing JSON from Bedrock response body:\n%s, %v", data, err)
	}
	results, _ := responseBody["results"].([]any)
	items := make([]map[string]any, 0, len(results))
	for _, r := range results {
		if m, ok := r.(map[string]any); ok {
			items = append(items, m)
		}
	}
	// 按 index 还原原始顺序。
	for i := 1; i < len(items); i++ {
		for j := i; j > 0 && number(items[j-1]["index"]) > number(items[j]["index"]); j-- {
			items[j-1], items[j] = items[j], items[j-1]
		}
	}
	scores := make([]float64, len(items))
	for i, item := range items {
		scores[i] = number(item["relevance_score"])
	}
	return scores, nil
}

// doSignedRequest 发请求并附加 Bearer 或 SigV4 鉴权与配置的额外请求头。
func (b *Bedrock) doSignedRequest(ctx context.Context, method, endpoint string, body []byte, headers map[string]string) (*http.Response, error) {
	b.mu.Lock()
	extra := mergeHeaders(map[string]string{}, b.requestOptionsHead)
	b.mu.Unlock()
	reqHeaders := mergeHeaders(extra, headers)
	if b.APIKey != "" {
		reqHeaders["Authorization"] = "Bearer " + b.APIKey
		return b.doRaw(ctx, method, endpoint, body, reqHeaders)
	}
	creds, err := b.getCredentials(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range reqHeaders {
		req.Header.Set(k, v)
	}
	if err := signAWSRequest(req, body, b.Region, "bedrock", creds); err != nil {
		return nil, err
	}
	return b.httpDo(req)
}

// doRaw 用带 extra 头的请求直发（Bearer 模式）。
func (b *Bedrock) doRaw(ctx context.Context, method, endpoint string, body []byte, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	return b.httpDo(req)
}

// httpDo 执行请求（使用 BaseLLM.HTTPClient 便于测试注入）。
func (b *Bedrock) httpDo(req *http.Request) (*http.Response, error) {
	client := b.HTTPClient
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(req)
}

// awsCredentials 是 AWS 访问凭证。
type awsCredentials struct {
	AccessKeyID     string
	SecretAccessKey string
	SessionToken    string
}

// getCredentials 先取显式配置，其次读取 ~/.aws/credentials（可指定 profile），最后回退默认。
func (b *Bedrock) getCredentials(ctx context.Context) (awsCredentials, error) {
	if b.AccessKeyID != "" && b.SecretAccessKey != "" {
		return awsCredentials{AccessKeyID: b.AccessKeyID, SecretAccessKey: b.SecretAccessKey}, nil
	}
	profile := b.Profile
	if profile == "" {
		profile = "bedrock"
	}
	if creds, ok := loadAWSCredentials(ctx, profile); ok {
		return creds, nil
	}
	fmt.Printf("AWS profile with name %s not found in ~/.aws/credentials, using default profile\n", profile)
	if creds, ok := loadAWSCredentials(ctx, "default"); ok {
		return creds, nil
	}
	if creds, ok := loadAWSCredentials(ctx, ""); ok {
		return creds, nil
	}
	return awsCredentials{}, errors.New("unable to load AWS credentials")
}

// loadAWSCredentials 读取环境变量或 ~/.aws/credentials 的指定 profile。
func loadAWSCredentials(_ context.Context, profile string) (awsCredentials, bool) {
	if envKey := os.Getenv("AWS_ACCESS_KEY_ID"); envKey != "" {
		if profile == "" || profile == "default" || profile == "bedrock" {
			if secret := os.Getenv("AWS_SECRET_ACCESS_KEY"); secret != "" {
				return awsCredentials{AccessKeyID: envKey, SecretAccessKey: secret, SessionToken: os.Getenv("AWS_SESSION_TOKEN")}, true
			}
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return awsCredentials{}, false
	}
	data, err := os.ReadFile(filepath.Join(home, ".aws", "credentials"))
	if err != nil {
		return awsCredentials{}, false
	}
	var current string
	creds := awsCredentials{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			current = strings.TrimSuffix(strings.TrimPrefix(line, "["), "]")
			continue
		}
		if current != profile {
			continue
		}
		if idx := strings.Index(line, "="); idx > 0 {
			key := strings.TrimSpace(line[:idx])
			value := strings.TrimSpace(line[idx+1:])
			switch key {
			case "aws_access_key_id":
				creds.AccessKeyID = value
			case "aws_secret_access_key":
				creds.SecretAccessKey = value
			case "aws_session_token":
				creds.SessionToken = value
			}
		}
	}
	if creds.AccessKeyID != "" && creds.SecretAccessKey != "" {
		return creds, true
	}
	return awsCredentials{}, false
}

// signAWSRequest 按 SigV4 规范为请求签名。
func signAWSRequest(req *http.Request, body []byte, region, service string, creds awsCredentials) error {
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256Hex(body)
	host := req.URL.Host
	req.Header.Set("Host", host)
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)
	if creds.SessionToken != "" {
		req.Header.Set("X-Amz-Security-Token", creds.SessionToken)
	}

	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalHeaders := "host:" + host + "\n" +
		"x-amz-content-sha256:" + payloadHash + "\n" +
		"x-amz-date:" + amzDate + "\n"
	if creds.SessionToken != "" {
		canonicalHeaders += "x-amz-security-token:" + creds.SessionToken + "\n"
		signedHeaders = "host;x-amz-content-sha256;x-amz-date;x-amz-security-token"
	}
	query := req.URL.Query()
	canonicalQuery := canonicalQueryString(query)
	canonicalRequest := strings.Join([]string{
		req.Method,
		req.URL.EscapedPath(),
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")
	credentialScope := strings.Join([]string{dateStamp, region, service, "aws4_request"}, "/")
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")
	signingKey := hmacSHA256([]byte("AWS4"+creds.SecretAccessKey), dateStamp)
	signingKey = hmacSHA256(signingKey, region)
	signingKey = hmacSHA256(signingKey, service)
	signingKey = hmacSHA256(signingKey, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(signingKey, stringToSign))
	authorization := fmt.Sprintf("AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		creds.AccessKeyID, credentialScope, signedHeaders, signature)
	req.Header.Set("Authorization", authorization)
	return nil
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, data string) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(data))
	return mac.Sum(nil)
}

func sortStrings(values []string) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j-1] > values[j]; j-- {
			values[j-1], values[j] = values[j], values[j-1]
		}
	}
}

// canonicalQueryString 按 key 排序拼出规范化查询串。
func canonicalQueryString(values url.Values) string {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sortStrings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		for _, v := range values[k] {
			parts = append(parts, url.QueryEscape(k)+"="+url.QueryEscape(v))
		}
	}
	return strings.Join(parts, "&")
}

// streamEventStream 解析 AWS eventstream 二进制帧，把每帧负载 JSON 交给回调。
func streamEventStream(r io.Reader, emit func(map[string]any) error) error {
	data, err := io.ReadAll(r)
	if err != nil {
		return err
	}
	offset := 0
	for offset+16 <= len(data) {
		totalLen := int(binary.BigEndian.Uint32(data[offset : offset+4]))
		headersLen := int(binary.BigEndian.Uint32(data[offset+4 : offset+8]))
		if totalLen < 16 || offset+totalLen > len(data) || 12+headersLen+4 > totalLen {
			break
		}
		payloadStart := offset + 12 + headersLen
		payloadEnd := offset + totalLen - 4
		payload := data[payloadStart:payloadEnd]
		if len(payload) > 0 {
			var event map[string]any
			if err := json.Unmarshal(payload, &event); err == nil {
				if err := emit(event); err != nil {
					return err
				}
			}
		}
		offset += totalLen
	}
	return nil
}

// newAWSRequest 构造带请求头的 http.Request（供 BedrockImport 等复用）。
func newAWSRequest(ctx context.Context, method, endpoint string, body []byte, headers map[string]string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	req.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(body)), nil
	}
	return req, nil
}

// reqBodyBytes 取回请求体字节（签名用）。
func reqBodyBytes(req *http.Request) []byte {
	if req.GetBody == nil {
		return nil
	}
	rc, err := req.GetBody()
	if err != nil {
		return nil
	}
	defer rc.Close()
	data, _ := io.ReadAll(rc)
	return data
}

// doHTTP 用指定 client（nil 用默认）执行请求。
func doHTTP(req *http.Request, client *http.Client) (*http.Response, error) {
	if client == nil {
		client = http.DefaultClient
	}
	return client.Do(req)
}

// decodeBase64Bytes 解码 base64 字符串。
func decodeBase64Bytes(value string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(value)
}
