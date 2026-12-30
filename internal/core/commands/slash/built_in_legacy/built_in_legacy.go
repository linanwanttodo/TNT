// 旧版内置斜杠命令表与按描述查找（对应 built-in-legacy/index.ts）。
//
// 来源：core/commands/slash/built-in-legacy/index.ts
package built_in_legacy

import "github.com/linanwanttodo/TNT/internal/core"

var legacyBuiltInSlashCommands = []core.SlashCommand{
	ShareSlashCommand,
	GenerateTerminalCommand,
	HttpSlashCommand,
	CommitMessageCommand,
	ReviewMessageCommand,
	OnboardSlashCommand,
}

// GetAllLegacyBuiltInSlashCommands 返回全部旧版内置斜杠命令。
func GetAllLegacyBuiltInSlashCommands() []core.SlashCommand {
	return legacyBuiltInSlashCommands
}

// GetLegacyBuiltInSlashCommandFromDescription 按描述里的名字查找命令，
// 并把描述中的 params/description 覆盖进去，来源标记为 built-in-legacy。
func GetLegacyBuiltInSlashCommandFromDescription(desc core.SlashCommandDescription) (*core.SlashCommandWithSource, bool) {
	for _, command := range legacyBuiltInSlashCommands {
		if command.Name != desc.Name {
			continue
		}
		description := desc.Description
		if description == "" {
			description = command.Description
		}
		return &core.SlashCommandWithSource{
			SlashCommandDescription: core.SlashCommandDescription{
				Name:        command.Name,
				Description: description,
				Prompt:      command.Prompt,
				Params:      desc.Params,
			},
			Run:    command.Run,
			Source: "built-in-legacy",
		}, true
	}
	return nil, false
}
