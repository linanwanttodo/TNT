// 本文件：OpenAI Responses API 的请求/响应转换与流式事件翻译。
// 把 Chat Completions 形状的请求转成 Responses API 的 input/tools 参数，
// 并把 Responses 流事件折回 ChatCompletionChunk，供 OpenAI 兼容适配器复用。
// 来源：packages/openai-adapters/src/apis/openaiResponses.ts
package apis

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

var responsesModelRegex = regexp.MustCompile(`(?i)^(?:gpt-[5-9]|gpt-\d{2,}|o[0-9])`)

// IsResponsesModel 判断模型是否应走 Responses API（GPT-5+、两位数 GPT 或 o 系列）。
func IsResponsesModel(model string) bool {
	return model != "" && responsesModelRegex.MatchString(model)
}

func convertTextPart(text string) map[string]any {
	return map[string]any{"text": text, "type": "input_text"}
}

func convertImagePart(imageURL, detail, fileID string) map[string]any {
	if detail == "" {
		detail = "auto"
	}
	converted := map[string]any{
		"type":      "input_image",
		"image_url": imageURL,
		"detail":    detail,
	}
	if fileID != "" {
		converted["file_id"] = fileID
	}
	return converted
}

func convertAudioPart(data, format string) map[string]any {
	return map[string]any{
		"type":        "input_audio",
		"input_audio": map[string]any{"data": data, "format": format},
	}
}

func convertFilePart(file map[string]any) map[string]any {
	converted := map[string]any{"type": "input_file"}
	for _, key := range []string{"file_id", "file_data", "filename", "file_url"} {
		if value, ok := file[key]; ok && value != nil {
			converted[key] = value
		}
	}
	return converted
}

// convertMessageContentPart 把单个 Chat Completions 内容片段转成 Responses 输入片段；
// refusal 不是输入内容，返回 nil。
func convertMessageContentPart(part map[string]any) map[string]any {
	partType, _ := part["type"].(string)
	switch partType {
	case "text":
		text, _ := part["text"].(string)
		return convertTextPart(text)
	case "image_url":
		imageURL := mapField(part, "image_url")
		url, _ := imageURL["url"].(string)
		detail, _ := imageURL["detail"].(string)
		fileID, _ := imageURL["file_id"].(string)
		return convertImagePart(url, detail, fileID)
	case "input_audio":
		audio := mapField(part, "input_audio")
		data, _ := audio["data"].(string)
		format, _ := audio["format"].(string)
		return convertAudioPart(data, format)
	case "file":
		return convertFilePart(mapField(part, "file"))
	default:
		return nil
	}
}

// contentPartMaps 把消息 content 归一为 []map[string]any：
// 支持字符串、[]map[string]any、[]any 以及任意可 JSON 化的切片。
func contentPartMaps(content any) []map[string]any {
	switch c := content.(type) {
	case nil:
		return nil
	case []map[string]any:
		return c
	case []any:
		out := make([]map[string]any, 0, len(c))
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				out = append(out, m)
			}
		}
		return out
	}
	raw, err := json.Marshal(content)
	if err != nil {
		return nil
	}
	var out []map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func collectMessageContentParts(content any) []map[string]any {
	if text, ok := content.(string); ok {
		return []map[string]any{convertTextPart(text)}
	}
	parts := make([]map[string]any, 0)
	for _, part := range contentPartMaps(content) {
		converted := convertMessageContentPart(part)
		if converted == nil {
			continue
		}
		parts = append(parts, converted)
	}
	return parts
}

// createOutputTextPart 构造 output_text 内容块；空 annotations 保持 []，与 TS 一致。
func createOutputTextPart(text string) map[string]any {
	return map[string]any{
		"text":        text,
		"type":        "output_text",
		"annotations": []any{},
	}
}

func createRefusalPart(refusal string) map[string]any {
	return map[string]any{
		"refusal": refusal,
		"type":    "refusal",
	}
}

func collectAssistantContentParts(content any) []map[string]any {
	parts := make([]map[string]any, 0)
	if text, ok := content.(string); ok {
		if strings.TrimSpace(text) != "" {
			parts = append(parts, createOutputTextPart(text))
		}
		return parts
	}
	for _, part := range contentPartMaps(content) {
		if part == nil {
			continue
		}
		partType, _ := part["type"].(string)
		switch partType {
		case "text", "output_text":
			text, _ := part["text"].(string)
			if strings.TrimSpace(text) != "" {
				parts = append(parts, createOutputTextPart(text))
			}
		case "refusal":
			refusal, _ := part["refusal"].(string)
			if strings.TrimSpace(refusal) != "" {
				parts = append(parts, createRefusalPart(refusal))
			}
		}
	}
	return parts
}

func extractToolResultContent(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	var builder strings.Builder
	for _, part := range contentPartMaps(content) {
		if partType, _ := part["type"].(string); partType == "text" {
			text, _ := part["text"].(string)
			builder.WriteString(text)
		}
	}
	return builder.String()
}

func convertResponsesTools(tools []ChatCompletionTool) []any {
	if len(tools) == 0 {
		return nil
	}
	out := make([]any, 0, len(tools))
	for _, tool := range tools {
		if tool.Type == "function" {
			var parameters any
			if tool.Function.Parameters != nil {
				parameters = tool.Function.Parameters
			}
			var description any
			if tool.Function.Description != "" {
				description = tool.Function.Description
			}
			out = append(out, map[string]any{
				"type":        "function",
				"name":        tool.Function.Name,
				"description": description,
				"parameters":  parameters,
				"strict":      nil,
			})
			continue
		}
		out = append(out, tool)
	}
	return out
}

func resolveResponsesToolChoice(params ChatCompletionCreateParams) any {
	if params.ToolChoice != nil {
		return params.ToolChoice
	}
	return nil
}

// ToResponsesInput 把 Chat Completions 消息列表转成 Responses API 的 input 数组。
func ToResponsesInput(messages []ChatCompletionMessageParam) []any {
	inputItems := make([]any, 0, len(messages))
	assistantMessageCounter := 0

	for _, message := range messages {
		switch message.Role {
		case "tool":
			if message.ToolCallID == "" {
				continue
			}
			inputItems = append(inputItems, map[string]any{
				"type":    "function_call_output",
				"call_id": message.ToolCallID,
				"output":  extractToolResultContent(message.Content),
			})
		case "system", "developer":
			contentParts := collectMessageContentParts(message.Content)
			if len(contentParts) == 0 {
				continue
			}
			inputItems = append(inputItems, map[string]any{
				"type":    "message",
				"role":    "developer",
				"content": contentParts,
			})
		case "user":
			contentParts := collectMessageContentParts(message.Content)
			if len(contentParts) == 0 {
				continue
			}
			inputItems = append(inputItems, map[string]any{
				"type":    "message",
				"role":    "user",
				"content": contentParts,
			})
		case "assistant":
			assistantContentParts := collectAssistantContentParts(message.Content)
			if len(assistantContentParts) > 0 {
				assistantID := fmt.Sprintf("msg_%04d", assistantMessageCounter)
				assistantMessageCounter++
				inputItems = append(inputItems, map[string]any{
					"type":    "message",
					"role":    "assistant",
					"content": assistantContentParts,
					"id":      assistantID,
					"status":  "completed",
				})
			}
			for index, toolCall := range message.ToolCalls {
				if toolCall.Type != "function" {
					continue
				}
				callID := toolCall.ID
				if callID == "" {
					callID = fmt.Sprintf("tool_call_%d", index)
				}
				name := toolCall.Function.Name
				arguments := toolCall.Function.Arguments
				if arguments == "" {
					arguments = "{}"
				}
				functionCall := map[string]any{
					"type":      "function_call",
					"call_id":   callID,
					"name":      name,
					"arguments": arguments,
				}
				if strings.HasPrefix(toolCall.ID, "fc_") {
					functionCall["id"] = toolCall.ID
				}
				inputItems = append(inputItems, functionCall)
			}
		}
	}

	return inputItems
}

// markResponseCacheBreakpoints 只标两处：稳定的头部与最新一轮消息。
// 不为工具输出项打点，因为 provider 只从消息内容块读取该标记。
func markResponseCacheBreakpoints(input []any) {
	messages := make([]map[string]any, 0)
	for _, item := range input {
		m, ok := item.(map[string]any)
		if !ok || m["type"] != "message" {
			continue
		}
		if _, ok := m["content"].([]map[string]any); !ok {
			if _, ok := m["content"].([]any); !ok {
				continue
			}
		}
		messages = append(messages, m)
	}
	if len(messages) == 0 {
		return
	}
	markLastText := func(item map[string]any) {
		parts := contentPartMaps(item["content"])
		for i := len(parts) - 1; i >= 0; i-- {
			partType, _ := parts[i]["type"].(string)
			if partType == "input_text" || partType == "output_text" {
				parts[i]["prompt_cache_breakpoint"] = true
				return
			}
		}
	}
	var head map[string]any
	for i := len(messages) - 1; i >= 0; i-- {
		if role, _ := messages[i]["role"].(string); role == "developer" {
			head = messages[i]
			break
		}
	}
	if head != nil {
		markLastText(head)
	}
	newest := messages[len(messages)-1]
	if newest != nil && (head == nil || !sameItem(newest, head)) {
		markLastText(newest)
	}
}

func sameItem(a, b map[string]any) bool {
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	// 同一次转换产生的 map 用首个键的地址不可比；用 id/role 与内容块是否已标点判断。
	rawA, errA := json.Marshal(a)
	rawB, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return false
	}
	return string(rawA) == string(rawB)
}

// ToResponsesParams 把 Chat Completions 请求转成 Responses API 请求体（JSON 对象）。
func ToResponsesParams(params ChatCompletionCreateParams) map[string]any {
	input := ToResponsesInput(params.Messages)

	responsesParams := map[string]any{
		"model":  params.Model,
		"input":  input,
		"stream": params.Stream,
	}
	if toolChoice := resolveResponsesToolChoice(params); toolChoice != nil {
		responsesParams["tool_choice"] = toolChoice
	}
	if tools := convertResponsesTools(params.Tools); tools != nil {
		responsesParams["tools"] = tools
	}

	cachePolicy := ResolveCachePolicy("openai", params.Model, "", CachePolicyOptions{})
	if cachePolicy.Mode == CacheModeExplicit {
		responsesParams["prompt_cache_options"] = map[string]any{
			"mode": "explicit",
			"ttl":  CacheTtlLabel(cachePolicy.TtlMs),
		}
		markResponseCacheBreakpoints(input)
	}

	if params.Temperature != nil {
		responsesParams["temperature"] = *params.Temperature
	}
	if params.TopP != nil {
		responsesParams["top_p"] = *params.TopP
	}
	if params.PromptCacheKey != nil {
		responsesParams["prompt_cache_key"] = *params.PromptCacheKey
	}
	if params.MaxCompletionTokens != nil {
		responsesParams["max_output_tokens"] = *params.MaxCompletionTokens
	} else if params.MaxTokens != nil {
		responsesParams["max_output_tokens"] = *params.MaxTokens
	}
	if params.ParallelToolCalls != nil {
		responsesParams["parallel_tool_calls"] = *params.ParallelToolCalls
	} else if len(params.Tools) > 0 {
		responsesParams["parallel_tool_calls"] = false
	}
	if params.ReasoningEffort != nil && *params.ReasoningEffort != "" {
		responsesParams["reasoning"] = map[string]any{"effort": *params.ReasoningEffort}
	}

	return responsesParams
}

// ResponsesStreamContext 是流式状态里跨事件共享的上下文。
type ResponsesStreamContext struct {
	ID            string
	Model         string
	Created       *int64
	PendingFinish *string
}

// ResponsesStreamMessageState 累积单个 assistant 消息的文本与拒绝内容。
type ResponsesStreamMessageState struct {
	Content string
	Refusal *string
}

// ResponsesToolCallState 累积单个函数调用的参数。
type ResponsesToolCallState struct {
	ID        string
	CallID    string
	Index     int
	Name      string
	Arguments string
}

// ResponsesStreamState 保存一次 Responses 流式翻译的累积状态。
type ResponsesStreamState struct {
	Context           ResponsesStreamContext
	Messages          map[string]*ResponsesStreamMessageState
	ToolCalls         map[string]*ResponsesToolCallState
	IndexToToolCallID map[int]string
}

// CreateResponsesStreamState 构造一次 Responses 流翻译的状态。
func CreateResponsesStreamState(model string) *ResponsesStreamState {
	return &ResponsesStreamState{
		Context:           ResponsesStreamContext{Model: model},
		Messages:          map[string]*ResponsesStreamMessageState{},
		ToolCalls:         map[string]*ResponsesToolCallState{},
		IndexToToolCallID: map[int]string{},
	}
}

func buildChunk(state *ResponsesStreamState, delta ChatCompletionDelta, finishReason *string, usage *CompletionUsage, includeChoices bool) *ChatCompletionChunk {
	created := time.Now().Unix()
	if state.Context.Created != nil {
		created = *state.Context.Created
	}
	chunk := &ChatCompletionChunk{
		ID:      state.Context.ID,
		Object:  "chat.completion.chunk",
		Created: created,
		Model:   state.Context.Model,
	}
	if includeChoices {
		chunk.Choices = []ChatCompletionChunkChoice{{
			Index:        0,
			Delta:        delta,
			FinishReason: finishReason,
		}}
	} else {
		chunk.Choices = []ChatCompletionChunkChoice{}
	}
	if usage != nil {
		chunk.Usage = usage
	}
	return chunk
}

func mapResponsesUsage(usage any) *CompletionUsage {
	if m, ok := usage.(map[string]any); ok {
		return NormalizeUsage(m)
	}
	if usage == nil {
		return nil
	}
	raw, err := json.Marshal(usage)
	if err != nil {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil
	}
	return NormalizeUsage(m)
}

func mapIncompleteReason(reason string) *string {
	switch reason {
	case "max_output_tokens":
		return stringPtr("length")
	case "content_filter":
		return stringPtr("content_filter")
	default:
		return stringPtr("stop")
	}
}

func upsertToolCallState(state *ResponsesStreamState, item map[string]any, outputIndex int) *ResponsesToolCallState {
	callID, _ := item["call_id"].(string)
	itemID, _ := item["id"].(string)
	if callID == "" {
		callID = itemID
	}
	if callID == "" {
		callID = fmt.Sprintf("tool_call_%d", len(state.ToolCalls))
	}
	id := itemID
	if id == "" {
		id = callID
	}
	name, _ := item["name"].(string)
	arguments, _ := item["arguments"].(string)
	toolState := &ResponsesToolCallState{
		ID:        id,
		CallID:    callID,
		Index:     outputIndex,
		Name:      name,
		Arguments: arguments,
	}
	state.ToolCalls[id] = toolState
	state.IndexToToolCallID[outputIndex] = callID
	return toolState
}

func getToolCallState(state *ResponsesStreamState, itemID string, outputIndex int) *ResponsesToolCallState {
	if existing, ok := state.ToolCalls[itemID]; ok {
		return existing
	}
	byIndex, ok := state.IndexToToolCallID[outputIndex]
	if !ok || byIndex == "" {
		return nil
	}
	return state.ToolCalls[byIndex]
}

func int64Field(m map[string]any, key string) *int64 {
	switch v := m[key].(type) {
	case float64:
		n := int64(v)
		return &n
	case int64:
		n := v
		return &n
	case int:
		n := int64(v)
		return &n
	default:
		return nil
	}
}

func intField(m map[string]any, key string) int {
	if v := int64Field(m, key); v != nil {
		return int(*v)
	}
	return 0
}

func mapField(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok && v != nil {
		return v
	}
	return map[string]any{}
}

// FromResponsesChunk 把一个 Responses API 流事件翻成 ChatCompletionChunk，
// 并在 state 里累积文本、拒绝与工具调用参数。无输出的事件返回 nil。
func FromResponsesChunk(state *ResponsesStreamState, event map[string]any) *ChatCompletionChunk {
	eventType, _ := event["type"].(string)
	switch eventType {
	case "response.created":
		response := mapField(event, "response")
		if id, ok := response["id"].(string); ok {
			state.Context.ID = id
		}
		if created := int64Field(response, "created_at"); created != nil {
			state.Context.Created = created
		}
		if model, ok := response["model"].(string); ok && model != "" {
			state.Context.Model = model
		}
		return nil
	case "response.output_item.added":
		item := mapField(event, "item")
		itemType, _ := item["type"].(string)
		switch itemType {
		case "message":
			itemID, _ := item["id"].(string)
			state.Messages[itemID] = &ResponsesStreamMessageState{}
		case "function_call":
			upsertToolCallState(state, item, intField(event, "output_index"))
		}
		return nil
	case "response.output_text.delta":
		delta, _ := event["delta"].(string)
		itemID, _ := event["item_id"].(string)
		if messageState, ok := state.Messages[itemID]; ok {
			messageState.Content += delta
		}
		return buildChunk(state, ChatCompletionDelta{Content: stringPtr(delta)}, nil, nil, true)
	case "response.reasoning_text.delta", "response.reasoning_summary_text.delta":
		delta, _ := event["delta"].(string)
		// Responses 的推理增量以 reasoning_content 透传，供上游消费（TS 用 delta.reasoning）。
		return buildChunk(state, ChatCompletionDelta{ReasoningContent: stringPtr(delta)}, nil, nil, true)
	case "response.refusal.delta":
		delta, _ := event["delta"].(string)
		itemID, _ := event["item_id"].(string)
		if messageState, ok := state.Messages[itemID]; ok {
			combined := ""
			if messageState.Refusal != nil {
				combined = *messageState.Refusal
			}
			combined += delta
			messageState.Refusal = &combined
		}
		return buildChunk(state, ChatCompletionDelta{}, nil, nil, true)
	case "response.function_call_arguments.delta":
		delta, _ := event["delta"].(string)
		itemID, _ := event["item_id"].(string)
		callState := getToolCallState(state, itemID, intField(event, "output_index"))
		if callState == nil {
			return nil
		}
		callState.Arguments += delta
		index := callState.Index
		return buildChunk(state, ChatCompletionDelta{
			ToolCalls: []ChatCompletionMessageToolCall{{
				Index: &index,
				ID:    callState.CallID,
				Type:  "function",
				Function: ToolCallFunction{
					Name:      callState.Name,
					Arguments: delta,
				},
			}},
		}, nil, nil, true)
	case "response.function_call_arguments.done":
		itemID, _ := event["item_id"].(string)
		callState := getToolCallState(state, itemID, intField(event, "output_index"))
		if callState != nil {
			if arguments, ok := event["arguments"].(string); ok {
				callState.Arguments = arguments
			}
		}
		return nil
	case "response.output_item.done":
		item := mapField(event, "item")
		itemType, _ := item["type"].(string)
		switch itemType {
		case "function_call":
			return buildChunk(state, ChatCompletionDelta{}, stringPtr("tool_calls"), nil, true)
		case "message":
			finish := "stop"
			if state.Context.PendingFinish != nil {
				finish = *state.Context.PendingFinish
			}
			return buildChunk(state, ChatCompletionDelta{}, stringPtr(finish), nil, true)
		}
		return nil
	case "response.completed":
		response := mapField(event, "response")
		if id, ok := response["id"].(string); ok {
			state.Context.ID = id
		}
		if created := int64Field(response, "created_at"); created != nil {
			state.Context.Created = created
		}
		if model, ok := response["model"].(string); ok && model != "" {
			state.Context.Model = model
		}
		if usage := mapResponsesUsage(response["usage"]); usage != nil {
			return buildChunk(state, ChatCompletionDelta{}, nil, usage, false)
		}
		return nil
	case "response.incomplete":
		response := mapField(event, "response")
		incomplete := mapField(response, "incomplete_details")
		reasonText, _ := incomplete["reason"].(string)
		reason := mapIncompleteReason(reasonText)
		state.Context.PendingFinish = reason
		if usage := mapResponsesUsage(response["usage"]); usage != nil {
			return buildChunk(state, ChatCompletionDelta{}, nil, usage, false)
		}
		return buildChunk(state, ChatCompletionDelta{}, reason, nil, true)
	case "response.failed", "error":
		state.Context.PendingFinish = stringPtr("content_filter")
		return nil
	default:
		return nil
	}
}

func asMap(v any) map[string]any {
	switch m := v.(type) {
	case map[string]any:
		return m
	case nil:
		return map[string]any{}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return map[string]any{}
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return map[string]any{}
	}
	return out
}

// ResponseToChatCompletion 把非流式的 Responses 响应汇总成 ChatCompletion。
func ResponseToChatCompletion(response *Response) *ChatCompletion {
	if response == nil {
		return nil
	}
	usage := mapResponsesUsage(response.Usage)
	finishReason := "stop"

	messageContent := make([]string, 0)
	var refusal *string
	toolCalls := make([]ChatCompletionMessageToolCall, 0)

	for _, rawItem := range response.Output {
		item := asMap(rawItem)
		itemType, _ := item["type"].(string)
		switch itemType {
		case "message":
			for _, rawPart := range contentPartMapsAny(item["content"]) {
				partType, _ := rawPart["type"].(string)
				switch partType {
				case "output_text":
					text, _ := rawPart["text"].(string)
					messageContent = append(messageContent, text)
				case "refusal":
					partRefusal, _ := rawPart["refusal"].(string)
					combined := ""
					if refusal != nil {
						combined = *refusal
					}
					combined += partRefusal
					refusal = &combined
				}
			}
		case "function_call":
			itemID, _ := item["id"].(string)
			callID, _ := item["call_id"].(string)
			if callID == "" {
				callID = itemID
			}
			name, _ := item["name"].(string)
			arguments, _ := item["arguments"].(string)
			toolCalls = append(toolCalls, ChatCompletionMessageToolCall{
				ID:   callID,
				Type: "function",
				Function: ToolCallFunction{
					Name:      name,
					Arguments: arguments,
				},
			})
		}
	}

	if len(toolCalls) > 0 {
		finishReason = "tool_calls"
	}

	var content *string
	if len(messageContent) > 0 {
		joined := strings.Join(messageContent, "")
		content = &joined
	}
	message := ChatCompletionMessage{
		Role:    "assistant",
		Content: content,
		Refusal: refusal,
	}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}

	chatCompletion := &ChatCompletion{
		ID:     response.ID,
		Object: "chat.completion",
		Model:  response.Model,
		Choices: []ChatCompletionChoice{{
			Index:        0,
			Message:      message,
			FinishReason: &finishReason,
		}},
	}
	if usage != nil {
		chatCompletion.Usage = usage
	}
	return chatCompletion
}

func contentPartMapsAny(v any) []map[string]any {
	return contentPartMaps(v)
}
