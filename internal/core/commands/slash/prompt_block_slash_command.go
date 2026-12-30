// config.yaml prompt 块转斜杠命令。
//
// 来源：core/commands/slash/promptBlockSlashCommand.ts
package slash

import (
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

// ConvertPromptBlockToSlashCommand 把 config-yaml Prompt 块转换为斜杠命令。
func ConvertPromptBlockToSlashCommand(prompt schemas.Prompt) core.SlashCommandWithSource {
	description := ""
	if prompt.Description != nil {
		description = *prompt.Description
	}
	sourceFile := ""
	if prompt.SourceFile != nil {
		sourceFile = *prompt.SourceFile
	}
	return core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        prompt.Name,
			Description: description,
			Prompt:      prompt.Prompt,
		},
		Source:     "yaml-prompt-block",
		SourceFile: sourceFile,
	}
}
