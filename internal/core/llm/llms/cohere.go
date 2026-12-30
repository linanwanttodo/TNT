// 文件用途：Cohere v2 provider（chat/stream、embed、rerank）。
// 来源：core/llm/llms/Cohere.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const cohereMaxStopSequences = 5

// Cohere 是 Cohere provider。
type Cohere struct {
	llm.BaseLLM
}

// NewCohere 构造 Cohere provider。
func NewCohere(options llm.LLMOptions) *Cohere {
	if options.APIBase == "" {
		options.APIBase = "https://api.cohere.ai/v2"
	}
	if options.MaxEmbeddingBatchSize == 0 {
		options.MaxEmbeddingBatchSize = 96
	}
	c := &Cohere{BaseLLM: llm.NewBaseLLM("cohere", options)}
	c.StreamChatHook = c.streamChat
	c.StreamCompleteHook = c.streamComplete
	c.EmbedHook = c.embed
	c.RerankHook = c.rerank
	return c
}

func (c *Cohere) convertMessages(msgs []core.ChatMessage) []any {
	messages := make([]any, 0, len(msgs))
	for _, m := range msgs {
		if isEmptyContent(m.Content) {
			continue
		}
		switch m.Role {
		case "user":
			if text, ok := m.Content.(string); ok {
				messages = append(messages, map[string]any{"role": m.Role, "content": text})
				break
			}
			parts := messageContentParts(m.Content)
			converted := make([]any, 0, len(parts))
			for _, part := range parts {
				if part.Type == "imageUrl" && part.ImageURL != nil {
					converted = append(converted, map[string]any{
						"type":      "image_url",
						"image_url": map[string]any{"url": part.ImageURL.URL},
					})
					continue
				}
				converted = append(converted, messagePartToMap(part))
			}
			messages = append(messages, map[string]any{"role": m.Role, "content": converted})
		case "thinking":
			messages = append(messages, map[string]any{
				"role": "assistant",
				"content": []any{
					map[string]any{"type": "thinking", "thinking": textOf(m.Content)},
				},
			})
		case "assistant":
			var msg map[string]any
			// 前一条若是以 thinking 开头的内容数组，则合并进同一条 assistant 消息。
			if len(messages) > 0 {
				if last, ok := messages[len(messages)-1].(map[string]any); ok {
					if contentArr, ok := last["content"].([]any); ok && len(contentArr) > 0 {
						if first, ok := contentArr[0].(map[string]any); ok && first["thinking"] != nil {
							msg = last
							messages = messages[:len(messages)-1]
						}
					}
				}
			}
			if msg == nil {
				msg = map[string]any{"role": m.Role, "content": []any{}}
			}
			contentArr, _ := msg["content"].([]any)
			if len(m.ToolCalls) > 0 {
				toolCalls := make([]any, 0, len(m.ToolCalls))
				for _, tc := range m.ToolCalls {
					fn := map[string]any{}
					if tc.Function != nil {
						fn["name"] = tc.Function.Name
						fn["arguments"] = tc.Function.Arguments
					}
					toolCalls = append(toolCalls, map[string]any{
						"id":       tc.ID,
						"type":     "function",
						"function": fn,
					})
				}
				msg["tool_calls"] = toolCalls
			} else {
				if text, ok := m.Content.(string); ok {
					contentArr = append(contentArr, map[string]any{"type": "text", "text": text})
				} else {
					parts := messageContentParts(m.Content)
					for _, part := range parts {
						contentArr = append(contentArr, messagePartToMap(part))
					}
				}
			}
			msg["content"] = contentArr
			messages = append(messages, msg)
		case "system":
			messages = append(messages, map[string]any{"role": m.Role, "content": util.StripImages(m.Content)})
		case "tool":
			messages = append(messages, map[string]any{
				"role":         m.Role,
				"content":      m.Content,
				"tool_call_id": m.ToolCallID,
			})
		}
	}
	return messages
}

func (c *Cohere) convertArgs(options core.CompletionOptions) map[string]any {
	args := map[string]any{"model": options.Model}
	setPointer(args, "temperature", options.Temperature)
	setPointer(args, "max_tokens", options.MaxTokens)
	setPointer(args, "k", options.TopK)
	setPointer(args, "p", options.TopP)
	setPointer(args, "frequency_penalty", options.FrequencyPenalty)
	setPointer(args, "presence_penalty", options.PresencePenalty)
	stream := true
	if options.Stream != nil {
		stream = *options.Stream
	}
	args["stream"] = stream
	if options.Stop != nil {
		stop := options.Stop
		if len(stop) > cohereMaxStopSequences {
			stop = stop[:cohereMaxStopSequences]
		}
		args["stop_sequences"] = stop
	}
	if options.Reasoning != nil && *options.Reasoning {
		thinking := map[string]any{"type": "enabled"}
		// 思考预算未指定时交给模型自己决定，避免固定小预算截断思路。
		if options.ReasoningBudgetTokens != nil {
			thinking["token_budget"] = *options.ReasoningBudgetTokens
		}
		args["thinking"] = thinking
	} else {
		args["thinking"] = map[string]any{"type": "disabled"}
	}
	if len(options.Tools) > 0 {
		tools := make([]any, 0, len(options.Tools))
		for _, tool := range options.Tools {
			tools = append(tools, map[string]any{
				"type": "function",
				"function": map[string]any{
					"name":        tool.Function.Name,
					"parameters":  tool.Function.Parameters,
					"description": tool.Function.Description,
				},
			})
		}
		args["tools"] = tools
	}
	return args
}

func (c *Cohere) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	_, err := c.streamChat(ctx, []core.ChatMessage{{Role: "user", Content: prompt}}, options, func(chunk core.ChatMessage) error {
		return emit(util.RenderChatMessage(chunk))
	})
	return core.PromptLog{}, err
}

func (c *Cohere) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	headers := map[string]string{
		"Content-Type":  "application/json",
		"Authorization": "Bearer " + c.APIKey,
	}
	if c.RequestOptions != nil {
		headers = mergeHeaders(headers, c.RequestOptions.Headers)
	}
	body := c.convertArgs(options)
	body["messages"] = c.convertMessages(messages)
	endpoint, err := resolveEndpoint(c.APIBase, "chat")
	if err != nil {
		return core.PromptLog{}, err
	}
	resp, err := c.Fetch(ctx, "POST", endpoint, encodeJSON(body), headers)
	if err != nil {
		return core.PromptLog{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 499 {
		return core.PromptLog{}, nil
	}
	if options.Stream != nil && !*options.Stream {
		data, err := responseJSON(resp)
		if err != nil {
			return core.PromptLog{}, err
		}
		message, _ := data["message"].(map[string]any)
		contentItems, _ := message["content"].([]any)
		for _, item := range contentItems {
			content, _ := item.(map[string]any)
			if thinking := str(content["thinking"]); thinking != "" {
				if err := emit(core.ChatMessage{Role: "thinking", Content: thinking}); err != nil {
					return core.PromptLog{}, err
				}
				continue
			}
			if err := emit(core.ChatMessage{Role: "assistant", Content: str(content["text"])}); err != nil {
				return core.PromptLog{}, err
			}
		}
		if toolCalls, ok := message["tool_calls"].([]any); ok && len(toolCalls) > 0 {
			if toolPlan, ok := message["tool_plan"].(string); ok && toolPlan != "" {
				if err := emit(core.ChatMessage{Role: "thinking", Content: toolPlan}); err != nil {
					return core.PromptLog{}, err
				}
			}
			converted := make([]core.ToolCallDelta, 0, len(toolCalls))
			for _, item := range toolCalls {
				tc, _ := item.(map[string]any)
				fn, _ := tc["function"].(map[string]any)
				converted = append(converted, core.ToolCallDelta{
					ID:   str(tc["id"]),
					Type: "function",
					Function: &core.ToolCallFunction{
						Name:      str(fn["name"]),
						Arguments: str(fn["arguments"]),
					},
				})
			}
			if err := emit(core.ChatMessage{Role: "assistant", Content: "", ToolCalls: converted}); err != nil {
				return core.PromptLog{}, err
			}
		}
		return core.PromptLog{}, nil
	}

	var lastToolUseID, lastToolUseName string
	err = streamSSEJSON(resp.Body, func(value map[string]any) error {
		switch str(value["type"]) {
		case "content-delta":
			content := nestedMap(value, "delta", "message", "content")
			if thinking := str(content["thinking"]); thinking != "" {
				return emit(core.ChatMessage{Role: "thinking", Content: thinking})
			}
			return emit(core.ChatMessage{Role: "assistant", Content: str(content["text"])})
		case "tool-plan-delta":
			return emit(core.ChatMessage{Role: "thinking", Content: str(nestedMap(value, "delta", "message")["tool_plan"])})
		case "tool-call-start":
			toolCalls := nestedMap(value, "delta", "message", "tool_calls")
			lastToolUseID = str(toolCalls["id"])
			fn, _ := toolCalls["function"].(map[string]any)
			lastToolUseName = str(fn["name"])
			return emit(core.ChatMessage{
				Role:    "assistant",
				Content: "",
				ToolCalls: []core.ToolCallDelta{{
					ID:   lastToolUseID,
					Type: "function",
					Function: &core.ToolCallFunction{
						Name:      lastToolUseName,
						Arguments: str(fn["arguments"]),
					},
				}},
			})
		case "tool-call-delta":
			if lastToolUseID == "" || lastToolUseName == "" {
				return errors.New("No tool use found")
			}
			toolCalls := nestedMap(value, "delta", "message", "tool_calls")
			fn, _ := toolCalls["function"].(map[string]any)
			return emit(core.ChatMessage{
				Role:    "assistant",
				Content: "",
				ToolCalls: []core.ToolCallDelta{{
					ID:   lastToolUseID,
					Type: "function",
					Function: &core.ToolCallFunction{
						Name:      lastToolUseName,
						Arguments: str(fn["arguments"]),
					},
				}},
			})
		case "tool-call-end":
			lastToolUseID = ""
			lastToolUseName = ""
		}
		return nil
	})
	return core.PromptLog{}, err
}

func (c *Cohere) embed(ctx context.Context, chunks []string) ([][]float64, error) {
	headers := map[string]string{
		"Authorization": "Bearer " + c.APIKey,
		"Content-Type":  "application/json",
	}
	body := map[string]any{
		"texts":           chunks,
		"model":           c.Model,
		"input_type":      "search_document",
		"embedding_types": []string{"float"},
		"truncate":        "END",
	}
	endpoint, err := resolveEndpoint(c.APIBase, "embed")
	if err != nil {
		return nil, err
	}
	resp, err := c.Fetch(ctx, "POST", endpoint, encodeJSON(body), headers)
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
		Embeddings struct {
			Float [][]float64 `json:"float"`
		} `json:"embeddings"`
	}
	if err := json.Unmarshal([]byte(text), &data); err != nil {
		return nil, err
	}
	return data.Embeddings.Float, nil
}

func (c *Cohere) rerank(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	headers := map[string]string{
		"Authorization": "Bearer " + c.APIKey,
		"Content-Type":  "application/json",
	}
	documents := make([]string, len(chunks))
	for i, chunk := range chunks {
		documents[i] = chunk.Content
	}
	body := map[string]any{
		"model":     c.Model,
		"query":     query,
		"documents": documents,
	}
	endpoint, err := resolveEndpoint(c.APIBase, "rerank")
	if err != nil {
		return nil, err
	}
	resp, err := c.Fetch(ctx, "POST", endpoint, encodeJSON(body), headers)
	if err != nil {
		return nil, err
	}
	if !okResponse(resp) {
		text, _ := responseText(resp)
		return nil, errors.New(text)
	}
	data, err := responseJSON(resp)
	if err != nil {
		return nil, err
	}
	results, _ := data["results"].([]any)
	items := make([]map[string]any, 0, len(results))
	for _, r := range results {
		if m, ok := r.(map[string]any); ok {
			items = append(items, m)
		}
	}
	// 按 index 还原顺序后取 relevance_score。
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

// resolveEndpoint 用标准 URL 解析把子路径拼到 apiBase 上（保留 apiBase 末尾斜杠语义）。
func resolveEndpoint(apiBase, path string) (string, error) {
	base, err := url.Parse(ensureTrailingSlash(apiBase))
	if err != nil {
		return "", err
	}
	return base.ResolveReference(&url.URL{Path: path}).String(), nil
}

// nestedMap 沿 key 逐层取 map，缺失时返回空 map。
func nestedMap(value map[string]any, keys ...string) map[string]any {
	current := value
	for _, key := range keys {
		next, ok := current[key].(map[string]any)
		if !ok {
			return map[string]any{}
		}
		current = next
	}
	return current
}

// messagePartToMap 把消息分片还原为通用 JSON map。
func messagePartToMap(part core.MessagePart) map[string]any {
	out := map[string]any{"type": part.Type}
	if part.Text != "" {
		out["text"] = part.Text
	}
	if part.ImageURL != nil {
		out["imageUrl"] = map[string]any{"url": part.ImageURL.URL}
	}
	if part.Audio != nil {
		out["audio"] = map[string]any{"data": part.Audio.Data, "format": part.Audio.Format}
	}
	return out
}

// isEmptyContent 模拟 TS 对 content 的真值判断：空串、nil 视为空。
func isEmptyContent(content any) bool {
	if content == nil {
		return true
	}
	if s, ok := content.(string); ok {
		return s == ""
	}
	if parts, ok := content.([]core.MessagePart); ok {
		return len(parts) == 0
	}
	if parts, ok := content.([]any); ok {
		return len(parts) == 0
	}
	return false
}

// textOf 把 content 中的文本分片拼起来（非字符串内容）。
func textOf(content any) string {
	if s, ok := content.(string); ok {
		return s
	}
	return util.StripImages(content)
}
