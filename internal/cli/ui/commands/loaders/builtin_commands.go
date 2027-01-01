// 内置命令加载器：把共享注册表（core/commands/registry）里的内置命令转成
// 系统斜杠命令，并给 /skills 补上已安装技能名作为可补全子命令。
//
// 来源：extensions/cli/src/ui/commands/loaders/builtinCommands.ts
//
// loaders 包承载命令来源类型（SlashCommand / CommandLoader / CommandLoadContext），
// 因为 commands 包的分发器会导入 loaders，反向导入会形成循环；commands/types.go
// 用类型别名直接复用这里的定义。
package loaders

import (
	"github.com/linanwanttodo/TNT/internal/core/commands/registry"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

// CommandSource 是斜杠命令来源；顺序即解析器使用的优先级（先声明者不被后者覆盖）。
type CommandSource = string

const (
	SourceBuiltin CommandSource = "builtin"
	SourceRemote  CommandSource = "remote"
	SourcePrompt  CommandSource = "prompt"
	SourceRule    CommandSource = "rule"
	SourceLocal   CommandSource = "local"
	SourceSkill   CommandSource = "skill"
	SourcePlugin  CommandSource = "plugin"
)

// SlashSubcommand 是父命令后的固定 token。
type SlashSubcommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// SlashCommand 是一个可解析的斜杠命令（对应 TS 的 SlashCommand）。
type SlashCommand struct {
	Name         string            `json:"name"`
	Description  string            `json:"description"`
	Category     string            `json:"category"`
	Subcommands  []SlashSubcommand `json:"subcommands,omitempty"`
	Source       CommandSource     `json:"source,omitempty"`
	InputHint    string            `json:"inputHint,omitempty"`
	RunsDirectly bool              `json:"runsDirectly,omitempty"`
}

// CommandLoadContext 是加载命令时的上下文。
type CommandLoadContext struct {
	Assistant    sdk.AssistantConfig
	IsRemoteMode bool
}

// CommandLoader 是一个命令来源。
type CommandLoader interface {
	Source() CommandSource
	LoadCommands(context CommandLoadContext) ([]SlashCommand, error)
}

// LoadedCommandSet 是一个来源加载出的命令集合。
type LoadedCommandSet struct {
	Source   CommandSource
	Commands []SlashCommand
}

// subcommandDescription 解析子命令描述：i18n key 优先，其次字面文本；
// `/language` 的子命令名是 locale 名，标签由 CLI 自己持有。
func subcommandDescription(parent registry.CommandDescriptor, subcommand registry.CommandSubcommand) string {
	if subcommand.DescriptionKey != "" {
		return i18n.T(subcommand.DescriptionKey, nil)
	}
	if subcommand.Description != "" {
		return subcommand.Description
	}
	if parent.Name == "language" {
		for _, locale := range i18n.Locales {
			if string(locale) == subcommand.Name {
				return i18n.LocaleLabels[locale]
			}
		}
	}
	return ""
}

// BuiltinCommandLoader 加载系统内置命令。
type BuiltinCommandLoader struct{}

// Source 返回来源。
func (BuiltinCommandLoader) Source() CommandSource { return SourceBuiltin }

// builtinSlashCommandSpecs 复刻 commands/builtins.go 的 BUILTIN_SLASH_COMMANDS：
// 共享注册表描述符加 CLI 专有的 /checkpoint。
func builtinSlashCommandSpecs() []SlashCommand {
	commands := make([]SlashCommand, 0, len(registry.BuiltinCommandDescriptors)+1)
	for _, descriptor := range registry.BuiltinCommandDescriptors {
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
	commands = append(commands, SlashCommand{
		Name:        "checkpoint",
		Description: i18n.T("cmd.checkpoint", nil),
		Category:    "system",
		Subcommands: []SlashSubcommand{
			{Name: "list", Description: i18n.T("checkpoint.sub.list", nil)},
			{Name: "restore", Description: i18n.T("checkpoint.sub.restore", nil)},
		},
	})
	commands = append(commands,
		SlashCommand{Name: "status", Description: i18n.T("cmd.status", nil), Category: "system"},
		SlashCommand{Name: "doctor", Description: i18n.T("cmd.doctor", nil), Category: "system"},
		SlashCommand{Name: "goals", Description: i18n.T("cmd.goals", nil), Category: "system"},
	)
	return commands
}

// LoadCommands 返回内置命令；/plugins 与 /skills 直接运行，/skills 追加已安装技能名。
func (BuiltinCommandLoader) LoadCommands(_ CommandLoadContext) ([]SlashCommand, error) {
	commands := builtinSlashCommandSpecs()
	// 选择器/面板在裸命令上直接打开；子命令仍是合法路径，但精确命令名上回车不能下钻列表。
	for i := range commands {
		switch commands[i].Name {
		case "plugins", "skills", "effort", "language":
			commands[i].RunsDirectly = true
		}
	}
	// `/skills` 现在是内置描述符（list/enable/disable），补全仍在动词后提供已安装
	// 技能名，让 `/skills <name>` 可发现；技能加载器不再声明父命令，这里合流。
	for i := range commands {
		if commands[i].Name != "skills" {
			continue
		}
		installed := utils.LoadMarkdownSkills().Skills
		for _, skill := range installed {
			if skill.Enabled != nil && !*skill.Enabled {
				continue
			}
			commands[i].Subcommands = append(commands[i].Subcommands, SlashSubcommand{
				Name:        utils.GetSkillSlashCommandName(skill),
				Description: skill.Description,
			})
		}
	}
	return commands, nil
}
