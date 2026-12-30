// 在客户端生成一份示例 assistant 配置（new-config[-N].yaml）并打开。
// 来源：core/config/createNewAssistantFile.ts
package config

import (
	"context"
	"errors"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core"
)

// DefaultAssistantFile 是生成文件的模板内容（与 TS 模板字符串逐字节一致）。
const DefaultAssistantFile = `# This is an example configuration file
# To learn more, see the full config.yaml reference: https://github.com/linanwanttodo/TNT/blob/main/docs/reference.mdx

name: Example Config

# Define which models can be used
# https://github.com/linanwanttodo/TNT/blob/main/docs/cli/models.mdx
models:
  - name: my gpt-5
    provider: openai
    model: gpt-5
    apiKey: YOUR_OPENAI_API_KEY_HERE
  - name: qwen2.5-coder 7b
    provider: ollama
    model: qwen2.5-coder:7b
    roles:
      - apply
      - autocomplete
      - chat
      - edit
  - name: Claude 4 Sonnet
    provider: anthropic
    model: claude-sonnet-4-20250514
    apiKey: ${{ secrets.ANTHROPIC_API_KEY }}
    roles:
      - chat
      - edit
      - apply
    # Optional: declare the window/output cap for any model; unset, the
    # catalogue value or the shared unknown-model default applies.
    # contextLength: 1000000
    # maxTokens: 128000
    capabilities:
      - tool_use
      - image_input
`

// CreateNewAssistantFile 在第一个工作区的 .tnt/agents（或 assistantPath）下
// 写入不覆盖已有文件的新配置并打开它。
func CreateNewAssistantFile(ctx context.Context, ide core.IDE, assistantPath *string) error {
	workspaceDirs, err := ide.GetWorkspaceDirs(ctx)
	if err != nil {
		return err
	}
	if len(workspaceDirs) == 0 {
		return errors.New("No workspace directories found. Make sure you've opened a folder in your IDE.")
	}
	baseDir := ".tnt/agents"
	if assistantPath != nil {
		baseDir = *assistantPath
	}
	baseDirURI := joinPathsToUri(workspaceDirs[0], baseDir)

	counter := 0
	var assistantFileURI string
	for {
		suffix := ""
		if counter > 0 {
			suffix = fmt.Sprintf("-%d", counter)
		}
		assistantFileURI = joinPathsToUri(baseDirURI, "new-config"+suffix+".yaml")
		counter++
		exists, err := ide.FileExists(ctx, assistantFileURI)
		if err != nil {
			return err
		}
		if !exists {
			break
		}
	}

	if err := ide.WriteFile(ctx, assistantFileURI, DefaultAssistantFile); err != nil {
		return err
	}
	return ide.OpenFile(ctx, assistantFileURI)
}
