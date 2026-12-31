// 插件命令加载器：已安装插件贡献的命令（命名空间 plugin:command），以及分发器
// 用的查找与输入拼装函数。
//
// 来源：extensions/cli/src/ui/commands/loaders/pluginCommands.ts
package loaders

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/plugins"
)

// PluginCommandLoader 加载插件命令。
type PluginCommandLoader struct{}

// Source 返回来源。
func (PluginCommandLoader) Source() CommandSource { return SourcePlugin }

// LoadCommands 返回已安装插件的命令。
func (PluginCommandLoader) LoadCommands(_ CommandLoadContext) ([]SlashCommand, error) {
	result := plugins.LoadAllPlugins()
	commands := make([]SlashCommand, 0, len(result.Commands))
	for _, command := range result.Commands {
		commands = append(commands, SlashCommand{
			Name:        command.Name,
			Description: command.Description,
			Category:    "assistant",
		})
	}
	for _, command := range plugins.TUICommands() {
		commands = append(commands, SlashCommand{
			Name:        command.Name,
			Description: command.Description,
			Category:    "assistant",
		})
	}
	return commands, nil
}

// FindPluginCommand 按名查找插件命令（大小写不敏感）。
func FindPluginCommand(name string) *plugins.PluginCommands {
	key := strings.ToLower(strings.TrimSpace(name))
	result := plugins.LoadAllPlugins()
	for i := range result.Commands {
		if strings.ToLower(result.Commands[i].Name) == key {
			command := result.Commands[i]
			return &command
		}
	}
	return nil
}

// BuildPluginCommandInput 把插件命令正文与参数拼成最终输入；插件命令是 markdown
// prompt，因此分发器把它当新输入转发而不是进程内执行。
func BuildPluginCommandInput(command plugins.PluginCommands, args []string) string {
	argument := strings.TrimSpace(strings.Join(args, " "))
	body := strings.TrimSpace(command.Content)
	if body == "" {
		return argument
	}
	if argument != "" {
		return body + "\n\n" + argument
	}
	return body
}
