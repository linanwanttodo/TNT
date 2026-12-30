// 斜杠命令的公共类型：命令描述、加载上下文、加载器接口与冲突记录。
// 命令来源（CommandSource）的顺序即解析优先级：先占用名字的来源
// 不会被后来的来源接管。类型定义放在 loaders 包以避免
// commands→loaders→commands 的导入环，这里用别名与 TS types.ts 对齐。
//
// 来源：extensions/cli/src/ui/commands/types.ts
package commands

import (
	"github.com/linanwanttodo/TNT/internal/cli/ui/commands/handlers"
	"github.com/linanwanttodo/TNT/internal/cli/ui/commands/loaders"
	"github.com/linanwanttodo/TNT/internal/core/commands/registry"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// SlashSubcommand 是父命令后的固定 token（`/parent token`）。
type SlashSubcommand = loaders.SlashSubcommand

// SlashCommand 是一个可用的斜杠命令。
type SlashCommand = loaders.SlashCommand

// SystemCommand 是分类固定为 system 的斜杠命令。
type SystemCommand = loaders.SlashCommand

// SlashCommandResult 是命令执行结果。定义在 handlers 包以避免 handlers→commands
// 的导入环，这里用别名让它与 types.ts 的 SlashCommandResult 一一对应：
// Output 是终端输出，LocalOnly 表示只展示给终端、不进入对话历史。
type SlashCommandResult = handlers.SlashCommandResult

// CommandHandler 是斜杠命令处理器的签名。
type CommandHandler = handlers.CommandHandler

// CommandSource 表示命令来源；取值顺序即解析优先级。
type CommandSource = loaders.CommandSource

// CommandSource 取值，与 TS 的 CommandSource 联合类型一致。
const (
	CommandSourceBuiltin CommandSource = loaders.SourceBuiltin
	CommandSourceRemote  CommandSource = loaders.SourceRemote
	CommandSourcePrompt  CommandSource = loaders.SourcePrompt
	CommandSourceRule    CommandSource = loaders.SourceRule
	CommandSourceLocal   CommandSource = loaders.SourceLocal
	CommandSourceSkill   CommandSource = loaders.SourceSkill
	CommandSourcePlugin  CommandSource = loaders.SourcePlugin
)

// CommandLoadContext 是加载器加载命令时的上下文。
type CommandLoadContext = loaders.CommandLoadContext

// CommandLoader 是每个命令来源实现的加载器接口。
type CommandLoader = loaders.CommandLoader

// LoadedCommandSet 是一个来源加载出的命令集合。
type LoadedCommandSet = loaders.LoadedCommandSet

// CommandConflict 表示一个名字被多个来源争用；winner 是首次认领者。
type CommandConflict struct {
	Name   string                 `json:"name"`
	Winner CommandSource          `json:"winner"`
	Losers []CommandConflictLoser `json:"losers"`
}

// CommandConflictLoser 是被拒绝的命令及其来源。
type CommandConflictLoser struct {
	Source  CommandSource `json:"source"`
	Command SlashCommand  `json:"command"`
}

// subcommandDescription 解析子命令描述：优先 i18n key，其次字面文本；
// `/language` 的子命令名是 locale 名，其标签由 CLI 自己持有。
func subcommandDescription(parentName string, subcommand registry.CommandSubcommand) string {
	if subcommand.DescriptionKey != "" {
		return i18n.T(subcommand.DescriptionKey, nil)
	}
	if subcommand.Description != "" {
		return subcommand.Description
	}
	if parentName == "language" {
		for _, locale := range i18n.Locales {
			if string(locale) == subcommand.Name {
				return i18n.LocaleLabels[locale]
			}
		}
	}
	return ""
}
