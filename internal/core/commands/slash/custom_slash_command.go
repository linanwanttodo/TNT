// 自定义 JSON 命令转斜杠命令。
//
// 来源：core/commands/slash/customSlashCommand.ts
package slash

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ConvertCustomCommandToSlashCommand 把自定义命令转换为带来源的斜杠命令。
func ConvertCustomCommandToSlashCommand(customCommand core.CustomCommand) core.SlashCommandWithSource {
	commandName := customCommand.Name
	if strings.HasPrefix(commandName, "/") {
		commandName = commandName[1:]
	}
	return core.SlashCommandWithSource{
		SlashCommandDescription: core.SlashCommandDescription{
			Name:        commandName,
			Description: customCommand.Description,
			Prompt:      customCommand.Prompt,
		},
		Source:     "json-custom-command",
		SourceFile: customCommand.SourceFile,
	}
}
