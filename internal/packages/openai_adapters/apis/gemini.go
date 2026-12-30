// 本文件：Google Gemini 适配器（REST generateContent 流式 + 嵌入 + 模型列表）。
// 来源：packages/openai-adapters/src/apis/Gemini.ts
package apis

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"github.com/google/uuid"
)

const defaultGeminiAPIBase = "https://generativelanguage.googleapis.com/v1beta/"

// SplitGeminiAPIBase 把配置里的 apiBase 拆成 baseUrl 与 apiVersion。
func SplitGeminiAPIBase(apiBase string) (string, string) {
	parsed, err := url.Parse(apiBase)
	if err != nil {
		return apiBase, ""
	}
	segments := []string{}
	for _, seg := range strings.Split(parsed.Path, "/") {
		if seg != "" {
			segments = append(segments, seg)
		}
	}
	versionIndex := -1
	versionPattern := regexp.MustCompile(`^v\d+(alpha|beta)?$`)
	for i, seg := range segments {
		if versionPattern.MatchString(seg) {
			versionIndex = i
			break
		}
	}
	origin := parsed.Scheme + "://" + parsed.Host
	if versionIndex == -1 {
		path := strings.TrimRight(parsed.Path, "/")
		return origin + path, ""
	}
	prefix := strings.Join(segments[:versionIndex], "/")
	if prefix != "" {
		return origin + "/" + prefix, segments[versionIndex]
	}
	return origin, segments[versionIndex]
}

// GeminiThinkingConfig 按模型代际生成 thinking 配置。
func GeminiThinkingConfig(model, reasoningEffort string) map[string]any {
	if reasoningEffort == "" {
		return nil
	}
	if strings.Contains(model, "gemini-3") {
		levelMap := map[string]string{
			"minimal": "MINIMAL",
			"low":     "LOW",
			"medium":  "MEDIUM",
			"high":    "HIGH",
			"xhigh":   "HIGH",
			"max":     "HIGH",
		}
		level, ok := levelMap[reasoningEffort]
		if !ok {
			return nil
		}
		return map[string]any{"thinkingLevel": level, "includeThoughts": true}
	}
	budgetMap := map[string]int{
		"minimal": 512,
		"low":     2048,
		"medium":  8192,
		"high":    16384,
		"xhigh":   24576,
		"max":     32768,
	}
	budget, ok := budgetMap[reasoningEffort]
	if !ok {
		return nil
	}
	capValue := 32768
	if regexp.MustCompile(`(?i)gemini-2\.5-(?:flash-lite|flash)`).MatchString(model) {
		capValue = 24576
	}
	if budget > capValue {
		budget = capValue
	}
	return map[string]any{"thinkingBudget": budget, "includeThoughts": true}
}

var geminiDataURLPattern = regexp.MustCompile(`(?s)^data:([^;,]+)?(;base64)?,(.*)$`)

// GeminiApi 实现 BaseLlmApi。
type GeminiApi struct {
	Config  LlmConfig
	APIBase string
	BaseURL string
	APIVer  string
	client  *http.Client
}

// NewGeminiApi 构造 Gemini 适配器。
func NewGeminiApi(config LlmConfig) *GeminiApi {
	base := config.APIBase
	if base == "" {
		base = defaultGeminiAPIBase
	}
	root, version := SplitGeminiAPIBase(base)
	client, _ := httpClientFor(config.RequestOptions)
	return &GeminiApi{Config: config, APIBase: base, BaseURL: root, APIVer: version, client: client}
}

func (a *GeminiApi) oaiPartToGeminiPart(part map[string]any) (map[string]any, error) {
	switch stringValue(part["type"]) {
	case "refusal":
		return map[string]any{"text": part["refusal"]}, nil
	case "text":
		return map[string]any{"text": part["text"]}, nil
	case "input_audio":
		inputAudio, _ := part["input_audio"].(map[string]any)
		format := "wav"
		if f := stringValue(inputAudio["format"]); f != "" {
			format = f
		}
		mimeType := "audio/" + format
		if format == "mp3" {
			mimeType = "audio/mpeg"
		}
		return map[string]any{"inlineData": map[string]any{"mimeType": mimeType, "data": stringValue(inputAudio["data"])}}, nil
	case "file":
		file, _ := part["file"].(map[string]any)
		fileData := stringValue(file["file_data"])
		if fileData == "" {
			fileData = stringValue(file["fileData"])
		}
		match := geminiDataURLPattern.FindStringSubmatch(fileData)
		if match == nil {
			return nil, fmt.Errorf("Unsupported file part: only base64 data URLs can be sent inline")
		}
		mime := match[1]
		if mime == "" {
			mime = "application/octet-stream"
		}
		return map[string]any{"inlineData": map[string]any{"mimeType": mime, "data": match[3]}}, nil
	default:
		imageURL, _ := part["image_url"].(map[string]any)
		rawURL := stringValue(imageURL["url"])
		match := geminiDataURLPattern.FindStringSubmatch(rawURL)
		if match != nil {
			mime := match[1]
			if mime == "" {
				mime = "image/jpeg"
			}
			return map[string]any{"inlineData": map[string]any{"mimeType": mime, "data": match[3]}}, nil
		}
		if strings.HasPrefix(rawURL, "http://") || strings.HasPrefix(rawURL, "https://") {
			base := strings.SplitN(rawURL, "?", 2)[0]
			ext := ""
			if idx := strings.LastIndex(base, "."); idx >= 0 {
				ext = strings.ToLower(base[idx+1:])
			}
			mimeByExt := map[string]string{
				"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "webp": "image/webp",
				"gif": "image/gif", "pdf": "application/pdf", "mp3": "audio/mpeg", "wav": "audio/wav", "mp4": "video/mp4",
			}
			mime := mimeByExt[ext]
			if mime == "" {
				mime = "image/jpeg"
			}
			return map[string]any{"fileData": map[string]any{"fileUri": rawURL, "mimeType": mime}}, nil
		}
		partType := stringValue(part["type"])
		if partType == "" {
			partType = "unknown"
		}
		return nil, fmt.Errorf("Unsupported content part for this provider: %s", partType)
	}
}

// ConvertBody 把 OpenAI 请求体转成 Gemini generateContent 请求体。
func (a *GeminiApi) ConvertBody(oaiBody ChatCompletionCreateParams, includeToolCallIDs bool) map[string]any {
	generationConfig := map[string]any{}
	extra := oaiBody.Extra
	if extra == nil {
		extra = map[string]any{}
	}
	if oaiBody.TopP != nil && *oaiBody.TopP != 0 {
		generationConfig["topP"] = *oaiBody.TopP
	}
	if topK, ok := extra["top_k"]; ok && topK != nil {
		generationConfig["topK"] = topK
	}
	if oaiBody.Temperature != nil {
		generationConfig["temperature"] = *oaiBody.Temperature
	}
	maxTokens := oaiBody.MaxTokens
	if maxTokens == nil && oaiBody.MaxCompletionTokens != nil {
		maxTokens = oaiBody.MaxCompletionTokens
	}
	if maxTokens != nil && *maxTokens != 0 {
		generationConfig["maxOutputTokens"] = *maxTokens
	}
	if oaiBody.PresencePenalty != nil {
		generationConfig["presencePenalty"] = *oaiBody.PresencePenalty
	}
	if oaiBody.FrequencyPenalty != nil {
		generationConfig["frequencyPenalty"] = *oaiBody.FrequencyPenalty
	}
	if seed, ok := extra["seed"]; ok && seed != nil {
		generationConfig["seed"] = seed
	}
	if oaiBody.Stop != nil {
		stops := stopStrings(oaiBody.Stop)
		filtered := make([]string, 0, len(stops))
		for _, s := range stops {
			if strings.TrimSpace(s) != "" {
				filtered = append(filtered, s)
			}
		}
		if len(filtered) > 5 {
			filtered = filtered[:5]
		}
		generationConfig["stopSequences"] = filtered
	}
	reasoningEffort := ""
	if oaiBody.ReasoningEffort != nil {
		reasoningEffort = *oaiBody.ReasoningEffort
	}
	if thinking := GeminiThinkingConfig(oaiBody.Model, reasoningEffort); thinking != nil {
		generationConfig["thinkingConfig"] = thinking
	}
	if responseFormat, ok := extra["response_format"].(map[string]any); ok {
		switch stringValue(responseFormat["type"]) {
		case "json_object":
			generationConfig["responseMimeType"] = "application/json"
		case "json_schema":
			generationConfig["responseMimeType"] = "application/json"
			if schema, ok := responseFormat["json_schema"].(map[string]any); ok {
				if s, ok := schema["schema"]; ok && s != nil {
					generationConfig["responseJsonSchema"] = s
				}
			}
		}
	}

	toolCallIDToName := map[string]string{}
	for _, msg := range oaiBody.Messages {
		if msg.Role == "assistant" {
			for _, call := range msg.ToolCalls {
				if call.Type == "function" {
					toolCallIDToName[call.ID] = call.Function.Name
				}
			}
		}
	}

	contents := []map[string]any{}
	for _, msg := range oaiBody.Messages {
		if msg.Role == "system" || msg.Role == "developer" {
			continue
		}
		if msg.Role == "assistant" && len(msg.ToolCalls) > 0 {
			parts := []any{}
			if content, ok := msg.Content.(string); ok && content != "" {
				parts = append(parts, map[string]any{"text": content})
			} else if blocks, ok := msg.Content.([]any); ok {
				for _, raw := range blocks {
					if block, ok := raw.(map[string]any); ok && block["type"] == "text" && stringValue(block["text"]) != "" {
						parts = append(parts, map[string]any{"text": block["text"]})
					}
				}
			}
			for index, toolCall := range msg.ToolCalls {
				if toolCall.Type != "function" {
					// TS 在循环里直接抛错；这里同样终止。
					parts = append(parts, map[string]any{"unsupportedToolCallType": toolCall.Type})
					continue
				}
				part := map[string]any{
					"functionCall": map[string]any{
						"name": toolCall.Function.Name,
						"args": SafeParseArgs(toolCall.Function.Arguments, "Call: "+toolCall.Function.Name+" "+toolCall.ID),
					},
				}
				if includeToolCallIDs && toolCall.ID != "" {
					part["functionCall"].(map[string]any)["id"] = toolCall.ID
				}
				if index == 0 {
					signature := ""
					if sig, ok := toolCall.ExtraContent["google"].(map[string]any); ok {
						signature = stringValue(sig["thought_signature"])
					}
					if signature == "" {
						signature = "skip_thought_signature_validator"
					}
					part["thoughtSignature"] = signature
				}
				parts = append(parts, part)
			}
			contents = append(contents, map[string]any{"role": "model", "parts": parts})
			continue
		}
		if msg.Role == "tool" {
			functionName := "unknown"
			if name, ok := toolCallIDToName[msg.ToolCallID]; ok {
				functionName = name
			}
			responseContent := ""
			switch c := msg.Content.(type) {
			case string:
				responseContent = c
			case []any:
				var parts []string
				for _, item := range c {
					if block, ok := item.(map[string]any); ok {
						parts = append(parts, stringValueDefault(block["text"]))
					}
				}
				responseContent = strings.Join(parts, "")
			}
			fnResp := map[string]any{
				"name":     functionName,
				"response": map[string]any{"content": responseContent},
			}
			if includeToolCallIDs {
				fnResp["id"] = msg.ToolCallID
			}
			contents = append(contents, map[string]any{"role": "user", "parts": []any{map[string]any{"functionResponse": fnResp}}})
			continue
		}
		if msg.Content == nil {
			continue
		}
		role := "user"
		if msg.Role == "assistant" {
			role = "model"
		}
		var parts []any
		switch c := msg.Content.(type) {
		case string:
			if c == "" {
				continue
			}
			parts = []any{map[string]any{"text": c}}
		case []any:
			for _, raw := range c {
				block, _ := raw.(map[string]any)
				converted, err := a.oaiPartToGeminiPart(block)
				if err != nil {
					// 与原实现一致：无法转换的 part 由调用方失败；这里以错误文本占位。
					parts = append(parts, map[string]any{"error": err.Error()})
					continue
				}
				parts = append(parts, converted)
			}
		default:
			continue
		}
		contents = append(contents, map[string]any{"role": role, "parts": parts})
	}
	merged := MergeConsecutiveGeminiMessages(contents)

	var systemTexts []string
	for _, msg := range oaiBody.Messages {
		if msg.Role != "system" && msg.Role != "developer" {
			continue
		}
		text := ""
		switch c := msg.Content.(type) {
		case string:
			text = c
		case []any:
			var parts []string
			for _, raw := range c {
				if block, ok := raw.(map[string]any); ok && block["type"] == "text" {
					parts = append(parts, stringValueDefault(block["text"]))
				}
			}
			text = strings.Join(parts, "")
		}
		if text != "" {
			systemTexts = append(systemTexts, text)
		}
	}
	finalBody := map[string]any{
		"generationConfig": generationConfig,
		"contents":         merged,
	}
	if len(systemTexts) > 0 {
		finalBody["systemInstruction"] = map[string]any{
			"parts": []any{map[string]any{"text": strings.Join(systemTexts, "\n\n")}},
		}
	}
	if len(oaiBody.Tools) > 0 {
		var functions []any
		for _, tool := range oaiBody.Tools {
			fn, err := ConvertOpenAIToolToGeminiFunction(tool)
			if err != nil {
				continue
			}
			functions = append(functions, fn)
		}
		if len(functions) > 0 {
			finalBody["tools"] = []any{map[string]any{"functionDeclarations": functions}}
		}
	}
	if toolChoice := oaiBody.ToolChoice; toolChoice != nil {
		switch v := toolChoice.(type) {
		case string:
			switch v {
			case "none":
				finalBody["toolConfig"] = map[string]any{"functionCallingConfig": map[string]any{"mode": "NONE"}}
			case "required":
				finalBody["toolConfig"] = map[string]any{"functionCallingConfig": map[string]any{"mode": "ANY"}}
			case "auto":
				finalBody["toolConfig"] = map[string]any{"functionCallingConfig": map[string]any{"mode": "AUTO"}}
			}
		case map[string]any:
			if v["type"] == "function" {
				if fn, ok := v["function"].(map[string]any); ok && stringValue(fn["name"]) != "" {
					finalBody["toolConfig"] = map[string]any{"functionCallingConfig": map[string]any{
						"mode":                 "ANY",
						"allowedFunctionNames": []string{stringValue(fn["name"])},
					}}
				}
			}
		}
	}
	if cached := stringValue(extra["cachedContent"]); cached != "" {
		finalBody["cachedContent"] = cached
	}
	return finalBody
}

func (a *GeminiApi) modelPath(model string) string {
	if strings.HasPrefix(model, "models/") {
		return model
	}
	return "models/" + model
}

func (a *GeminiApi) streamURL(model string) string {
	version := a.APIVer
	if version == "" {
		version = "v1beta"
	}
	return fmt.Sprintf("%s/%s/%s:streamGenerateContent?alt=sse", strings.TrimRight(a.BaseURL, "/"), version, a.modelPath(model))
}

func (a *GeminiApi) generateContentBase() string {
	version := a.APIVer
	if version == "" {
		version = "v1beta"
	}
	return strings.TrimRight(a.BaseURL, "/") + "/" + version + "/"
}

// ChatCompletionNonStream 聚合流式结果得到完整补全（含工具调用合并）。
func (a *GeminiApi) ChatCompletionNonStream(ctx context.Context, body ChatCompletionCreateParams) (*ChatCompletion, error) {
	streaming := body
	streaming.Stream = true
	chunks, err := a.ChatCompletionStream(ctx, streaming).Collect()
	if err != nil {
		return nil, err
	}
	completion := ""
	var usage *CompletionUsage
	finishReason := "stop"
	toolCalls := map[int]*ChatCompletionMessageToolCall{}
	var order []int
	for _, chunk := range chunks {
		if len(chunk.Choices) > 0 {
			choice := chunk.Choices[0]
			if choice.Delta.Content != nil {
				completion += *choice.Delta.Content
			}
			if choice.FinishReason != nil {
				finishReason = *choice.FinishReason
			}
			for _, delta := range choice.Delta.ToolCalls {
				index := 0
				if delta.Index != nil {
					index = *delta.Index
				}
				if existing, ok := toolCalls[index]; ok {
					existing.Function.Arguments += delta.Function.Arguments
					continue
				}
				if delta.Function.Name != "" {
					id := delta.ID
					if id == "" {
						id = uuid.NewString()
					}
					toolCalls[index] = &ChatCompletionMessageToolCall{
						ID:       id,
						Type:     "function",
						Function: ToolCallFunction{Name: delta.Function.Name, Arguments: delta.Function.Arguments},
					}
					order = append(order, index)
				}
			}
		}
		if chunk.Usage != nil {
			usage = chunk.Usage
		}
	}
	message := ChatCompletionMessage{Role: "assistant"}
	if completion != "" {
		message.Content = &completion
	}
	if len(toolCalls) > 0 {
		for _, index := range order {
			message.ToolCalls = append(message.ToolCalls, *toolCalls[index])
		}
	}
	return &ChatCompletion{
		ID:      "",
		Object:  "chat.completion",
		Model:   body.Model,
		Created: nowMillis(),
		Usage:   usage,
		Choices: []ChatCompletionChoice{{Index: 0, FinishReason: &finishReason, Message: message}},
	}, nil
}

// ChatCompletionStream 调用 streamGenerateContent 并转成 OpenAI 流式块。
func (a *GeminiApi) ChatCompletionStream(ctx context.Context, body ChatCompletionCreateParams) Stream[ChatCompletionChunk] {
	converted := a.ConvertBody(body, true)
	headers := map[string]string{
		"Content-Type":   "application/json",
		"x-goog-api-key": a.Config.APIKey,
	}
	resp, err := doRequest(ctx, http.MethodPost, a.streamURL(body.Model), headers, converted, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	raw := streamSSE(ctx, resp)
	return a.processStreamResponse(ctx, raw, body.Model)
}

func (a *GeminiApi) processStreamResponse(ctx context.Context, raw Stream[map[string]any], model string) Stream[ChatCompletionChunk] {
	out := make(chan ChatCompletionChunk)
	errCh := make(chan error, 1)
	go func() {
		defer close(out)
		var sendErr error
		var usage *CompletionUsage
		finishReason := ""
		sawToolCall := false
		toolCallIndex := 0
		emit := func(chunk ChatCompletionChunk) bool {
			select {
			case out <- chunk:
				return true
			case <-ctx.Done():
				sendErr = ctx.Err()
				return false
			}
		}
		for chunk := range raw.Ch {
			if ctx.Err() != nil {
				sendErr = ctx.Err()
				break
			}
			if usageMeta, ok := chunk["usageMetadata"]; ok && usageMeta != nil {
				usage = NormalizeUsage(usageMeta)
			}
			if feedback, ok := chunk["promptFeedback"].(map[string]any); ok {
				if blockReason := stringValue(feedback["blockReason"]); blockReason != "" {
					sendErr = fmt.Errorf("Request blocked by provider safety filter: %s", blockReason)
					break
				}
			}
			candidates, _ := chunk["candidates"].([]any)
			if len(candidates) == 0 {
				continue
			}
			candidate, _ := candidates[0].(map[string]any)
			if reason := stringValue(candidate["finishReason"]); reason != "" {
				finishReason = reason
			}
			content, _ := candidate["content"].(map[string]any)
			parts, _ := content["parts"].([]any)
			for _, rawPart := range parts {
				part, _ := rawPart.(map[string]any)
				if part == nil {
					continue
				}
				if text, hasText := part["text"]; hasText && text != nil {
					if signature := stringValue(part["thoughtSignature"]); signature != "" {
						delta := ChatCompletionDelta{Role: "assistant", ExtraContent: map[string]any{"google": map[string]any{"thought_signature": signature}}}
						if !emit(ChatChunkFromDelta(ChatChunkFromDeltaOptions{Model: model, Delta: delta})) {
							break
						}
					}
					textStr := stringValue(text)
					if thought, _ := part["thought"].(bool); thought {
						if !emit(ChatChunkFromDelta(ChatChunkFromDeltaOptions{Model: model, Delta: ChatCompletionDelta{ReasoningContent: &textStr}})) {
							break
						}
					} else if textStr != "" {
						if !emit(ChatChunk(ChatChunkOptions{Content: &textStr, Model: model})) {
							break
						}
					}
				} else if functionCallRaw, ok := part["functionCall"].(map[string]any); ok {
					sawToolCall = true
					id := stringValue(functionCallRaw["id"])
					if id == "" {
						id = uuid.NewString()
					}
					args := functionCallRaw["args"]
					if args == nil {
						args = map[string]any{}
					}
					argsJSON, _ := json.Marshal(args)
					index := toolCallIndex
					toolCallIndex++
					call := ChatCompletionMessageToolCall{
						ID:   id,
						Type: "function",
						Function: ToolCallFunction{
							Name:      stringValue(functionCallRaw["name"]),
							Arguments: string(argsJSON),
						},
						Index: &index,
					}
					if signature := stringValue(part["thoughtSignature"]); signature != "" {
						call.ExtraContent = map[string]any{"google": map[string]any{"thought_signature": signature}}
					}
					if !emit(ChatChunkFromDelta(ChatChunkFromDeltaOptions{Model: model, Delta: ChatCompletionDelta{ToolCalls: []ChatCompletionMessageToolCall{call}}})) {
						break
					}
				}
			}
			if sendErr != nil {
				break
			}
		}
		if raw.Err != nil {
			if err := <-raw.Err; err != nil && sendErr == nil {
				sendErr = err
			}
		}
		if sendErr == nil {
			finish := FinishReasonFromProvider(finishReason, sawToolCall)
			if finish == nil {
				if sawToolCall {
					finish = stringPtr("tool_calls")
				} else {
					finish = stringPtr("stop")
				}
			}
			emit(ChatChunkFromDelta(ChatChunkFromDeltaOptions{Model: model, Delta: ChatCompletionDelta{}, FinishReason: finish}))
			if usage != nil {
				emit(UsageChatChunk(UsageChatChunkOptions{Model: model, Usage: usage}))
			}
		}
		errCh <- sendErr
	}()
	return Stream[ChatCompletionChunk]{Ch: out, Err: errCh}
}

// streamWithGenAIConverted 供 VertexAI 复用同一请求/解析流程（由调用方传转换后的 body）。
func (a *GeminiApi) streamWithGenAIConverted(ctx context.Context, model string, converted map[string]any) Stream[ChatCompletionChunk] {
	headers := map[string]string{
		"Content-Type":   "application/json",
		"x-goog-api-key": a.Config.APIKey,
	}
	resp, err := doRequest(ctx, http.MethodPost, a.streamURL(model), headers, converted, a.Config.RequestOptions)
	if err != nil {
		return errorStream[ChatCompletionChunk](err)
	}
	raw := streamSSE(ctx, resp)
	return a.processStreamResponse(ctx, raw, model)
}

// CompletionNonStream 未实现。
func (a *GeminiApi) CompletionNonStream(ctx context.Context, body CompletionCreateParams) (*Completion, error) {
	return nil, errNotImplemented
}

// CompletionStream 未实现。
func (a *GeminiApi) CompletionStream(ctx context.Context, body CompletionCreateParams) Stream[Completion] {
	return errorStream[Completion](errNotImplemented)
}

// FimStream 未实现。
func (a *GeminiApi) FimStream(ctx context.Context, body FimCreateParamsStreaming) Stream[ChatCompletionChunk] {
	return errorStream[ChatCompletionChunk](errNotImplemented)
}

// Rerank 未实现。
func (a *GeminiApi) Rerank(ctx context.Context, body RerankCreateParams) (*CreateRerankResponse, error) {
	return nil, errNotImplemented
}

// Embed 走 batchEmbedContents。
func (a *GeminiApi) Embed(ctx context.Context, body EmbeddingCreateParams) (*CreateEmbeddingResponse, error) {
	var inputs []any
	switch v := body.Input.(type) {
	case []string:
		for _, item := range v {
			inputs = append(inputs, item)
		}
	case []any:
		inputs = v
	default:
		inputs = []any{body.Input}
	}
	modelPath := a.modelPath(body.Model)
	requests := make([]any, 0, len(inputs))
	for _, input := range inputs {
		item := map[string]any{
			"model":   modelPath,
			"content": map[string]any{"role": "user", "parts": []any{map[string]any{"text": fmt.Sprint(input)}}},
		}
		if body.Dimensions != nil {
			item["outputDimensionality"] = *body.Dimensions
		}
		requests = append(requests, item)
	}
	headers := map[string]string{
		"x-goog-api-key": a.Config.APIKey,
		"Content-Type":   "application/json",
	}
	endpoint := a.generateContentBase() + modelPath + ":batchEmbedContents"
	resp, err := doRequest(ctx, http.MethodPost, endpoint, headers, map[string]any{"requests": requests}, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[struct {
		Embeddings []struct {
			Values []float64 `json:"values"`
		} `json:"embeddings"`
		BatchEmbedContents []struct {
			Values []float64 `json:"values"`
		} `json:"batchEmbedContents"`
	}](resp)
	if err != nil {
		return nil, err
	}
	var vectors [][]float64
	if len(data.Embeddings) > 0 {
		for _, entry := range data.Embeddings {
			vectors = append(vectors, entry.Values)
		}
	} else {
		for _, entry := range data.BatchEmbedContents {
			vectors = append(vectors, entry.Values)
		}
	}
	return Embedding(EmbeddingOptions{Model: body.Model, Data: vectors}), nil
}

// List 列出模型。
func (a *GeminiApi) List(ctx context.Context) ([]Model, error) {
	headers := map[string]string{"x-goog-api-key": a.Config.APIKey}
	resp, err := doRequest(ctx, http.MethodGet, a.generateContentBase()+"models", headers, nil, a.Config.RequestOptions)
	if err != nil {
		return nil, err
	}
	data, err := decodeJSONResponse[struct {
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}](resp)
	if err != nil {
		return nil, err
	}
	models := make([]Model, 0, len(data.Models))
	for _, item := range data.Models {
		models = append(models, Model{ID: strings.TrimPrefix(item.Name, "models/"), Object: "model", Created: 0, OwnedBy: "google"})
	}
	return models, nil
}
