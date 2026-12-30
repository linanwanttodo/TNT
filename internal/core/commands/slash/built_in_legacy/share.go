// 旧版内置斜杠命令：把当前会话导出为 markdown。
//
// 来源：core/commands/slash/built-in-legacy/share.ts
package built_in_legacy

import (
	"context"
	"net/url"
	"path/filepath"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func fileURLToPath(fileURL string) string {
	parsed, err := url.Parse(fileURL)
	if err != nil || parsed.Scheme == "" {
		return fileURL
	}
	return filepath.FromSlash(parsed.Path)
}

// ShareSlashCommand 导出当前会话并返回保存目录提示。
var ShareSlashCommand = core.SlashCommand{
	SlashCommandDescription: core.SlashCommandDescription{
		Name:        "share",
		Description: "Export the current chat session to markdown",
	},
	Run: func(ctx context.Context, sdk core.TntSDK) (<-chan *string, error) {
		outputDir := ""
		if sdk.Params != nil {
			if value, ok := sdk.Params["outputDir"].(string); ok {
				outputDir = value
			}
		}
		// 把整个历史转成 markdown 再发给模型时使用 ChatMessage（非 history item）。
		history := sdk.History
		fileURL, err := util.ShareSession(ctx, sdk.IDE, history, outputDir)
		if err != nil {
			return nil, err
		}
		filePath := fileURLToPath(fileURL)
		outPath := filepath.Dir(filePath)
		message := "The session transcript has been saved to a markdown file at `" + outPath + "`."
		out := make(chan *string, 1)
		out <- &message
		close(out)
		return out, nil
	},
}
