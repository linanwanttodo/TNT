// 文件用途：Google Gemini provider（generateContent 流式聊天、bison 旧端点、批量嵌入）。
// 来源：core/llm/llms/Gemini.ts
package llms

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
	adapterutil "github.com/linanwanttodo/TNT/internal/packages/openai_adapters/util"
)

var geminiDataURLRE = regexp.MustCompile(`(?s)^data:([^;,]+)?(;base64)?,(.*)$`)

var geminiExtensionMime = map[string]string{
	"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "webp": "image/webp",
	"gif": "image/gif", "pdf": "application/pdf", "mp3": "audio/mpeg", "wav": "audio/wav",
	"mp4": "video/mp4",
}

// Gemini 是 Gemini provider。
type Gemini struct {
	llm.BaseLLM
}

// NewGemini 构造 Gemini provider。
func NewGemini(options llm.LLMOptions) *Gemini {
	if options.Model == "" {
		options.Model = "gemini-2.5-flash"
	}
	if options.APIBase == "" {
		options.APIBase = "https://generativelanguage.googleapis.com/v1beta/"
	}
	if options.MaxStopWords == 0 {
		options.MaxStopWords = 5
	}
	if options.MaxEmbeddingBatchSize == 0 {
		options.MaxEmbeddingBatchSize = 100
	}
	g := &Gemini{BaseLLM: llm.NewBaseLLM("gemini", options)}
	g.StreamChatHook = g.streamChat
	g.StreamCompleteHook = g.streamComplete
	g.EmbedHook = g.embed
	return g
}

// ConvertArgs 把补全参数转换成 Gemini 的 generationConfig（公开以便 VertexAI 复用）。
func (g *Gemini) ConvertArgs(options core.CompletionOptions) adapterutil.GeminiGenerationConfig {
	config := adapterutil.GeminiGenerationConfig{}

	if options.TopK != nil {
		config.TopK = options.TopK
	}
	if options.TopP != nil {
		config.TopP = options.TopP
	}
	if options.Temperature != nil {
		config.Temperature = options.Temperature
	}
	if options.MaxTokens != nil {
		config.MaxOutputTokens = options.MaxTokens
	}
	if len(options.Stop) > 0 {
		filtered := make([]string, 0, len(options.Stop))
		for _, s := range options.Stop {
			if strings.TrimSpace(s) != "" {
				filtered = append(filtered, s)
			}
		}
		maxStop := g.MaxStopWords
		if maxStop == 0 {
			maxStop = 5
		}
		if len(filtered) > maxStop {
			filtered = filtered[:maxStop]
		}
		config.StopSequences = filtered
	}

	modelName := options.Model
	if modelName == "" {
		modelName = g.Model
	}
	includeThoughts := true
	if options.ReasoningEffort != "" || (options.ReasoningBudgetTokens != nil && *options.ReasoningBudgetTokens != 0) {
		if regexp.MustCompile(`gemini-3`).MatchString(modelName) {
			levelMap := map[string]string{
				"minimal": "MINIMAL", "low": "LOW", "medium": "MEDIUM",
				"high": "HIGH", "xhigh": "HIGH", "max": "HIGH",
			}
			config.ThinkingConfig = &adapterutil.GeminiThinkingConfig{
				ThinkingLevel:   levelMap[options.ReasoningEffort],
				IncludeThoughts: &includeThoughts,
			}
		} else {
			budgetMap := map[string]int{
				"minimal": 512, "low": 2048, "medium": 8192,
				"high": 16384, "xhigh": 24576, "max": 32768,
			}
			capValue := 32768
			// 2.5 flash 系列对超 24576 的预算报 400，按模型族上限截断。
			if regexp.MustCompile(`(?i)gemini-2\.5-(?:flash-lite|flash)`).MatchString(modelName) {
				capValue = 24576
			}
			budget := -1
			if options.ReasoningBudgetTokens != nil {
				budget = *options.ReasoningBudgetTokens
			} else if options.ReasoningEffort != "" {
				budget = budgetMap[options.ReasoningEffort]
			}
			if budget > capValue {
				budget = capValue
			}
			config.ThinkingConfig = &adapterutil.GeminiThinkingConfig{
				ThinkingBudget:  &budget,
				IncludeThoughts: &includeThoughts,
			}
		}
	}
	switch format := options.ResponseFormat.(type) {
	case string:
		if format == "json" {
			config.ResponseMimeType = "application/json"
		}
	default:
		if format != nil {
			config.ResponseMimeType = "application/json"
			config.ResponseJSONSchema = format
		}
	}
	return config
}

func (g *Gemini) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	_, err := g.streamChat(ctx, []core.ChatMessage{{Role: "user", Content: prompt}}, options, func(message core.ChatMessage) error {
		return emit(util.RenderChatMessage(message))
	})
	return core.PromptLog{}, err
}

// RemoveSystemMessage 去掉 system 消息，并把它的内容合并到紧随其后的 user 消息里。
func (g *Gemini) RemoveSystemMessage(messages []core.ChatMessage) []core.ChatMessage {
	if len(messages) == 0 || messages[0].Role != "system" {
		out := make([]core.ChatMessage, len(messages))
		copy(out, messages)
		return out
	}
	systemMessage := messages[0]
	systemContent := ""
	if text, ok := systemMessage.Content.(string); ok {
		systemContent = text
	} else {
		parts := messageContentParts(systemMessage.Content)
		texts := make([]string, 0, len(parts))
		for _, part := range parts {
			if part.Type == "text" {
				texts = append(texts, part.Text)
			}
		}
		systemContent = strings.Join(texts, " ")
	}

	remaining := make([]core.ChatMessage, len(messages)-1)
	copy(remaining, messages[1:])
	if len(remaining) > 0 && remaining[0].Role == "user" {
		userMessage := remaining[0]
		prefix := fmt.Sprintf("System message - follow these instructions in every response: %s\n\n---\n\n", systemContent)
		if text, ok := userMessage.Content.(string); ok {
			userMessage.Content = prefix + text
		} else {
			parts := messageContentParts(userMessage.Content)
			found := false
			for i := range parts {
				if parts[i].Type == "text" {
					parts[i].Text = prefix + parts[i].Text
					found = true
					break
				}
			}
			if !found {
				parts = append(parts, core.MessagePart{Type: "text", Text: prefix})
			}
			userMessage.Content = parts
		}
		remaining[0] = userMessage
	}
	return remaining
}

func (g *Gemini) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	converted := g.RemoveSystemMessage(messages)
	var err error
	if strings.Contains(options.Model, "bison") {
		err = g.streamChatBison(ctx, converted, options, emit)
	} else {
		err = g.streamChatGemini(ctx, converted, options, emit)
	}
	return core.PromptLog{}, err
}

// ContinuePartToGeminiPart 把 TNT 消息分片转成 Gemini 内容块。
func (g *Gemini) ContinuePartToGeminiPart(part core.MessagePart) adapterutil.GeminiChatContentPart {
	switch part.Type {
	case "text":
		return adapterutil.GeminiChatContentPart{Text: part.Text}
	case "audio":
		if part.Audio != nil {
			mimeType := "audio/wav"
			if part.Audio.Format == "mp3" {
				mimeType = "audio/mpeg"
			}
			return adapterutil.GeminiChatContentPart{
				InlineData: &adapterutil.GeminiInlineData{MimeType: mimeType, Data: part.Audio.Data},
			}
		}
	case "attachment":
		if part.Attachment != nil {
			label := part.Attachment.Path
			if label == "" {
				label = part.Attachment.Name
			}
			if label == "" {
				label = part.Attachment.Ref
			}
			if label == "" {
				label = "attachment"
			}
			kind := "File"
			if part.Attachment.Kind == "image" {
				kind = "Image"
			}
			return adapterutil.GeminiChatContentPart{Text: fmt.Sprintf("[%s: %s]", kind, label)}
		}
	case "imageUrl":
		if part.ImageURL != nil {
			rawURL := part.ImageURL.URL
			if match := geminiDataURLRE.FindStringSubmatch(rawURL); match != nil {
				mimeType := match[1]
				if mimeType == "" {
					mimeType = "image/jpeg"
				}
				return adapterutil.GeminiChatContentPart{
					InlineData: &adapterutil.GeminiInlineData{MimeType: mimeType, Data: match[3]},
				}
			}
			if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
				path := strings.Split(rawURL, "?")[0]
				ext := ""
				if idx := strings.LastIndex(path, "."); idx >= 0 {
					ext = strings.ToLower(path[idx+1:])
				}
				mimeType := geminiExtensionMime[ext]
				if mimeType == "" {
					mimeType = "image/jpeg"
				}
				return adapterutil.GeminiChatContentPart{
					FileData: &adapterutil.GeminiFileData{FileURI: rawURL, MimeType: mimeType},
				}
			}
			fmt.Println("Skipping attachment with unsupported URL format")
		}
	}
	return adapterutil.GeminiChatContentPart{Text: "[Attachment omitted: unsupported format]"}
}

// PrepareBody 生成 Gemini generateContent 请求体。
func (g *Gemini) PrepareBody(messages []core.ChatMessage, options core.CompletionOptions, includeToolIDs bool) adapterutil.GeminiChatRequestBody {
	toolCallIDToName := map[string]string{}
	for _, msg := range messages {
		if msg.Role == "assistant" {
			for _, call := range msg.ToolCalls {
				if call.ID != "" && call.Function != nil && call.Function.Name != "" {
					toolCallIDToName[call.ID] = call.Function.Name
				}
			}
		}
	}
	var systemMessage any
	for _, msg := range messages {
		if msg.Role == "system" {
			systemMessage = msg.Content
			break
		}
	}

	contents := make([]adapterutil.GeminiChatContent, 0, len(messages))
	for _, msg := range messages {
		if msg.Role == "system" {
			continue
		}
		switch msg.Role {
		case "tool":
			functionName := toolCallIDToName[msg.ToolCallID]
			if functionName == "" {
				fmt.Println("Sending tool call response for unidentified tool call")
			}
			response := adapterutil.GeminiFunctionResponse{Name: functionName, Response: map[string]any{"output": msg.Content}}
			if functionName == "" {
				response.Name = "unknown"
			}
			if includeToolIDs {
				response.ID = msg.ToolCallID
			}
			contents = append(contents, adapterutil.GeminiChatContent{
				Role:  "user",
				Parts: []adapterutil.GeminiChatContentPart{{FunctionResponse: &response}},
			})
		case "assistant":
			parts := []adapterutil.GeminiChatContentPart{}
			if text, ok := msg.Content.(string); ok {
				parts = append(parts, adapterutil.GeminiChatContentPart{Text: text})
			} else {
				for _, part := range messageContentParts(msg.Content) {
					parts = append(parts, g.ContinuePartToGeminiPart(part))
				}
			}
			for index, toolCall := range msg.ToolCalls {
				if toolCall.Function == nil || toolCall.Function.Name == "" {
					continue
				}
				thoughtSignature := ""
				if index == 0 {
					// 历史没有签名时使用 Gemini 文档推荐的占位签名。
					thoughtSignature = "skip_thought_signature_validator"
				}
				parts = append(parts, adapterutil.GeminiChatContentPart{
					FunctionCall: &adapterutil.GeminiFunctionCall{
						Name: toolCall.Function.Name,
						Args: bedrockSafeParseToolCallArgs(toolCall),
					},
					ThoughtSignature: thoughtSignature,
				})
			}
			contents = append(contents, adapterutil.GeminiChatContent{Role: "model", Parts: parts})
		default:
			parts := []adapterutil.GeminiChatContentPart{}
			if text, ok := msg.Content.(string); ok {
				parts = append(parts, adapterutil.GeminiChatContentPart{Text: text})
			} else {
				for _, part := range messageContentParts(msg.Content) {
					parts = append(parts, g.ContinuePartToGeminiPart(part))
				}
			}
			contents = append(contents, adapterutil.GeminiChatContent{Role: "user", Parts: parts})
		}
	}

	body := adapterutil.GeminiChatRequestBody{Contents: adapterutil.MergeConsecutiveGeminiMessages(contents)}
	config := g.ConvertArgs(options)
	body.GenerationConfig = &config

	if systemMessage != nil && !isEmptyContent(systemMessage) {
		body.SystemInstruction = &adapterutil.GeminiChatContent{
			Parts: []adapterutil.GeminiChatContentPart{{Text: util.StripImages(systemMessage)}},
		}
	}
	if len(options.Tools) > 0 {
		functions := make([]adapterutil.GeminiToolFunctionDeclaration, 0, len(options.Tools))
		for _, tool := range options.Tools {
			fn, err := adapterutil.ConvertOpenAIToolToGeminiFunction(toAdapterTool(tool))
			if err != nil {
				fmt.Printf("Failed to convert tool to gemini function definition. Skipping: %s\n", string(encodeJSON(tool)))
				continue
			}
			functions = append(functions, fn)
		}
		if len(functions) > 0 {
			body.Tools = []adapterutil.GeminiTool{{FunctionDeclarations: functions}}
		}
	}
	if options.ToolChoice != nil {
		switch options.ToolChoice.Type {
		case "none":
			body.ToolConfig = &adapterutil.GeminiToolConfig{FunctionCallingConfig: &adapterutil.GeminiFunctionCallingConfig{Mode: "NONE"}}
		case "required":
			body.ToolConfig = &adapterutil.GeminiToolConfig{FunctionCallingConfig: &adapterutil.GeminiFunctionCallingConfig{Mode: "ANY"}}
		case "function":
			if options.ToolChoice.Function.Name != "" {
				body.ToolConfig = &adapterutil.GeminiToolConfig{
					FunctionCallingConfig: &adapterutil.GeminiFunctionCallingConfig{
						Mode:                 "ANY",
						AllowedFunctionNames: []string{options.ToolChoice.Function.Name},
					},
				}
			}
		}
	}
	return body
}

func (g *Gemini) streamChatGemini(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	base, err := url.Parse(g.APIBase)
	if err != nil {
		return err
	}
	endpoint := base.ResolveReference(&url.URL{
		Path:     strings.TrimSuffix(base.Path, "/") + fmt.Sprintf("/models/%s:streamGenerateContent", options.Model),
		RawQuery: "key=" + url.QueryEscape(g.APIKey),
	}).String()
	body := g.PrepareBody(messages, options, true)
	resp, err := g.Fetch(ctx, "POST", endpoint, encodeJSON(body), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return errors.New(text)
	}

	text, err := responseText(resp)
	if err != nil {
		return err
	}
	chunks := make(chan string, 1)
	chunks <- text
	close(chunks)
	return g.ProcessGeminiResponse(chunks, emit)
}

func (g *Gemini) streamChatBison(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) error {
	msgList := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		msgList = append(msgList, map[string]any{"content": message.Content})
	}
	base, err := url.Parse(g.APIBase)
	if err != nil {
		return err
	}
	endpoint := base.ResolveReference(&url.URL{
		Path:     strings.TrimSuffix(base.Path, "/") + fmt.Sprintf("/models/%s:generateMessage", options.Model),
		RawQuery: "key=" + url.QueryEscape(g.APIKey),
	}).String()
	resp, err := g.Fetch(ctx, "POST", endpoint, encodeJSON(map[string]any{"prompt": map[string]any{"messages": msgList}}), nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 499 {
		return nil
	}
	data, err := responseJSON(resp)
	if err != nil {
		return err
	}
	candidates, _ := data["candidates"].([]any)
	if len(candidates) == 0 {
		return nil
	}
	candidate, _ := candidates[0].(map[string]any)
	return emit(core.ChatMessage{Role: "assistant", Content: candidate["content"]})
}

// ProcessGeminiResponse 解析 Gemini 流式 JSON 数组响应并产出消息。
func (g *Gemini) ProcessGeminiResponse(stream <-chan string, emit func(core.ChatMessage) error) error {
	buffer := ""
	for chunk := range stream {
		buffer += chunk
		if strings.HasPrefix(buffer, "[") {
			buffer = buffer[1:]
		}
		if strings.HasSuffix(buffer, "]") {
			buffer = buffer[:len(buffer)-1]
		}
		if strings.HasPrefix(buffer, ",") {
			buffer = buffer[1:]
		}
		parts := strings.Split(buffer, "\n,")
		foundIncomplete := false
		for _, part := range parts {
			var data map[string]any
			if err := json.Unmarshal([]byte(part), &data); err != nil {
				foundIncomplete = true
				continue
			}
			if errObj, ok := data["error"].(map[string]any); ok {
				return errors.New(str(errObj["message"]))
			}
			candidates, _ := data["candidates"].([]any)
			var contentParts []any
			if len(candidates) > 0 {
				if candidate, ok := candidates[0].(map[string]any); ok {
					if content, ok := candidate["content"].(map[string]any); ok {
						contentParts, _ = content["parts"].([]any)
					}
				}
			}
			if contentParts != nil {
				textParts := []core.MessagePart{}
				toolCalls := []core.ToolCallDelta{}
				for _, item := range contentParts {
					part, _ := item.(map[string]any)
					if _, isText := part["text"]; isText {
						if thought, _ := part["thought"].(bool); thought {
							if err := emit(core.ChatMessage{Role: "thinking", Content: str(part["text"])}); err != nil {
								return err
							}
						} else {
							textParts = append(textParts, core.MessagePart{Type: "text", Text: str(part["text"])})
						}
					} else if fnCall, ok := part["functionCall"].(map[string]any); ok {
						id := str(fnCall["id"])
						if id == "" {
							id = geminiNewUUID()
						}
						args := fnCall["args"]
						argsText := ""
						if s, ok := args.(string); ok {
							argsText = s
						} else {
							data, _ := json.Marshal(args)
							argsText = string(data)
						}
						delta := core.ToolCallDelta{
							Type: "function",
							ID:   id,
							Function: &core.ToolCallFunction{
								Name:      str(fnCall["name"]),
								Arguments: argsText,
							},
						}
						toolCalls = append(toolCalls, delta)
					} else {
						fmt.Println("Unsupported gemini part type received", part)
					}
				}
				var content any = ""
				if len(textParts) > 0 {
					content = textParts
				}
				message := core.ChatMessage{Role: "assistant", Content: content, ToolCalls: toolCalls}
				if len(textParts) > 0 || len(toolCalls) > 0 {
					if err := emit(message); err != nil {
						return err
					}
				}
			} else {
				fmt.Println("Unexpected response format:", data)
			}
		}
		if foundIncomplete {
			buffer = parts[len(parts)-1]
		} else {
			buffer = ""
		}
	}
	return nil
}

func (g *Gemini) embed(ctx context.Context, batch []string) ([][]float64, error) {
	requests := make([]map[string]any, 0, len(batch))
	for _, text := range batch {
		requests = append(requests, map[string]any{
			"model": g.Model,
			"content": map[string]any{
				"role":  "user",
				"parts": []map[string]any{{"text": text}},
			},
		})
	}
	base, err := url.Parse(g.APIBase)
	if err != nil {
		return nil, err
	}
	endpoint := base.ResolveReference(&url.URL{
		Path: strings.TrimSuffix(base.Path, "/") + fmt.Sprintf("/%s:batchEmbedContents", g.Model),
	}).String()
	headers := map[string]string{
		"x-goog-api-key": g.APIKey,
		"Content-Type":   "application/json",
	}
	resp, err := g.Fetch(ctx, "POST", endpoint, encodeJSON(map[string]any{"requests": requests}), headers)
	if err != nil {
		return nil, err
	}
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return nil, errors.New(text)
	}
	text, err := responseText(resp)
	if err != nil {
		return nil, err
	}
	var data struct {
		Embeddings []struct {
			Values []float64 `json:"values"`
		} `json:"embeddings"`
	}
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		return nil, err
	}
	out := make([][]float64, len(data.Embeddings))
	for i, embedding := range data.Embeddings {
		out[i] = embedding.Values
	}
	return out, nil
}

// toAdapterTool 把 core.Tool 转成 openai-adapters 的 ChatCompletionTool 供 Gemini 工具转换复用。
func toAdapterTool(tool core.Tool) apis.ChatCompletionTool {
	return apis.ChatCompletionTool{
		Type: tool.Type,
		Function: apis.ChatCompletionFunction{
			Name:        tool.Function.Name,
			Description: tool.Function.Description,
			Parameters:  tool.Function.Parameters,
		},
	}
}

// geminiNewUUID 生成 v4 UUID（工具调用缺 id 时补一个）。
func geminiNewUUID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
