// 本地命令加载器：工作区与用户目录下的 markdown 提示命令，及 TS 侧的同名再导出。
//
// 来源：extensions/cli/src/ui/commands/loaders/localCommandLoader.ts
package loaders

import clicommands "github.com/linanwanttodo/TNT/internal/cli/commands"

// 再导出（对应 TS 的 export { buildLocalCommandInput, ... }）。
type (
	LocalCommandFile = clicommands.LocalCommandFile
	LocalCommandRoot = clicommands.LocalCommandRoot
)

// BuildLocalCommandInput 转发到 cli/commands。
func BuildLocalCommandInput(command clicommands.LocalCommandFile, args []string) string {
	return clicommands.BuildLocalCommandInput(command, args)
}

// FindLocalCommand 转发到 cli/commands。
func FindLocalCommand(name, cwd string) *clicommands.LocalCommandFile {
	return clicommands.FindLocalCommand(name, cwd)
}

// LoadLocalCommandFiles 转发到 cli/commands。
func LoadLocalCommandFiles(cwd string) []clicommands.LocalCommandFile {
	return clicommands.LoadLocalCommandFiles(cwd)
}

// LocalCommandRoots 转发到 cli/commands。
func LocalCommandRoots(cwd string) []clicommands.LocalCommandRoot {
	return clicommands.LocalCommandRoots(cwd)
}

// LocalCommandLoader 加载本地 markdown 命令。
type LocalCommandLoader struct{}

// Source 返回来源。
func (LocalCommandLoader) Source() CommandSource { return SourceLocal }

// LoadCommands 返回启用中的本地命令。
func (LocalCommandLoader) LoadCommands(_ CommandLoadContext) ([]SlashCommand, error) {
	files := clicommands.LoadLocalCommandFiles("")
	commands := make([]SlashCommand, 0, len(files))
	for _, command := range files {
		if !command.Enabled {
			continue
		}
		commands = append(commands, SlashCommand{
			Name:        command.Name,
			Description: command.Description,
			Category:    "assistant",
		})
	}
	return commands, nil
}
