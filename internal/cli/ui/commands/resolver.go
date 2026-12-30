// 命令解析器：把各来源加载出的命令集合压平成一张无重名的表，
// 并记录被拒绝的冲突。复用了 core 的注册表（首个认领获胜、大小写不敏感）。
//
// 来源：extensions/cli/src/ui/commands/resolver.ts
package commands

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/commands/registry"
)

// ResolvedCommandSet 是解析后的命令表与冲突列表。
type ResolvedCommandSet struct {
	Commands  []SlashCommand
	Conflicts []CommandConflict
}

// ResolveCommands 把已加载的命令集合合并成一张无重名的列表。
// 每个集合按加载顺序传入（即优先级顺序）；第一个占用某名字的来源保留它，
// 后来的同名声明记为冲突而不是静默遮蔽。
//
// 认领规则本身来自 core 的注册表（CreateCommandRegistry）：描述符只是注册表的
// 货币，这里把每个描述符映射回它原来的命令。原始队列按来源与小写名字分桶，
// 按相遇顺序消费：先 winner，再逐个 loser。
func ResolveCommands(sets []LoadedCommandSet) ResolvedCommandSet {
	originals := map[string][]SlashCommand{}
	contributions := make([]registry.CommandContribution, 0, len(sets))
	for _, set := range sets {
		descriptors := make([]registry.CommandDescriptor, 0, len(set.Commands))
		for _, command := range set.Commands {
			key := string(set.Source) + "\x00" + strings.ToLower(command.Name)
			originals[key] = append(originals[key], command)

			kind := registry.CommandKindPrompt
			if command.Category == "system" {
				kind = registry.CommandKindSystem
			}
			descriptor := registry.CommandDescriptor{
				Name:        command.Name,
				Description: command.Description,
				Kind:        kind,
				Source:      string(set.Source),
				ArgsHint:    command.InputHint,
			}
			if len(command.Subcommands) > 0 {
				descriptor.Subcommands = make([]registry.CommandSubcommand, 0, len(command.Subcommands))
				for _, subcommand := range command.Subcommands {
					descriptor.Subcommands = append(descriptor.Subcommands, registry.CommandSubcommand{
						Name:        subcommand.Name,
						Description: subcommand.Description,
					})
				}
			}
			descriptors = append(descriptors, descriptor)
		}
		contributions = append(contributions, registry.CommandContribution{
			Source:   string(set.Source),
			Commands: descriptors,
		})
	}

	reg := registry.CreateCommandRegistry(contributions)

	takeOriginal := func(descriptor registry.CommandDescriptor) SlashCommand {
		key := descriptor.Source + "\x00" + strings.ToLower(descriptor.Name)
		queue := originals[key]
		original := queue[0]
		if len(queue) == 1 {
			delete(originals, key)
		} else {
			originals[key] = queue[1:]
		}
		return original
	}

	commands := make([]SlashCommand, 0, len(reg.Commands))
	for _, descriptor := range reg.Commands {
		original := takeOriginal(descriptor)
		// 只喂入 CLI 来源，描述符的 source 必定是 CommandSource。
		original.Source = CommandSource(descriptor.Source)
		commands = append(commands, original)
	}

	conflicts := make([]CommandConflict, 0, len(reg.Conflicts))
	for _, conflict := range reg.Conflicts {
		losers := make([]CommandConflictLoser, 0, len(conflict.Losers))
		for _, descriptor := range conflict.Losers {
			losers = append(losers, CommandConflictLoser{
				Source:  CommandSource(descriptor.Source),
				Command: takeOriginal(descriptor),
			})
		}
		name := conflict.Name
		if len(losers) > 0 && losers[0].Command.Name != "" {
			// 争用名按第一个 loser 的原始拼写，与重构前一致；注册表给出的是小写。
			name = losers[0].Command.Name
		}
		conflicts = append(conflicts, CommandConflict{
			Name:   name,
			Winner: CommandSource(conflict.Winner.Source),
			Losers: losers,
		})
	}

	return ResolvedCommandSet{Commands: commands, Conflicts: conflicts}
}
