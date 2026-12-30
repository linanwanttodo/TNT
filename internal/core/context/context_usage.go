// 所有界面共用的上下文窗口报告：system prompt、工具定义、对话、余量及百分比
// 在各处含义一致；调用方可传真实请求的精确计数，缺失部分由共享估算补齐。
//
// 来源：core/context/contextUsage.ts
package context

import (
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ContextUsagePromptTokensDetails 是 usage 里的缓存明细。
type ContextUsagePromptTokensDetails struct {
	CachedTokens     *int `json:"cachedTokens,omitempty"`
	CacheWriteTokens *int `json:"cacheWriteTokens,omitempty"`
}

// ContextUsageMessageUsage 是消息上的 provider 用量。
type ContextUsageMessageUsage struct {
	PromptTokens        int                              `json:"promptTokens,omitempty"`
	CompletionTokens    int                              `json:"completionTokens,omitempty"`
	PromptTokensDetails *ContextUsagePromptTokensDetails `json:"promptTokensDetails,omitempty"`
}

// ContextHistoryMessageLike 是历史消息的最小视图。
type ContextHistoryMessageLike struct {
	Role    string                    `json:"role,omitempty"`
	Content any                       `json:"content,omitempty"`
	Usage   *ContextUsageMessageUsage `json:"usage,omitempty"`
}

// ContextUsageContentLike 是 context item / 工具输出的最小视图。
type ContextUsageContentLike struct {
	Content string `json:"content,omitempty"`
	Name    string `json:"name,omitempty"`
}

// ContextUsageToolCallLike 是工具调用参数视图。
type ContextUsageToolCallLike struct {
	Function *struct {
		Arguments string `json:"arguments,omitempty"`
	} `json:"function,omitempty"`
}

// ContextUsageToolCallStateLike 是工具调用状态的最小视图。
type ContextUsageToolCallStateLike struct {
	ToolCall *ContextUsageToolCallLike `json:"toolCall,omitempty"`
	Output   []ContextUsageContentLike `json:"output,omitempty"`
}

// ContextHistoryItemLike 是历史条目的最小视图。
type ContextHistoryItemLike struct {
	Message             *ContextHistoryMessageLike      `json:"message,omitempty"`
	ContextItems        []ContextUsageContentLike       `json:"contextItems,omitempty"`
	ToolCallStates      []ContextUsageToolCallStateLike `json:"toolCallStates,omitempty"`
	ConversationSummary string                          `json:"conversationSummary,omitempty"`
}

// ContextUsageInput 是构造报告的各部分原始计数。
type ContextUsageInput struct {
	ContextWindow        *int
	SystemPrompt         *int
	Tools                *int
	MCP                  *int
	Skills               *int
	Conversation         *int
	MessageCount         *int
	MeasuredPromptTokens *int
	CompletionTokens     *int
	CacheReadTokens      *int
	CacheWriteTokens     *int
}

// ContextUsage 是上下文窗口报告。
type ContextUsage struct {
	ContextWindow        int      `json:"contextWindow"`
	SystemPrompt         int      `json:"systemPrompt"`
	Tools                int      `json:"tools"`
	MCP                  int      `json:"mcp"`
	Skills               int      `json:"skills"`
	Conversation         int      `json:"conversation"`
	MessageCount         int      `json:"messageCount"`
	Used                 int      `json:"used"`
	Remaining            int      `json:"remaining"`
	UsedPercent          float64  `json:"usedPercent"`
	RemainingPercent     float64  `json:"remainingPercent"`
	MeasuredPromptTokens *int     `json:"measuredPromptTokens,omitempty"`
	CompletionTokens     *int     `json:"completionTokens,omitempty"`
	CacheReadTokens      *int     `json:"cacheReadTokens,omitempty"`
	CacheWriteTokens     *int     `json:"cacheWriteTokens,omitempty"`
	CacheHitRate         *float64 `json:"cacheHitRate,omitempty"`
}

func countValue(value *int) int {
	if value == nil || *value <= 0 {
		return 0
	}
	return *value
}

func optionalCount(value *int) *int {
	if value == nil || *value < 0 {
		return nil
	}
	v := *value
	return &v
}

// EstimateContextTextTokens 按约四字符一 token 粗估文本 token 数。
func EstimateContextTextTokens(text string) int {
	if text == "" {
		return 0
	}
	return int(math.Ceil(float64(len([]rune(text))) / 4))
}

func messageText(item ContextHistoryItemLike) string {
	if item.Message == nil {
		return ""
	}
	switch content := item.Message.Content.(type) {
	case string:
		return content
	case []core.MessagePart:
		var builder strings.Builder
		for _, part := range content {
			if part.Type == "text" {
				builder.WriteString(part.Text)
			}
		}
		return builder.String()
	case []any:
		var builder strings.Builder
		for _, raw := range content {
			if part, ok := raw.(map[string]any); ok {
				if typ, _ := part["type"].(string); typ == "text" {
					if text, ok := part["text"].(string); ok {
						builder.WriteString(text)
					}
				}
			} else if part, ok := raw.(core.MessagePart); ok && part.Type == "text" {
				builder.WriteString(part.Text)
			}
		}
		return builder.String()
	}
	return ""
}

// EstimateContextHistoryTokens 估算一段历史的对话 token 数。
func EstimateContextHistoryTokens(history []ContextHistoryItemLike) int {
	tokens := 0
	for _, item := range history {
		tokens += EstimateContextTextTokens(messageText(item))
		for _, contextItem := range item.ContextItems {
			tokens += EstimateContextTextTokens(contextItem.Content)
		}
		for _, state := range item.ToolCallStates {
			if state.ToolCall != nil && state.ToolCall.Function != nil {
				tokens += EstimateContextTextTokens(state.ToolCall.Function.Arguments)
			}
			for _, output := range state.Output {
				tokens += EstimateContextTextTokens(output.Content)
			}
		}
		if item.ConversationSummary != "" {
			content := messageText(item)
			if !strings.Contains(content, item.ConversationSummary) {
				tokens += EstimateContextTextTokens(item.ConversationSummary)
			}
		}
	}
	return tokens
}

// BuildContextUsage 从各部分原始计数构造规范化报告。
func BuildContextUsage(input ContextUsageInput) ContextUsage {
	contextWindow := countValue(input.ContextWindow)
	systemPrompt := countValue(input.SystemPrompt)
	tools := countValue(input.Tools)
	mcp := countValue(input.MCP)
	skills := countValue(input.Skills)
	conversation := countValue(input.Conversation)
	used := systemPrompt + tools + mcp + skills + conversation
	remaining := max(0, contextWindow-used)
	usedPercent := 0.0
	remainingPercent := 0.0
	if contextWindow > 0 {
		usedPercent = math.Min(100, float64(used)/float64(contextWindow)*100)
		remainingPercent = math.Min(100, float64(remaining)/float64(contextWindow)*100)
	}
	cacheReadTokens := optionalCount(input.CacheReadTokens)
	cacheWriteTokens := optionalCount(input.CacheWriteTokens)
	var cacheHitRate *float64
	if cacheReadTokens != nil && input.MeasuredPromptTokens != nil && *input.MeasuredPromptTokens > 0 {
		rate := float64(*cacheReadTokens) / float64(*input.MeasuredPromptTokens)
		cacheHitRate = &rate
	}
	return ContextUsage{
		ContextWindow:        contextWindow,
		SystemPrompt:         systemPrompt,
		Tools:                tools,
		MCP:                  mcp,
		Skills:               skills,
		Conversation:         conversation,
		MessageCount:         countValue(input.MessageCount),
		Used:                 used,
		Remaining:            remaining,
		UsedPercent:          usedPercent,
		RemainingPercent:     remainingPercent,
		MeasuredPromptTokens: optionalCount(input.MeasuredPromptTokens),
		CompletionTokens:     optionalCount(input.CompletionTokens),
		CacheReadTokens:      cacheReadTokens,
		CacheWriteTokens:     cacheWriteTokens,
		CacheHitRate:         cacheHitRate,
	}
}

// LatestContextUsageResult 是历史中最新一条 provider 用量。
type LatestContextUsageResult struct {
	PromptTokens     int
	CompletionTokens int
	CacheReadTokens  *int
	CacheWriteTokens *int
}

// LatestContextUsage 返回历史中最近一条助手消息的用量；遇到压缩摘要即停止。
func LatestContextUsage(history []ContextHistoryItemLike) *LatestContextUsageResult {
	for index := len(history) - 1; index >= 0; index-- {
		item := history[index]
		if item.ConversationSummary != "" {
			break
		}
		if item.Message == nil || item.Message.Role != "assistant" || item.Message.Usage == nil {
			continue
		}
		usage := item.Message.Usage
		if usage.PromptTokens <= 0 {
			continue
		}
		result := &LatestContextUsageResult{
			PromptTokens:     usage.PromptTokens,
			CompletionTokens: usage.CompletionTokens,
		}
		if usage.PromptTokensDetails != nil {
			if usage.PromptTokensDetails.CachedTokens != nil {
				v := *usage.PromptTokensDetails.CachedTokens
				result.CacheReadTokens = &v
			}
			if usage.PromptTokensDetails.CacheWriteTokens != nil {
				v := *usage.PromptTokensDetails.CacheWriteTokens
				result.CacheWriteTokens = &v
			}
		}
		return result
	}
	return nil
}

// ContextUsageFromHistoryInput 是 ContextUsageFromHistory 的入参。
type ContextUsageFromHistoryInput struct {
	History       []ContextHistoryItemLike
	ContextWindow *int
	SystemPrompt  *int
	Tools         *int
	MessageCount  *int
}

// ContextUsageFromHistory 从历史切片估算报告（没有最近请求快照时的兜底）。
func ContextUsageFromHistory(input ContextUsageFromHistoryInput) ContextUsage {
	latest := LatestContextUsage(input.History)
	conversation := EstimateContextHistoryTokens(input.History)
	messageCount := len(input.History)
	if input.MessageCount != nil {
		messageCount = *input.MessageCount
	}
	usageInput := ContextUsageInput{
		ContextWindow: input.ContextWindow,
		SystemPrompt:  input.SystemPrompt,
		Tools:         input.Tools,
		Conversation:  &conversation,
		MessageCount:  &messageCount,
	}
	if latest != nil {
		usageInput.MeasuredPromptTokens = &latest.PromptTokens
		usageInput.CompletionTokens = &latest.CompletionTokens
		usageInput.CacheReadTokens = latest.CacheReadTokens
		usageInput.CacheWriteTokens = latest.CacheWriteTokens
	}
	return BuildContextUsage(usageInput)
}
