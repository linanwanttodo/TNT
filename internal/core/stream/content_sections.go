// 单次请求输入按内容类别的本地粗分：system / tools / messages / hookNotes，
// 用于观察每一轮的分布趋势，不是 provider 的精确计量。
//
// 来源：core/stream/contentSections.ts
package stream

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// ContentSections 是一次请求输入按类别的估算 token 数。
type ContentSections struct {
	System    int `json:"system"`
	Tools     int `json:"tools"`
	Messages  int `json:"messages"`
	HookNotes int `json:"hookNotes"`
}

// EmptyContentSections 返回全零分布。
func EmptyContentSections() ContentSections {
	return ContentSections{}
}

// estimate 为 chars/4 口径：门控检查不需要分词器精度。
func estimateChars(text string) int {
	runeLen := len([]rune(text))
	return (runeLen + 3) / 4
}

func messageText(item core.ChatHistoryItem) string {
	switch content := item.Message.Content.(type) {
	case string:
		return content
	case []core.MessagePart:
		var b strings.Builder
		for _, part := range content {
			if part.Type == "text" {
				b.WriteString(part.Text)
			}
		}
		return b.String()
	case []any:
		var b strings.Builder
		for _, raw := range content {
			switch part := raw.(type) {
			case core.MessagePart:
				if part.Type == "text" {
					b.WriteString(part.Text)
				}
			case map[string]any:
				if kind, _ := part["type"].(string); kind == "text" {
					if text, ok := part["text"].(string); ok {
						b.WriteString(text)
					}
				}
			}
		}
		return b.String()
	}
	return ""
}

// EstimateContentSectionsOptions 是估算入参。
type EstimateContentSectionsOptions struct {
	SystemMessage        string
	SystemMessageUpdates []string
	Tools                []utils.ChatCompletionTool
	ChatHistory          []core.ChatHistoryItem
	EnvironmentContext   *string
}

// EstimateContentSections 估算一次请求各类别的 token 数。
func EstimateContentSections(options EstimateContentSectionsOptions) ContentSections {
	sections := EmptyContentSections()
	parts := append([]string{options.SystemMessage}, options.SystemMessageUpdates...)
	sections.System = estimateChars(strings.Join(parts, "\n"))
	sections.Tools = utils.CountToolDefinitionTokens(options.Tools)
	if options.EnvironmentContext != nil {
		sections.HookNotes = estimateChars(*options.EnvironmentContext)
	}
	for _, item := range options.ChatHistory {
		text := messageText(item)
		userText, notes := utils.SplitServedPrompt(text)
		sections.Messages += estimateChars(userText)
		sections.HookNotes += estimateChars(strings.Join(notes, "\n"))
	}
	return sections
}

// AddContentSections 把一轮的分布累加进回合累计。
func AddContentSections(target ContentSections, addition ContentSections) ContentSections {
	return ContentSections{
		System:    target.System + addition.System,
		Tools:     target.Tools + addition.Tools,
		Messages:  target.Messages + addition.Messages,
		HookNotes: target.HookNotes + addition.HookNotes,
	}
}
