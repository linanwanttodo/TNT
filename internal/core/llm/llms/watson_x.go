// 文件用途：WatsonX provider（IBM Cloud / Software 认证、流式补全与对话、embed、rerank）。
// 来源：core/llm/llms/WatsonX.ts
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/packages/fetch"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

type watsonxTokenState struct {
	expiration int64
	token      string
}

var (
	watsonxTokenMu sync.Mutex
	watsonxToken   = watsonxTokenState{}
)

// WatsonX 是 watsonx provider。
type WatsonX struct {
	llm.BaseLLM
}

// NewWatsonX 构造 watsonx provider。
func NewWatsonX(options core.LLMOptions) *WatsonX {
	if options.MaxEmbeddingBatchSize == 0 {
		options.MaxEmbeddingBatchSize = 1000
	}
	w := &WatsonX{BaseLLM: llm.NewBaseLLM("watsonx", options)}
	w.StreamChatHook = w.streamChat
	w.StreamCompleteHook = w.streamComplete
	w.EmbedHook = w.embed
	w.RerankHook = w.rerank
	return w
}

// GetBearerToken 获取访问令牌与过期时间（cloud.ibm.com 走 IAM，Software 走 ZenApiKey 或用户名/密码）。
func (w *WatsonX) GetBearerToken(ctx context.Context) (string, int64, error) {
	if strings.Contains(w.APIBase, "cloud.ibm.com") {
		tokenURL := fmt.Sprintf("https://iam.cloud.ibm.com/identity/token?apikey=%s&grant_type=urn:ibm:params:oauth:grant-type:apikey", url.QueryEscape(w.APIKey))
		resp, err := w.BaseLLM.Fetch(ctx, http.MethodPost, tokenURL, nil, map[string]string{
			"Content-Type": "application/x-www-form-urlencoded",
			"Accept":       "application/json",
		})
		if err != nil {
			return "", 0, err
		}
		defer resp.Body.Close()
		var payload map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
			return "", 0, err
		}
		accessToken, _ := payload["access_token"].(string)
		expiration := int64(0)
		if exp, ok := payload["expiration"].(float64); ok {
			expiration = int64(exp)
		}
		return accessToken, expiration, nil
	}

	if !strings.Contains(w.APIKey, ":") {
		return w.APIKey, -1, nil
	}

	userPass := strings.SplitN(w.APIKey, ":", 2)
	body, _ := json.Marshal(map[string]any{"username": userPass[0], "password": userPass[1]})
	resp, err := w.BaseLLM.Fetch(ctx, http.MethodPost, w.APIBase+"/icp4d-api/v1/authorize", body, map[string]string{
		"Content-Type": "application/json",
		"Accept":       "application/json",
	})
	if err != nil {
		return "", 0, err
	}
	defer resp.Body.Close()
	var authPayload map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&authPayload); err != nil {
		return "", 0, err
	}
	token, _ := authPayload["token"].(string)

	expiryResp, err := w.BaseLLM.Fetch(ctx, http.MethodGet, w.APIBase+"/usermgmt/v1/user/tokenExpiry", nil, map[string]string{
		"Accept":        "application/json",
		"Authorization": "Bearer " + token,
	})
	if err != nil {
		return "", 0, err
	}
	defer expiryResp.Body.Close()
	var expiryPayload map[string]any
	if err := json.NewDecoder(expiryResp.Body).Decode(&expiryPayload); err != nil {
		return "", 0, err
	}
	expiration := int64(0)
	if exp, ok := expiryPayload["exp"].(float64); ok {
		expiration = int64(exp)
	}
	return token, expiration, nil
}

func (w *WatsonX) getEndpoint(endpoint string) string {
	deploymentSegment := ""
	if w.DeploymentID != "" {
		deploymentSegment = "deployments/" + w.DeploymentID + "/"
	}
	return fmt.Sprintf("%s/ml/v1/%stext/%s_stream?version=%s", w.APIBase, deploymentSegment, endpoint, w.APIVersion)
}

func (w *WatsonX) convertMessage(message core.ChatMessage) map[string]any {
	switch message.Role {
	case "tool":
		return map[string]any{
			"role":         "tool",
			"content":      message.Content,
			"tool_call_id": message.ToolCallID,
		}
	case "assistant":
		result := map[string]any{"role": "assistant"}
		if len(message.ToolCalls) > 0 {
			toolCalls := make([]map[string]any, 0, len(message.ToolCalls))
			for _, call := range message.ToolCalls {
				fn := map[string]any{}
				if call.Function != nil {
					fn["name"] = call.Function.Name
					fn["arguments"] = call.Function.Arguments
				}
				toolCalls = append(toolCalls, map[string]any{
					"id":       call.ID,
					"type":     "function",
					"function": fn,
				})
			}
			result["tool_calls"] = toolCalls
		} else {
			result["content"] = message.Content
		}
		return result
	case "user":
		if text, ok := message.Content.(string); ok {
			return map[string]any{
				"role":    "user",
				"content": []map[string]any{{"type": "text", "text": text}},
			}
		}
		parts := messageContentParts(message.Content)
		hasNonText := false
		for _, part := range parts {
			if part.Type != "text" {
				hasNonText = true
				break
			}
		}
		if !hasNonText {
			var b strings.Builder
			for _, part := range parts {
				b.WriteString(part.Text)
			}
			text := b.String()
			if text == "" {
				text = " "
			}
			return map[string]any{"role": "user", "content": text}
		}
		converted := make([]any, 0, len(parts))
		for _, part := range parts {
			if part.Type == "imageUrl" && part.ImageURL != nil {
				converted = append(converted, map[string]any{
					"type":      "image_url",
					"image_url": map[string]any{"url": part.ImageURL.URL, "detail": "auto"},
				})
				continue
			}
			converted = append(converted, part)
		}
		return map[string]any{"role": "user", "content": converted}
	default:
		return map[string]any{"role": message.Role, "content": message.Content}
	}
}

func (w *WatsonX) convertArgs(options core.CompletionOptions, messages []core.ChatMessage) map[string]any {
	converted := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		converted = append(converted, w.convertMessage(message))
	}
	return map[string]any{
		"messages":          converted,
		"model":             options.Model,
		"max_tokens":        options.MaxTokens,
		"temperature":       options.Temperature,
		"top_p":             options.TopP,
		"frequency_penalty": options.FrequencyPenalty,
		"presence_penalty":  options.PresencePenalty,
	}
}

func (w *WatsonX) getHeaders() map[string]string {
	watsonxTokenMu.Lock()
	state := watsonxToken
	watsonxTokenMu.Unlock()
	prefix := "Bearer"
	if state.expiration == -1 {
		prefix = "ZenApiKey"
	}
	return map[string]string{
		"Content-Type":  "application/json",
		"Authorization": prefix + " " + state.token,
	}
}

func (w *WatsonX) updateWatsonxToken(ctx context.Context) error {
	now := time.Now().Unix()
	watsonxTokenMu.Lock()
	needsRefresh := watsonxToken.token == "" || now > watsonxToken.expiration
	watsonxTokenMu.Unlock()
	if needsRefresh {
		token, expiration, err := w.GetBearerToken(ctx)
		if err != nil {
			return err
		}
		watsonxTokenMu.Lock()
		watsonxToken = watsonxTokenState{expiration: expiration, token: token}
		watsonxTokenMu.Unlock()
	}
	watsonxTokenMu.Lock()
	state := watsonxToken
	watsonxTokenMu.Unlock()
	if state.token == "" {
		return errors.New("Something went wrong. Check your credentials, please.")
	}
	return nil
}

func (w *WatsonX) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	if err := w.updateWatsonxToken(ctx); err != nil {
		return core.PromptLog{}, err
	}
	stopSequences := options.Stop
	if len(stopSequences) > 6 {
		stopSequences = stopSequences[:6]
	}
	if stopSequences == nil {
		stopSequences = []string{}
	}
	endpoint := w.getEndpoint("generation")
	headers := w.getHeaders()

	maxNewTokens := 1024
	if options.MaxTokens != nil {
		maxNewTokens = *options.MaxTokens
	}
	repetitionPenalty := 1.0
	if options.FrequencyPenalty != nil {
		repetitionPenalty = *options.FrequencyPenalty
	}
	parameters := map[string]any{
		"decoding_method":       "greedy",
		"max_new_tokens":        maxNewTokens,
		"min_new_tokens":        1,
		"stop_sequences":        stopSequences,
		"include_stop_sequence": false,
		"truncate_input_tokens": w.ContextLength() - maxNewTokens,
		"repetition_penalty":    repetitionPenalty,
	}
	if options.Temperature != nil && *options.Temperature != 0 {
		parameters["decoding_method"] = "sample"
		parameters["temperature"] = *options.Temperature
		topP := 1.0
		if options.TopP != nil && *options.TopP != 0 {
			topP = *options.TopP
		}
		parameters["top_p"] = topP
		topK := 100.0
		if options.TopK != nil && *options.TopK != 0 {
			topK = *options.TopK
		}
		parameters["top_k"] = topK
	}

	payload := map[string]any{"input": prompt, "parameters": parameters}
	if w.DeploymentID == "" {
		payload["model_id"] = options.Model
		payload["project_id"] = w.ProjectID
	}
	body, _ := json.Marshal(payload)
	resp, err := w.BaseLLM.Fetch(ctx, http.MethodPost, endpoint, body, headers)
	if err != nil {
		return core.PromptLog{}, err
	}
	fetchResp := &fetch.Response{Response: resp, URL: endpoint}
	for value, err := range fetch.StreamResponse(fetchResp, nil) {
		if err != nil {
			return core.PromptLog{}, err
		}
		lines := strings.Split(value, "\n")
		generatedChunk := ""
		for _, line := range lines {
			if strings.HasPrefix(line, "id:") {
				continue
			}
			if strings.HasPrefix(line, "data:") {
				dataStr := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
				var data struct {
					Results []struct {
						GeneratedText string `json:"generated_text"`
					} `json:"results"`
				}
				if json.Unmarshal([]byte(dataStr), &data) == nil {
					for _, result := range data.Results {
						generatedChunk += result.GeneratedText
					}
				}
			}
		}
		if err := emit(generatedChunk); err != nil {
			return core.PromptLog{}, err
		}
	}
	return core.PromptLog{ModelTitle: w.Title, ModelProvider: w.ProviderName()}, nil
}

func (w *WatsonX) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	if err := w.updateWatsonxToken(ctx); err != nil {
		return core.PromptLog{}, err
	}
	stopSequences := options.Stop
	if len(stopSequences) > 6 {
		stopSequences = stopSequences[:6]
	}
	if stopSequences == nil {
		stopSequences = []string{}
	}
	endpoint := w.getEndpoint("chat")
	headers := w.getHeaders()

	maxTokens := 1024
	if options.MaxTokens != nil {
		maxTokens = *options.MaxTokens
	}
	frequencyPenalty := 0.0
	if options.FrequencyPenalty != nil {
		frequencyPenalty = *options.FrequencyPenalty
	}
	presencePenalty := 0.0
	if options.PresencePenalty != nil {
		presencePenalty = *options.PresencePenalty
	}
	convertedMessages := make([]map[string]any, 0, len(messages))
	for _, message := range messages {
		convertedMessages = append(convertedMessages, w.convertMessage(message))
	}
	payload := map[string]any{
		"messages":          convertedMessages,
		"max_tokens":        maxTokens,
		"stop":              stopSequences,
		"frequency_penalty": frequencyPenalty,
		"presence_penalty":  presencePenalty,
	}
	if w.DeploymentID == "" {
		payload["model_id"] = options.Model
		payload["project_id"] = w.ProjectID
	}
	if options.Temperature != nil && *options.Temperature != 0 {
		payload["temperature"] = *options.Temperature
	}
	if options.TopP != nil && *options.TopP != 0 {
		payload["top_p"] = *options.TopP
	}
	if len(options.Tools) > 0 {
		payload["tools"] = options.Tools
		if options.ToolChoice != nil {
			payload["tool_choice"] = options.ToolChoice
		} else {
			payload["tool_choice_option"] = "auto"
		}
	}

	body, _ := json.Marshal(payload)
	resp, err := w.BaseLLM.Fetch(ctx, http.MethodPost, endpoint, body, headers)
	if err != nil {
		return core.PromptLog{}, err
	}
	fetchResp := &fetch.Response{Response: resp, URL: endpoint}

	toolName := ""
	toolCallID := ""
	accumulatedArgs := ""
	for value, err := range fetch.StreamSse(fetchResp) {
		if err != nil {
			return core.PromptLog{}, err
		}
		valueMap, ok := value.(map[string]any)
		if !ok {
			continue
		}
		rawJSON, _ := json.Marshal(valueMap)
		var chunk apis.ChatCompletionChunk
		if err := json.Unmarshal(rawJSON, &chunk); err != nil {
			continue
		}
		message := llm.FromChatCompletionChunk(chunk)
		if message == nil {
			continue
		}
		if len(message.ToolCalls) > 0 {
			chunkMessage := *message
			if chunkMessage.ToolCalls[0].ID != "" {
				toolCallID = chunkMessage.ToolCalls[0].ID
			}
			if chunkMessage.ToolCalls[0].Function != nil && chunkMessage.ToolCalls[0].Function.Name != "" {
				accumulatedArgs = ""
				toolName = chunkMessage.ToolCalls[0].Function.Name
				continue
			}
			if toolName != "" {
				finishReason := ""
				if len(chunk.Choices) > 0 && chunk.Choices[0].FinishReason != nil {
					finishReason = *chunk.Choices[0].FinishReason
				}
				arguments := ""
				if chunkMessage.ToolCalls[0].Function != nil {
					arguments = chunkMessage.ToolCalls[0].Function.Arguments
				}
				if finishReason == "tool_calls" {
					args := arguments
					accumulatedArgs += arguments
					var parsed any
					if json.Unmarshal([]byte(accumulatedArgs), &parsed) == nil {
						if encoded, err := json.Marshal(parsed); err == nil {
							args = string(encoded)
						}
					}
					chunkMessage.ToolCalls = []core.ToolCallDelta{{
						ID:   toolCallID,
						Type: "function",
						Function: &core.ToolCallFunction{
							Name:      toolName,
							Arguments: args,
						},
					}}
				} else {
					if arguments != "" {
						accumulatedArgs += arguments
					}
					continue
				}
			}
			if err := emit(chunkMessage); err != nil {
				return core.PromptLog{}, err
			}
		} else {
			if err := emit(*message); err != nil {
				return core.PromptLog{}, err
			}
		}
	}
	return core.PromptLog{ModelTitle: w.Title, ModelProvider: w.ProviderName()}, nil
}

func (w *WatsonX) embed(ctx context.Context, chunks []string) ([][]float64, error) {
	if err := w.updateWatsonxToken(ctx); err != nil {
		return nil, err
	}
	payload := map[string]any{
		"inputs": chunks,
		"parameters": map[string]any{
			"truncate_input_tokens": 500,
			"return_options":        map[string]any{"input_text": false},
		},
		"model_id":   w.Model,
		"project_id": w.ProjectID,
	}
	body, _ := json.Marshal(payload)
	headers := w.getHeaders()
	endpoint := fmt.Sprintf("%s/ml/v1/text/embeddings?version=%s", w.APIBase, w.APIVersion)
	resp, err := w.BaseLLM.Fetch(ctx, http.MethodPost, endpoint, body, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var data struct {
		Results []struct {
			Embedding []float64 `json:"embedding"`
		} `json:"results"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&data); err != nil {
		return nil, err
	}
	if len(data.Results) == 0 {
		return nil, errors.New("Watsonx generated empty embedding")
	}
	embeddings := make([][]float64, len(data.Results))
	for i, result := range data.Results {
		embeddings[i] = result.Embedding
	}
	return embeddings, nil
}

func (w *WatsonX) rerank(ctx context.Context, query string, chunks []core.Chunk) ([]float64, error) {
	if query == "" || len(chunks) == 0 {
		return nil, errors.New("Query and chunks must not be empty")
	}
	if err := w.updateWatsonxToken(ctx); err != nil {
		return nil, err
	}
	headers := w.getHeaders()

	inputs := make([]map[string]any, len(chunks))
	for i, chunk := range chunks {
		inputs[i] = map[string]any{"text": chunk.Content}
	}
	payload := map[string]any{
		"inputs": inputs,
		"query":  query,
		"parameters": map[string]any{
			"truncate_input_tokens": 500,
			"return_options":        map[string]any{"top_n": len(chunks)},
		},
		"model_id":   w.Model,
		"project_id": w.ProjectID,
	}
	body, _ := json.Marshal(payload)
	endpoint := fmt.Sprintf("%s/ml/v1/text/rerank?version=%s", w.APIBase, w.APIVersion)
	resp, err := w.BaseLLM.Fetch(ctx, http.MethodPost, endpoint, body, headers)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var data struct {
		Results []struct {
			Index int     `json:"index"`
			Score float64 `json:"score"`
		} `json:"results"`
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return nil, err
	}
	if data.Results == nil {
		return nil, errors.New("Empty response received from Watsonx")
	}
	sort.SliceStable(data.Results, func(i, j int) bool {
		return data.Results[i].Index < data.Results[j].Index
	})
	scores := make([]float64, len(data.Results))
	for i, result := range data.Results {
		scores[i] = result.Score
	}
	return scores, nil
}
