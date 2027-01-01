// 内置斜杠命令规格表：名称与描述 key 来自共享注册表 core/commands/registry，
// CLI 只补上它无法知道的翻译后子命令文案。
//
// 来源：extensions/cli/src/ui/commands/builtins.ts
package commands

import (
	"github.com/linanwanttodo/TNT/internal/core/commands/registry"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// BuiltinCommandSpec 携带 i18n key 而非字面文本，locale 切换后重建列表即可生效。
type BuiltinCommandSpec struct {
	Name           string
	DescriptionKey string
	Subcommands    []SlashSubcommand
}

func toBuiltinCommandSpec(descriptor registry.CommandDescriptor) BuiltinCommandSpec {
	spec := BuiltinCommandSpec{
		Name:           descriptor.Name,
		DescriptionKey: descriptor.DescriptionKey,
	}
	if descriptor.Subcommands != nil {
		subcommands := make([]SlashSubcommand, 0, len(descriptor.Subcommands))
		for _, subcommand := range descriptor.Subcommands {
			subcommands = append(subcommands, SlashSubcommand{
				Name:        subcommand.Name,
				Description: subcommandDescription(descriptor.Name, subcommand),
			})
		}
		spec.Subcommands = subcommands
	}
	return spec
}

// cliOnlySlashCommands 是只存在于 CLI 的命令：处理器与工作区状态都在这个宿主里。
// `/checkpoint` 用 git 快照恢复 CLI 工作树，其他界面无对应能力。
var cliOnlySlashCommands = []BuiltinCommandSpec{
	{
		Name:           "checkpoint",
		DescriptionKey: "cmd.checkpoint",
		Subcommands: []SlashSubcommand{
			{Name: "list", Description: i18n.T("checkpoint.sub.list", nil)},
			{Name: "restore", Description: i18n.T("checkpoint.sub.restore", nil)},
		},
	},
	{Name: "status", DescriptionKey: "cmd.status"},
	{Name: "doctor", DescriptionKey: "cmd.doctor"},
	{Name: "goals", DescriptionKey: "cmd.goals"},
}

// BuiltinSlashCommands 是 CLI 内置命令规格表（TS 名 BUILTIN_SLASH_COMMANDS）。
var BuiltinSlashCommands = func() []BuiltinCommandSpec {
	specs := make([]BuiltinCommandSpec, 0, len(registry.BuiltinCommandDescriptors)+len(cliOnlySlashCommands))
	for _, descriptor := range registry.BuiltinCommandDescriptors {
		specs = append(specs, toBuiltinCommandSpec(descriptor))
	}
	return append(specs, cliOnlySlashCommands...)
}()

// RemoteModeSlashCommands 是远程模式可用的命令规格表。
var RemoteModeSlashCommands = func() []BuiltinCommandSpec {
	specs := make([]BuiltinCommandSpec, 0, len(registry.RemoteCommandDescriptors))
	for _, descriptor := range registry.RemoteCommandDescriptors {
		specs = append(specs, toBuiltinCommandSpec(descriptor))
	}
	return specs
}()

// ToSystemCommand 把规格转为系统命令对象（描述按当前 locale 翻译）。
func ToSystemCommand(spec BuiltinCommandSpec) SystemCommand {
	return SystemCommand{
		Name:        spec.Name,
		Description: i18n.T(spec.DescriptionKey, nil),
		Category:    "system",
		Subcommands: spec.Subcommands,
	}
}

// BuiltinDescriptionKeys 把内置命令名映射到描述 key。
var BuiltinDescriptionKeys = func() map[string]string {
	keys := make(map[string]string, len(BuiltinSlashCommands))
	for _, spec := range BuiltinSlashCommands {
		keys[spec.Name] = spec.DescriptionKey
	}
	return keys
}()

// TranslateCommandDescription 用翻译替换内置命令描述，自带文本的命令
// （插件、技能、prompt）保持原样。
func TranslateCommandDescription(command SlashCommand, keys map[string]string) SlashCommand {
	if keys == nil {
		keys = BuiltinDescriptionKeys
	}
	key, ok := keys[command.Name]
	if !ok || key == "" {
		return command
	}
	command.Description = i18n.T(key, nil)
	return command
}
