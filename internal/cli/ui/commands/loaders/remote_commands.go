// 远程模式命令加载器：只暴露远程模式可用的系统命令（exit/diff/apply）。
//
// 来源：extensions/cli/src/ui/commands/loaders/remoteCommands.ts
package loaders

import (
	"github.com/linanwanttodo/TNT/internal/core/commands/registry"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// RemoteCommandLoader 加载远程模式的系统命令。
type RemoteCommandLoader struct{}

// NewRemoteCommandLoader 创建远程命令加载器。
func NewRemoteCommandLoader() *RemoteCommandLoader { return &RemoteCommandLoader{} }

// Source 返回 "remote"。
func (RemoteCommandLoader) Source() CommandSource { return SourceRemote }

// LoadCommands 把远程命令描述符转为系统命令（与 REMOTE_MODE_SLASH_COMMANDS.map(toSystemCommand) 等价）。
func (RemoteCommandLoader) LoadCommands(_ CommandLoadContext) ([]SlashCommand, error) {
	descriptors := registry.RemoteCommandDescriptors
	commands := make([]SlashCommand, 0, len(descriptors))
	for _, descriptor := range descriptors {
		command := SlashCommand{
			Name:        descriptor.Name,
			Description: i18n.T(descriptor.DescriptionKey, nil),
			Category:    "system",
		}
		if descriptor.Subcommands != nil {
			subcommands := make([]SlashSubcommand, 0, len(descriptor.Subcommands))
			for _, subcommand := range descriptor.Subcommands {
				subcommands = append(subcommands, SlashSubcommand{
					Name:        subcommand.Name,
					Description: subcommandDescription(descriptor, subcommand),
				})
			}
			command.Subcommands = subcommands
		}
		commands = append(commands, command)
	}
	return commands, nil
}
