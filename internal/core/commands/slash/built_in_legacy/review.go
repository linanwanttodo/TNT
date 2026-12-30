// 旧版内置斜杠命令：代码评审。
//
// 来源：core/commands/slash/built-in-legacy/review.ts
package built_in_legacy

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const reviewPrompt = `
     Review the following code, focusing on Readability, Maintainability, Code Smells, Speed, and Memory Performance. Provide feedback with these guidelines:

     Tone: Friendly casual tone of a fellow engineer, ensure the feedback is clear and focused on practical improvements.
     Orderly Analysis: Address the code sequentially, from top to bottom, to ensure a thorough review without skipping any parts.
     Descriptive Feedback: Avoid referencing line numbers directly, as they may vary. Instead, describe the code sections or specific constructs that need attention, explaining the reasons clearly.
     Provide Examples: For each issue identified, offer an example of how the code could be improved or rewritten for better clarity, performance, or maintainability.
     Your response should be structured to first identify the issue, then explain why it’s a problem, and finally, offer a solution with example code.`

func getLastUserHistory(history []core.ChatMessage) string {
	for i := len(history) - 1; i >= 0; i-- {
		message := history[i]
		if message.Role != "user" {
			continue
		}
		switch content := message.Content.(type) {
		case string:
			return content
		case []core.MessagePart:
			builder := strings.Builder{}
			for _, part := range content {
				if part.Type == "text" && part.Text != "" {
					builder.WriteString(part.Text)
				}
			}
			return builder.String()
		case []any:
			builder := strings.Builder{}
			for _, item := range content {
				if part, ok := item.(map[string]any); ok {
					if partType, _ := part["type"].(string); partType == "text" {
						if text, _ := part["text"].(string); text != "" {
							builder.WriteString(text)
						}
					}
				}
			}
			return builder.String()
		default:
			return ""
		}
	}
	return ""
}

// ReviewMessageCommand 评审代码并给出反馈。
var ReviewMessageCommand = core.SlashCommand{
	SlashCommandDescription: core.SlashCommandDescription{
		Name:        "review",
		Description: "Review code and give feedback",
	},
	Run: func(ctx context.Context, sdk core.TntSDK) (<-chan *string, error) {
		out := make(chan *string, 32)
		go func() {
			defer close(out)
			yield := func(text string) bool {
				value := text
				select {
				case out <- &value:
					return true
				case <-ctx.Done():
					return false
				}
			}
			reviewText := strings.Replace(getLastUserHistory(sdk.History), "\\review", "", 1)
			content := reviewPrompt + " \r\n " + reviewText
			if sdk.LLM == nil {
				return
			}
			_, _ = sdk.LLM.StreamChat(ctx, []core.ChatMessage{{Role: "user", Content: content}}, nil, nil, func(chunk core.ChatMessage) error {
				yield(util.RenderChatMessage(chunk))
				return nil
			})
		}()
		return out, nil
	},
}
