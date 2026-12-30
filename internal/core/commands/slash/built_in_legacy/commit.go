// 旧版内置斜杠命令：为当前变更生成 commit message。
//
// 来源：core/commands/slash/built-in-legacy/commit.ts
package built_in_legacy

import (
	"context"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CommitMessageCommand 为已暂存/未暂存变更生成提交信息。
var CommitMessageCommand = core.SlashCommand{
	SlashCommandDescription: core.SlashCommandDescription{
		Name:        "commit",
		Description: "Generate a commit message for current changes",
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
			includeUnstaged := false
			if sdk.Params != nil {
				if value, ok := sdk.Params["includeUnstaged"].(bool); ok {
					includeUnstaged = value
				}
			}
			diff, err := sdk.IDE.GetDiff(ctx, includeUnstaged)
			if err != nil {
				return
			}
			if len(diff) == 0 {
				yield("No changes detected. Make sure you are in a git repository with current changes.")
				return
			}
			prompt := strings.Join(diff, "\n") + "\n\nGenerate a commit message for the above set of changes. First, give a single sentence, no more than 80 characters. Then, after 2 line breaks, give a list of no more than 5 short bullet points, each no more than 40 characters. Output nothing except for the commit message, and don't surround it in quotes."
			if sdk.LLM == nil {
				return
			}
			_, _ = sdk.LLM.StreamChat(ctx, []core.ChatMessage{{Role: "user", Content: prompt}}, nil, nil, func(chunk core.ChatMessage) error {
				yield(util.RenderChatMessage(chunk))
				return nil
			})
		}()
		return out, nil
	},
}
