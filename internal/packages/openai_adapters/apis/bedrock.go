// Package apis 移植 openai-adapters 的各家 LLM 适配器与提示缓存策略。
//
// 本文件：AWS Bedrock 适配器——OpenAI 协议 ↔ ConverseStream / InvokeModel，
// 含缓存点摆放、事件流解析、SigV4 或 Bearer 鉴权，以及嵌入/重排。
// 来源：packages/openai-adapters/src/apis/Bedrock.ts
package apis

import (
	"bufio"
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
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// BedrockConfig 与 OpenAIConfig 一致；env 可带 region / accessKeyId / secretAccessKey / profile。
type BedrockConfig = LlmConfig

// BedrockApi 实现 BaseLlmApi，直连 Bedrock Runtime。
type BedrockApi struct {
	Config LlmConfig
	// EventSource 供测试注入 ConverseStream 事件流；nil 时走真实 AWS 调用。
	EventSource func(ctx context.Context, requestBody map[string]any) (<-chan map[string]any, <-chan error, error)
}

// NewBedrockApi 构造 Bedrock 适配器；只给了半套 IAM 密钥时报错。
func NewBedrockApi(config BedrockConfig) (*BedrockApi, error) {
	accessKey := config.Env["accessKeyId"]
	secretKey := config.Env["secretAccessKey"]
	if accessKey != "" || secretKey != "" {
		if accessKey == "" {
			return nil, errors.New("accessKeyId is required for Bedrock API. Only found secretAccessKey")
		}
		if secretKey == "" {
			return nil, errors.New("secretAccessKey is required for Bedrock API. Only found accessKeyId")
		}
	}
	return &BedrockApi{Config: config}, nil
}

var (
	bedrockCachePointPattern   = regexp.MustCompile(`(?i)claude|nova`)
	bedrockClaudeVersionRegexp = regexp.MustCompile(`(?i)claude-(?:opus|sonnet|haiku)-(\d+)(?:-(\d+))?`)
)

// supportsCachePoints Bedrock 的 Claude 与 Nova 模型支持 cachePoint。
func supportsCachePoints(modelID string) bool {
	return bedrockCachePointPattern.MatchString(modelID)
}

// supportsExtendedTTL 仅 4.5 代及以后 Claude 接受 1 小时 TTL。
func supportsExtendedTTL(modelID string) bool {
	match := bedrockClaudeVersionRegexp.FindStringSubmatch(modelID)
	if match == nil {
		return false
	}
	major, _ := strconv.Atoi(match[1])
	minor := 0
	if match[2] != "" {
		minor, _ = strconv.Atoi(match[2])
	}
	return major > 4 || (major == 4 && minor >= 5)
}

// addCachePoints 在 system 头部、工具列表与最新轮末尾放缓存点（三者共享预算）。
func addCachePoints(body map[string]any, modelID string) {
	if !supportsCachePoints(modelID) {
		return
	}
	policy := ResolveCachePolicy("bedrock", modelID, "", CachePolicyOptions{})
	if policy.Mode != CacheModeExplicit || policy.Retention == CacheRetentionNone {
		return
	}
	ttl := "5m"
	if policy.TtlMs >= 60*60*1000 && supportsExtendedTTL(modelID) {
		ttl = "1h"
	}
	point := func() map[string]any {
		return map[string]any{"cachePoint": map[string]any{"type": "default", "ttl": ttl}}
	}
	remaining := policy.MaxBreakpoints

	if remaining > 0 {
		if system, ok := body["system"].([]any); ok {
			body["system"] = append(system, point())
			remaining--
		}
	}
	if remaining > 0 {
		if toolConfig, ok := body["toolConfig"].(map[string]any); ok {
			if tools, ok := toolConfig["tools"].([]any); ok {
				toolConfig["tools"] = append(tools, point())
				remaining--
			}
		}
	}
	if remaining > 0 {
		if messages, ok := body["messages"].([]any); ok && len(messages) > 0 {
			if newest, ok := messages[len(messages)-1].(map[string]any); ok {
				if content, ok := newest["content"].([]any); ok && len(content) > 0 {
					newest["content"] = append(content, point())
				}
			}
		}
	}
}

// parseBedrockDataURL 拆出 mimeType 与 base64 数据。
func parseBedrockDataURL(dataURL string) (string, string, bool) {
	parts := strings.SplitN(dataURL, ",", 2)
	if len(parts) < 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// oaiPartToBedrockPart 把 OpenAI 内容片段转成 Bedrock 内容块。
func oaiPartToBedrockPart(part map[string]any) (map[string]any, error) {
	switch part["type"] {
	case "refusal":
		text, _ := part["refusal"].(string)
		return map[string]any{"text": text}, nil
	case "text":
		text, _ := part["text"].(string)
		return map[string]any{"text": text}, nil
	case "input_audio":
		return nil, errors.New("Unsupported part type: input_audio")
	default:
		imageURL, _ := part["image_url"].(map[string]any)
		rawURL, _ := imageURL["url"].(string)
		mimeType, base64Data, ok := parseBedrockDataURL(rawURL)
		if !ok {
			anthropicWarn("Bedrock: failed to process image part - invalid URL")
			return map[string]any{"text": "[Failed to process image]"}, nil
		}
		format := "jpeg"
		if slash := strings.Index(mimeType, "/"); slash >= 0 {
			format = mimeType[slash+1:]
			if semi := strings.Index(format, ";"); semi >= 0 {
				format = format[:semi]
			}
		}
		if format == "" {
			format = "jpeg"
		}
		switch format {
		case "jpeg", "png", "webp", "gif":
			bytes, err := decodeStdBase64(base64Data)
			if err != nil {
				return map[string]any{"text": "[Failed to process image]"}, nil
			}
			return map[string]any{
				"image": map[string]any{
					"format": format,
					"source": map[string]any{"bytes": bytes},
				},
			}, nil
		default:
			anthropicWarn(fmt.Sprintf("Bedrock: skipping unsupported image part format: %s", format))
			return map[string]any{"text": "[Unsupported image format]"}, nil
		}
	}
}

// convertMessages 把 OpenAI 消息转成 Bedrock 的 role/content 序列。
func (a *BedrockApi) convertMessages(oaiMessages []ChatCompletionMessageParam, availableTools map[string]bool) ([]any, error) {
	currentRole := "user"
	var currentBlocks []any
	converted := []any{}
	hasAddedToolCallIDs := map[string]bool{}

	pushCurrentMessage := func() {
		if len(currentBlocks) > 0 {
			converted = append(converted, map[string]any{
				"role":    currentRole,
				"content": currentBlocks,
			})
			currentBlocks = nil
		}
	}

	for _, message := range oaiMessages {
		if message.Role == "system" {
			continue
		}
		switch message.Role {
		case "user", "tool":
			if currentRole != "user" {
				pushCurrentMessage()
				currentRole = "user"
			}
			if message.Role == "user" {
				switch content := message.Content.(type) {
				case nil:
				case string:
					if content != "" {
						currentBlocks = append(currentBlocks, map[string]any{"text": content})
					}
				case []any:
					for _, raw := range content {
						part, ok := raw.(map[string]any)
						if !ok {
							continue
						}
						block, err := oaiPartToBedrockPart(part)
						if err != nil {
							return nil, err
						}
						currentBlocks = append(currentBlocks, block)
					}
				}
			} else {
				trimmedContent := ""
				switch content := message.Content.(type) {
				case string:
					trimmedContent = strings.TrimSpace(content)
				case []any:
					var parts []string
					for _, raw := range content {
						if part, ok := raw.(map[string]any); ok {
							if text, ok := part["text"].(string); ok {
								parts = append(parts, text)
							}
						}
					}
					trimmedContent = strings.TrimSpace(strings.Join(parts, "\n"))
				}
				if hasAddedToolCallIDs[message.ToolCallID] {
					currentBlocks = append(currentBlocks, map[string]any{
						"toolResult": map[string]any{
							"toolUseId": message.ToolCallID,
							"content": []any{map[string]any{
								"text": bedrockOrDefault(trimmedContent, "No tool output"),
							}},
						},
					})
				} else {
					currentBlocks = append(currentBlocks, map[string]any{
						"text": fmt.Sprintf("Tool call output for Tool Call ID %s:\n\n%s",
							message.ToolCallID, bedrockOrDefault(trimmedContent, "No tool output")),
					})
				}
			}
		case "assistant":
			if currentRole != "assistant" {
				pushCurrentMessage()
				currentRole = "assistant"
			}
			switch content := message.Content.(type) {
			case string:
				if trimmed := strings.TrimSpace(content); trimmed != "" {
					currentBlocks = append(currentBlocks, map[string]any{"text": trimmed})
				}
			case []any:
				for _, raw := range content {
					part, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					var text string
					if part["type"] == "text" {
						text, _ = part["text"].(string)
					} else {
						text, _ = part["refusal"].(string)
					}
					if trimmed := strings.TrimSpace(text); trimmed != "" {
						currentBlocks = append(currentBlocks, map[string]any{"text": trimmed})
					}
				}
			}
			for _, toolCall := range message.ToolCalls {
				if toolCall.Type != "function" {
					anthropicWarn(fmt.Sprintf("Unsupported tool call type in Bedrock: %s", toolCall.Type))
					continue
				}
				if toolCall.ID == "" || toolCall.Function.Name == "" {
					continue
				}
				if availableTools[toolCall.Function.Name] {
					currentBlocks = append(currentBlocks, map[string]any{
						"toolUse": map[string]any{
							"toolUseId": toolCall.ID,
							"name":      toolCall.Function.Name,
							"input": safeParseArgs(toolCall.Function.Arguments,
								toolCall.Function.Name+" "+toolCall.ID),
						},
					})
					hasAddedToolCallIDs[toolCall.ID] = true
				} else {
					arguments := toolCall.Function.Arguments
					if arguments == "" {
						arguments = "{}"
					}
					currentBlocks = append(currentBlocks, map[string]any{
						"text": fmt.Sprintf("Assistant tool call:\nTool name: %s\nTool Call ID: %s\nArguments: %s",
							toolCall.Function.Name, toolCall.ID, arguments),
					})
				}
			}
		}
	}
	pushCurrentMessage()
	return converted, nil
}

func bedrockOrDefault(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}

// convertBody 把 OpenAI 请求转成 Bedrock ConverseStream 输入。
func (a *BedrockApi) convertBody(oaiBody ChatCompletionCreateParams) (map[string]any, error) {
	systemMessage := ""
	for _, msg := range oaiBody.Messages {
		if msg.Role == "system" {
			switch content := msg.Content.(type) {
			case string:
				systemMessage = content
			case []any:
				var parts []string
				for _, raw := range content {
					part, ok := raw.(map[string]any)
					if !ok {
						continue
					}
					if part["type"] == "text" {
						text, _ := part["text"].(string)
						parts = append(parts, text)
					} else {
						parts = append(parts, "[Non-text content]")
					}
				}
				systemMessage = strings.Join(parts, " ")
			}
			break
		}
	}

	availableTools := map[string]bool{}
	var toolConfig map[string]any
	if len(oaiBody.Tools) > 0 {
		tools := make([]any, 0, len(oaiBody.Tools))
		for _, tool := range oaiBody.Tools {
			if tool.Type != "function" {
				return nil, fmt.Errorf("Unsupported tool type in Bedrock: %s", tool.Type)
			}
			tools = append(tools, map[string]any{
				"toolSpec": map[string]any{
					"name":        tool.Function.Name,
					"description": tool.Function.Description,
					"inputSchema": map[string]any{"json": tool.Function.Parameters},
				},
			})
			availableTools[tool.Function.Name] = true
		}
		toolConfig = map[string]any{"tools": tools}
	}

	convertedMessages, err := a.convertMessages(oaiBody.Messages, availableTools)
	if err != nil {
		return nil, err
	}

	inference := map[string]any{}
	if oaiBody.Temperature != nil {
		inference["temperature"] = *oaiBody.Temperature
	}
	if oaiBody.TopP != nil {
		inference["topP"] = *oaiBody.TopP
	}
	if oaiBody.MaxTokens != nil {
		inference["maxTokens"] = *oaiBody.MaxTokens
	}
	switch stop := oaiBody.Stop.(type) {
	case []any:
		var stops []string
		for _, item := range stop {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				stops = append(stops, s)
				if len(stops) >= 4 {
					break
				}
			}
		}
		if len(stops) > 0 {
			inference["stopSequences"] = stops
		}
	case []string:
		stops := []string{}
		for _, s := range stop {
			if strings.TrimSpace(s) != "" {
				stops = append(stops, s)
				if len(stops) >= 4 {
					break
				}
			}
		}
		if len(stops) > 0 {
			inference["stopSequences"] = stops
		}
	case string:
		if strings.TrimSpace(stop) != "" {
			inference["stopSequences"] = []string{stop}
		}
	}

	body := map[string]any{
		"modelId":         oaiBody.Model,
		"messages":        convertedMessages,
		"inferenceConfig": inference,
	}
	if systemMessage != "" {
		body["system"] = []any{map[string]any{"text": systemMessage}}
	}
	if toolConfig != nil {
		body["toolConfig"] = toolConfig
	}
	addCachePoints(body, oaiBody.Model)
	return body, nil
}

func bedrockRegion(config LlmConfig) string {
	if region := config.Env["region"]; region != "" {
		return region
	}
	if region := os.Getenv("AWS_REGION"); region != "" {
		return region
	}
	if region := os.Getenv("AWS_DEFAULT_REGION"); region != "" {
		return region
	}
	return "us-east-1"
}

func decodeStdBase64(data string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(data)
}

// bedrockRequest 对 Bedrock Runtime 发请求，按 apiKey 选 Bearer 或 SigV4。
func (a *BedrockApi) bedrockRequest(ctx context.Context, path string, payload any, accept string) (*http.Response, error) {
	region := bedrockRegion(a.Config)
	var bodyBytes []byte
	if payload != nil {
		encoded, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		bodyBytes = encoded
	}
	endpoint := fmt.Sprintf("https://bedrock-runtime.%s.amazonaws.com%s", region, path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", accept)

	if a.Config.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+a.Config.APIKey)
	} else {
		accessKey := a.Config.Env["accessKeyId"]
		secretKey := a.Config.Env["secretAccessKey"]
		if accessKey == "" || secretKey == "" {
			accessKey = os.Getenv("AWS_ACCESS_KEY_ID")
			secretKey = os.Getenv("AWS_SECRET_ACCESS_KEY")
		}
		if accessKey == "" || secretKey == "" {
			// shortcut: 不支持 ~/.aws/credentials 与 profile 链，仅环境变量与显式配置；需要时接 credentials 文件解析。
			return nil, errors.New("Bedrock credentials not found: provide apiKey, env.accessKeyId/secretAccessKey, or AWS_ACCESS_KEY_ID/AWS_SECRET_ACCESS_KEY")
		}
		signBedrockRequest(req, bodyBytes, "bedrock", region, accessKey, secretKey, time.Now().UTC())
	}
	client, err := httpClientFor(a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	return client.Do(req)
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

// signBedrockRequest 做 AWS SigV4 签名（host / x-amz-date / x-amz-content-sha256）。
func signBedrockRequest(req *http.Request, body []byte, service, region, accessKey, secretKey string, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	payloadHash := sha256.Sum256(body)
	payloadHex := hex.EncodeToString(payloadHash[:])
	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHex)

	host := req.URL.Host
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", host, payloadHex, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"
	canonicalRequest := strings.Join([]string{
		req.Method,
		req.URL.EscapedPath(),
		req.URL.RawQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHex,
	}, "\n")
	canonicalHash := sha256.Sum256([]byte(canonicalRequest))
	scope := fmt.Sprintf("%s/%s/%s/aws4_request", dateStamp, region, service)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		scope,
		hex.EncodeToString(canonicalHash[:]),
	}, "\n")

	signingKey := hmacSHA256([]byte("AWS4"+secretKey), []byte(dateStamp))
	signingKey = hmacSHA256(signingKey, []byte(region))
	signingKey = hmacSHA256(signingKey, []byte(service))
	signingKey = hmacSHA256(signingKey, []byte("aws4_request"))
	signature := hex.EncodeToString(hmacSHA256(signingKey, []byte(stringToSign)))
	req.Header.Set("Authorization", fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		accessKey, scope, signedHeaders, signature))
}

// decodeEventStream 读取 AWS event-stream 帧并解析为事件 JSON；遇异常帧返回错误。
func decodeEventStream(ctx context.Context, body io.Reader) (<-chan map[string]any, <-chan error) {
	events := make(chan map[string]any)
	errCh := make(chan error, 1)
	go func() {
		defer close(events)
		var sendErr error
		defer func() { errCh <- sendErr }()
		reader := bufio.NewReader(body)
		for {
			prelude := make([]byte, 12)
			if _, err := io.ReadFull(reader, prelude); err != nil {
				if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
					return
				}
				sendErr = err
				return
			}
			totalLen := int(binary.BigEndian.Uint32(prelude[0:4]))
			headersLen := int(binary.BigEndian.Uint32(prelude[4:8]))
			if totalLen < 16+headersLen {
				sendErr = fmt.Errorf("malformed event stream frame")
				return
			}
			frame := make([]byte, totalLen-12)
			if _, err := io.ReadFull(reader, frame); err != nil {
				sendErr = err
				return
			}
			headers := frame[:headersLen]
			payload := frame[headersLen : len(frame)-4]
			messageType, exceptionType := parseEventHeaders(headers)
			if messageType == "exception" || messageType == "error" {
				sendErr = fmt.Errorf("Bedrock stream error (%s): %s", exceptionType, string(payload))
				return
			}
			if len(payload) == 0 {
				continue
			}
			var event map[string]any
			if err := json.Unmarshal(payload, &event); err != nil {
				sendErr = fmt.Errorf("Error processing Bedrock stream: %w", err)
				return
			}
			select {
			case events <- event:
			case <-ctx.Done():
				sendErr = ctx.Err()
				return
			}
		}
	}()
	return events, errCh
}

// parseEventHeaders 解析帧头，只关心 :message-type 与 :exception-type。
func parseEventHeaders(headers []byte) (string, string) {
	messageType := ""
	exceptionType := ""
	i := 0
	for i < len(headers) {
		nameLen := int(headers[i])
		i++
		if i+nameLen+1 > len(headers) {
			break
		}
		name := string(headers[i : i+nameLen])
		i += nameLen
		valueType := headers[i]
		i++
		switch valueType {
		case 0, 1: // bool true / false
		case 2, 3: // byte
			i++
		case 4, 5, 8: // int16 / int32 / int64
			sizes := map[byte]int{4: 2, 5: 4, 8: 8}
			i += sizes[valueType]
		case 6, 7: // byte buffer / string (16-bit length)
			if i+2 > len(headers) {
				return messageType, exceptionType
			}
			length := int(binary.BigEndian.Uint16(headers[i : i+2]))
			i += 2
			if i+length > len(headers) {
				return messageType, exceptionType
			}
			value := string(headers[i : i+length])
			i += length
			if name == ":message-type" {
				messageType = value
			}
			if name == ":exception-type" {
				exceptionType = value
			}
		case 9: // uuid (16 bytes)
			i += 16
		default:
			return messageType, exceptionType
		}
	}
	return messageType, exceptionType
}

// bedrockStream 发起 ConverseStream 并返回事件流。
func (a *BedrockApi) bedrockStream(ctx context.Context, requestBody map[string]any, modelID string) (<-chan map[string]any, <-chan error, error) {
	if a.EventSource != nil {
		return a.EventSource(ctx, requestBody)
	}
	path := "/model/" + url.PathEscape(modelID) + "/converse-stream"
	resp, err := a.bedrockRequest(ctx, path, requestBody, "application/vnd.amazon.eventstream")
	if err != nil {
		return nil, nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		return nil, nil, fmt.Errorf("Bedrock stream error (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	events, errCh := decodeEventStream(ctx, resp.Body)
	wrappedErr := make(chan error, 1)
	go func() {
		err := <-errCh
		resp.Body.Close()
		wrappedErr <- err
	}()
	return events, wrappedErr, nil
}

// ChatCompletionNonStream 非流式对话补全：聚合流式块（含末尾 usage）。
func (a *BedrockApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	streamBody := body
	streamBody.Stream = true
	stream := a.ChatCompletionStream(ctx, streamBody)
	completion := ""
	finishReason := "stop"
	var usage *CompletionUsage
	for chunk := range stream.Ch {
		if len(chunk.Choices) > 0 {
			if chunk.Choices[0].Delta.Content != nil {
				completion += *chunk.Choices[0].Delta.Content
			}
			if chunk.Choices[0].FinishReason != nil {
				finishReason = *chunk.Choices[0].FinishReason
			}
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}
	if stream.Err != nil {
		if err := <-stream.Err; err != nil {
			return nil, err
		}
	}
	content := completion
	return &ChatCompletion{
		ID:      uuid.NewString(),
		Object:  "chat.completion",
		Model:   body.Model,
		Created: time.Now().UnixMilli(),
		Choices: []ChatCompletionChoice{{
			Index:        0,
			FinishReason: stringPtr(finishReason),
			Message: ChatCompletionMessage{
				Role:    "assistant",
				Content: &content,
			},
		}},
		Usage: usage,
	}, nil
}

// ChatCompletionStream 流式对话补全。
func (a *BedrockApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	requestBody, err := a.convertBody(body)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	events, errCh, err := a.bedrockStream(ctx, requestBody, body.Model)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}

	out := make(chan ChatCompletionChunk)
	outErr := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		emit := func(chunk ChatCompletionChunk) bool {
			select {
			case out <- chunk:
				return true
			case <-ctx.Done():
				sendErr = ctx.Err()
				return false
			}
		}

		stopReason := ""
		sawToolUse := false
		finishYielded := false
		finishChunk := func() ChatCompletionChunk {
			finishReason := FinishReasonFromProvider(stopReason, sawToolUse)
			if finishReason == nil {
				if sawToolUse {
					finishReason = stringPtr("tool_calls")
				} else {
					finishReason = stringPtr("stop")
				}
			}
			return ChatChunk(ChatChunkOptions{Content: nil, Model: body.Model, FinishReason: finishReason})
		}

		for event := range events {
			if messageStop, ok := event["messageStop"].(map[string]any); ok {
				if reason, ok := messageStop["stopReason"].(string); ok && reason != "" {
					stopReason = reason
				}
			}
			// 计数在最后一条 metadata 事件里；finish 必须在 usage 之前，保证 usage 是最后一块。
			if metadata, ok := event["metadata"].(map[string]any); ok {
				if counts, ok := metadata["usage"].(map[string]any); ok {
					promptTokens := int(anthropicPositive(counts["inputTokens"]))
					completionTokens := int(anthropicPositive(counts["outputTokens"]))
					totalTokens := int(anthropicPositive(counts["totalTokens"]))
					if totalTokens == 0 {
						totalTokens = promptTokens + completionTokens
					}
					if !finishYielded {
						finishYielded = true
						if !emit(finishChunk()) {
							break
						}
					}
					if !emit(UsageChatChunk(UsageChatChunkOptions{
						Model: body.Model,
						Usage: &CompletionUsage{
							PromptTokens:     promptTokens,
							CompletionTokens: completionTokens,
							TotalTokens:      totalTokens,
						},
					})) {
						break
					}
					continue
				}
			}

			if blockDelta, ok := event["contentBlockDelta"].(map[string]any); ok {
				if delta, ok := blockDelta["delta"].(map[string]any); ok {
					if text, ok := delta["text"].(string); ok && text != "" {
						if !emit(ChatChunk(ChatChunkOptions{Content: &text, Model: body.Model})) {
							break
						}
						continue
					}
					if reasoning, ok := delta["reasoningContent"].(map[string]any); ok {
						if _, ok := reasoning["text"].(string); ok {
							continue
						}
					}
					if toolUse, ok := delta["toolUse"].(map[string]any); ok {
						sawToolUse = true
						index := 0
						id, _ := toolUse["toolUseId"].(string)
						name, _ := toolUse["name"].(string)
						arguments := ""
						if input, ok := toolUse["input"].(string); ok {
							arguments = input
						}
						if !emit(chunkFromDelta(body.Model, ChatCompletionDelta{
							ToolCalls: []ChatCompletionMessageToolCall{{
								ID:       id,
								Type:     "function",
								Index:    &index,
								Function: ToolCallFunction{Name: name, Arguments: arguments},
							}},
						})) {
							break
						}
						continue
					}
				}
			}

			if blockStart, ok := event["contentBlockStart"].(map[string]any); ok {
				if start, ok := blockStart["start"].(map[string]any); ok {
					if toolUse, ok := start["toolUse"].(map[string]any); ok {
						sawToolUse = true
						index := 0
						id, _ := toolUse["toolUseId"].(string)
						name, _ := toolUse["name"].(string)
						if !emit(chunkFromDelta(body.Model, ChatCompletionDelta{
							ToolCalls: []ChatCompletionMessageToolCall{{
								ID:       id,
								Type:     "function",
								Index:    &index,
								Function: ToolCallFunction{Name: name},
							}},
						})) {
							break
						}
					}
				}
			}
		}
		if err := <-errCh; err != nil && sendErr == nil {
			sendErr = wrapBedrockStreamError(err)
		}
		if sendErr == nil && !finishYielded {
			emit(finishChunk())
		}
		outErr <- sendErr
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: outErr}
}

func wrapBedrockStreamError(err error) error {
	message := err.Error()
	if strings.HasPrefix(message, "Error processing Bedrock stream") || strings.HasPrefix(message, "Bedrock stream error") {
		return err
	}
	return fmt.Errorf("Error processing Bedrock stream: %s", message)
}

// CompletionNonStream 不支持补全接口。
func (a *BedrockApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errors.New("Bedrock does not support completions API")
}

// CompletionStream 不支持补全接口。
func (a *BedrockApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	return errorStream[Completion](errors.New("Bedrock does not support completions API"))
}

// FimStream 不支持 FIM。
func (a *BedrockApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errors.New("Bedrock does not support FIM directly"))
}

// invokeModel 调 InvokeModel 并解析 JSON 响应体。
func (a *BedrockApi) invokeModel(ctx context.Context, model string, jsonBody map[string]any) (map[string]any, error) {
	path := "/model/" + url.PathEscape(model) + "/invoke"
	resp, err := a.bedrockRequest(ctx, path, jsonBody, "*/*")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Bedrock invoke error (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// getEmbedTexts 归一化嵌入输入为文本数组。
func (a *BedrockApi) getEmbedTexts(body EmbeddingCreateParams) ([]string, error) {
	texts := []string{}
	switch input := body.Input.(type) {
	case string:
		texts = append(texts, input)
	case []any:
		if len(input) > 0 {
			switch first := input[0].(type) {
			case []any:
				return nil, errors.New("Unsupported embeddings type received: number[][]")
			case string:
				for _, item := range input {
					texts = append(texts, item.(string))
				}
			default:
				if _, isString := first.(string); !isString {
					if _, isFloat := first.(float64); isFloat {
						return nil, errors.New("Unsupported embeddings type received: number[]")
					}
				}
			}
		}
	case []string:
		texts = append(texts, input...)
	}
	return texts, nil
}

// Embed 通过 InvokeModel 调 Cohere 或 Titan 嵌入。
func (a *BedrockApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	texts, err := a.getEmbedTexts(body)
	if err != nil {
		return nil, err
	}
	var embeddings [][]float64
	switch {
	case strings.HasPrefix(body.Model, "cohere"):
		output, err := a.invokeModel(ctx, body.Model, map[string]any{
			"texts":      texts,
			"input_type": "search_document",
			"truncate":   "END",
		})
		if err != nil {
			return nil, err
		}
		embedding, _ := output["embedding"].([]any)
		embeddings = [][]float64{toFloatSlice(embedding)}
	case strings.HasPrefix(body.Model, "amazon.titan-embed"):
		embeddings = make([][]float64, len(texts))
		for i, text := range texts {
			output, err := a.invokeModel(ctx, body.Model, map[string]any{"inputText": text})
			if err != nil {
				return nil, err
			}
			items, _ := output["embeddings"].([]any)
			embeddings[i] = toFloatSlice(items)
		}
	default:
		return nil, fmt.Errorf("Unsupported model: %s", body.Model)
	}
	return &CreateEmbeddingResponse{
		Object: "list",
		Model:  body.Model,
		Data:   embeddingItems(embeddings),
		Usage:  EmbeddingUsage{PromptTokens: 0, TotalTokens: 0},
	}, nil
}

func toFloatSlice(items []any) []float64 {
	out := make([]float64, len(items))
	for i, item := range items {
		if v, ok := item.(float64); ok {
			out[i] = v
		}
	}
	return out
}

func embeddingItems(vectors [][]float64) []EmbeddingItem {
	out := make([]EmbeddingItem, len(vectors))
	for i, vector := range vectors {
		out[i] = EmbeddingItem{Index: i, Embedding: vector, Object: "embedding"}
	}
	return out
}

// Rerank 通过 InvokeModel 调 Cohere Rerank 或 Bedrock 重排模型。
func (a *BedrockApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	if body.Query == "" || len(body.Documents) == 0 {
		return nil, errors.New("Query and chunks must not be empty")
	}
	topN := len(body.Documents)
	if body.TopK != nil {
		topN = *body.TopK
	}
	payload := map[string]any{
		"query":     body.Query,
		"documents": body.Documents,
		"top_n":     topN,
	}
	if strings.HasPrefix(body.Model, "cohere.rerank") {
		payload["api_version"] = 2
	}
	responseBody, err := a.invokeModel(ctx, body.Model, payload)
	if err != nil {
		return nil, fmt.Errorf("Error in BedrockReranker.rerank: %s", err.Error())
	}
	results, _ := responseBody["results"].([]any)
	items := make([]map[string]any, 0, len(results))
	for _, raw := range results {
		if m, ok := raw.(map[string]any); ok {
			items = append(items, m)
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		return anthropicPositive(items[i]["index"]) < anthropicPositive(items[j]["index"])
	})
	data := make([]CreateRerankItem, 0, len(items))
	for i, item := range items {
		score, _ := item["relevance_score"].(float64)
		data = append(data, CreateRerankItem{Index: i, RelevanceScore: score})
	}
	return &CreateRerankResponse{
		Object: "list",
		Data:   data,
		Model:  body.Model,
		Usage:  RerankUsage{TotalTokens: 0},
	}, nil
}

// List 未实现。
func (a *BedrockApi) List(ctx context.Context) ([]Model, error) {
	return nil, errors.New("Method not implemented.")
}
