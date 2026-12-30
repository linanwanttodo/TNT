// 文件用途：一次 advisor 复审的调用、JSON 合约解析与失败兜底。
// 来源：core/advisor/advisorReview.ts
package advisor

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// AdvisorChatMessage 是复审请求中的一条消息。
type AdvisorChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// AdvisorChatRequest 是复审模型的非流式请求体。
type AdvisorChatRequest struct {
	Model     string               `json:"model"`
	Messages  []AdvisorChatMessage `json:"messages"`
	MaxTokens int                  `json:"max_tokens"`
	Stream    bool                 `json:"stream"`
}

// AdvisorLlmPort 是复审所需的最小模型调用接口。
type AdvisorLlmPort interface {
	// ChatCompletionNonStream 发起一次非流式补全；返回任意结构（按 OpenAI choices 形态解析）。
	ChatCompletionNonStream(ctx context.Context, request AdvisorChatRequest) (any, error)
}

// AdvisorReviewInput 是一次复审的输入。
type AdvisorReviewInput struct {
	LlmAPI    AdvisorLlmPort
	Model     string
	History   []core.ChatHistoryItem
	Task      string
	Delivered []AdvisorNote
	TimeoutMs int
}

const defaultAdvisorReviewTimeoutMs = 60_000

const advisorReviewMaxTokens = 1200

// parseNotes 从模型回答中解析严格 JSON 合约；不合法时返回 nil。
func parseNotes(content string) []AdvisorNote {
	trimmed := strings.TrimSpace(content)
	start := strings.Index(trimmed, "{")
	end := strings.LastIndex(trimmed, "}")
	if start < 0 || end <= start {
		return nil
	}
	var parsed map[string]json.RawMessage
	if json.Unmarshal([]byte(trimmed[start:end+1]), &parsed) != nil {
		return nil
	}
	var rawNotes []json.RawMessage
	if _, ok := parsed["notes"]; !ok {
		return nil
	}
	if json.Unmarshal(parsed["notes"], &rawNotes) != nil {
		return nil
	}

	result := make([]AdvisorNote, 0, len(rawNotes))
	for _, raw := range rawNotes {
		var entry struct {
			Severity any    `json:"severity"`
			Note     string `json:"note"`
		}
		if json.Unmarshal(raw, &entry) != nil {
			continue
		}
		note := strings.TrimSpace(entry.Note)
		if note == "" {
			continue
		}
		severity := "nit"
		if s, ok := entry.Severity.(string); ok && (s == "blocker" || s == "concern") {
			severity = s
		}
		result = append(result, AdvisorNote{Severity: severity, Note: note})
	}
	return result
}

// AdvisorReviewResult 是一次复审的结果。
type AdvisorReviewResult struct {
	Notes  []AdvisorNote
	Text   string
	Reason string // 空表示有结果；否则为 noModel / unavailable / noUsableAnswer / nothingToSay
}

// RunAdvisorReview 让复审模型给出意见；任何失败都“fail open”返回空结果，绝不阻断主流程。
func RunAdvisorReview(ctx context.Context, input AdvisorReviewInput) AdvisorReviewResult {
	if input.LlmAPI == nil || input.Model == "" {
		return AdvisorReviewResult{Notes: []AdvisorNote{}, Reason: "noModel"}
	}

	timeout := time.Duration(input.TimeoutMs) * time.Millisecond
	if input.TimeoutMs <= 0 {
		timeout = defaultAdvisorReviewTimeoutMs * time.Millisecond
	}
	reviewCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	transcript := BuildAdvisorTranscript(input.History, DefaultAdvisorTranscriptLimits)
	messages := BuildAdvisorMessages(transcript, input.Task)

	var content *string
	response, err := input.LlmAPI.ChatCompletionNonStream(reviewCtx, AdvisorChatRequest{
		Model: input.Model,
		Messages: []AdvisorChatMessage{
			{Role: "system", Content: messages.System},
			{Role: "user", Content: messages.User},
		},
		MaxTokens: advisorReviewMaxTokens,
		Stream:    false,
	})
	if err != nil {
		return AdvisorReviewResult{Notes: []AdvisorNote{}, Reason: "unavailable"}
	}
	if raw, ok := extractReviewContent(response); ok {
		content = &raw
	}

	if content == nil {
		return AdvisorReviewResult{Notes: []AdvisorNote{}, Reason: "noUsableAnswer"}
	}
	parsed := parseNotes(*content)
	if parsed == nil {
		return AdvisorReviewResult{Notes: []AdvisorNote{}, Reason: "noUsableAnswer"}
	}
	notes := FilterAdvisorNotes(parsed, AdvisorReviewFilterOptions{Delivered: input.Delivered})
	if len(notes) == 0 {
		return AdvisorReviewResult{Notes: []AdvisorNote{}, Reason: "nothingToSay"}
	}
	return AdvisorReviewResult{Notes: notes, Text: FormatAdvisorNotes(notes)}
}

// extractReviewContent 从 response.choices[0].message.content 中取出字符串内容。
func extractReviewContent(response any) (string, bool) {
	if response == nil {
		return "", false
	}
	raw, err := json.Marshal(response)
	if err != nil {
		return "", false
	}
	var envelope struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if json.Unmarshal(raw, &envelope) != nil || len(envelope.Choices) == 0 {
		return "", false
	}
	content, ok := envelope.Choices[0].Message.Content.(string)
	if !ok {
		return "", false
	}
	return content, true
}
