package core

import (
	"encoding/json"
)

// usageToSnake 把消息用量转成会话记录里 provider 原生（snake_case）的字段名。
func usageToSnake(usage *Usage) map[string]any {
	if usage == nil {
		return nil
	}
	out := map[string]any{
		"prompt_tokens":     usage.PromptTokens,
		"completion_tokens": usage.CompletionTokens,
	}
	if usage.PromptTokensDetails != nil {
		details := map[string]any{}
		if usage.PromptTokensDetails.CachedTokens != 0 {
			details["cached_tokens"] = usage.PromptTokensDetails.CachedTokens
		}
		if usage.PromptTokensDetails.CacheWriteTokens != 0 {
			details["cache_write_tokens"] = usage.PromptTokensDetails.CacheWriteTokens
		}
		if usage.PromptTokensDetails.AudioTokens != 0 {
			details["audio_tokens"] = usage.PromptTokensDetails.AudioTokens
		}
		out["prompt_tokens_details"] = details
	}
	if usage.CompletionTokensDetails != nil {
		details := map[string]any{}
		if usage.CompletionTokensDetails.ReasoningTokens != 0 {
			details["reasoning_tokens"] = usage.CompletionTokensDetails.ReasoningTokens
		}
		if usage.CompletionTokensDetails.AcceptedPredictionTokens != 0 {
			details["accepted_prediction_tokens"] = usage.CompletionTokensDetails.AcceptedPredictionTokens
		}
		if usage.CompletionTokensDetails.RejectedPredictionTokens != 0 {
			details["rejected_prediction_tokens"] = usage.CompletionTokensDetails.RejectedPredictionTokens
		}
		if usage.CompletionTokensDetails.AudioTokens != 0 {
			details["audio_tokens"] = usage.CompletionTokensDetails.AudioTokens
		}
		out["completion_tokens_details"] = details
	}
	return out
}

// MarshalJSON 按 TS 的持久化形状写消息：用量键是 provider 原生 snake_case。
func (m ChatMessage) MarshalJSON() ([]byte, error) {
	type alias ChatMessage
	encoded, err := json.Marshal(alias(m))
	if err != nil {
		return nil, err
	}
	if m.Usage == nil {
		return encoded, nil
	}
	var object map[string]any
	if err := json.Unmarshal(encoded, &object); err != nil {
		return nil, err
	}
	object["usage"] = usageToSnake(m.Usage)
	return json.Marshal(object)
}

// UnmarshalJSON 同时接受 camelCase（Go 内部）和 snake_case（TS transcript）的用量键。
func (m *ChatMessage) UnmarshalJSON(data []byte) error {
	type alias ChatMessage
	var decoded alias
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	*m = ChatMessage(decoded)
	if m.Usage != nil {
		return nil
	}
	var probe struct {
		Usage map[string]any `json:"usage"`
	}
	if err := json.Unmarshal(data, &probe); err != nil || probe.Usage == nil {
		return nil
	}
	usage := &Usage{}
	if value, ok := probe.Usage["prompt_tokens"].(float64); ok {
		usage.PromptTokens = int(value)
	} else if value, ok := probe.Usage["promptTokens"].(float64); ok {
		usage.PromptTokens = int(value)
	}
	if value, ok := probe.Usage["completion_tokens"].(float64); ok {
		usage.CompletionTokens = int(value)
	} else if value, ok := probe.Usage["completionTokens"].(float64); ok {
		usage.CompletionTokens = int(value)
	}
	if details, ok := probe.Usage["prompt_tokens_details"].(map[string]any); ok {
		converted := &PromptTokensDetail{}
		if v, ok := details["cached_tokens"].(float64); ok {
			converted.CachedTokens = int(v)
		}
		if v, ok := details["cache_write_tokens"].(float64); ok {
			converted.CacheWriteTokens = int(v)
		}
		if v, ok := details["audio_tokens"].(float64); ok {
			converted.AudioTokens = int(v)
		}
		usage.PromptTokensDetails = converted
	}
	if details, ok := probe.Usage["completion_tokens_details"].(map[string]any); ok {
		converted := &CompletionTokensDetail{}
		if v, ok := details["reasoning_tokens"].(float64); ok {
			converted.ReasoningTokens = int(v)
		}
		if v, ok := details["accepted_prediction_tokens"].(float64); ok {
			converted.AcceptedPredictionTokens = int(v)
		}
		if v, ok := details["rejected_prediction_tokens"].(float64); ok {
			converted.RejectedPredictionTokens = int(v)
		}
		if v, ok := details["audio_tokens"].(float64); ok {
			converted.AudioTokens = int(v)
		}
		usage.CompletionTokensDetails = converted
	}
	m.Usage = usage
	return nil
}
