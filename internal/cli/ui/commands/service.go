// 斜杠命令服务：加载各来源的命令，解决重名冲突，并提供查询与匹配。
// 来源可插拔：每个来源实现加载器接口，服务只负责加载与对账。
//
// 来源：extensions/cli/src/ui/commands/service.ts
package commands

import (
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/cli/ui/commands/loaders"
	"github.com/linanwanttodo/TNT/internal/core/util"
	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

// CommandServiceOptions 是命令服务的创建选项。
type CommandServiceOptions struct {
	IsRemoteMode bool
}

// createLoaders 返回内置模式或远程模式的加载器列表（顺序即优先级）。
func createLoaders(isRemoteMode bool) []CommandLoader {
	if isRemoteMode {
		return []CommandLoader{loaders.RemoteCommandLoader{}}
	}

	return []CommandLoader{
		loaders.BuiltinCommandLoader{},
		loaders.AssistantPromptLoader{},
		loaders.InvokableRuleLoader{},
		loaders.LocalCommandLoader{},
		loaders.SkillCommandLoader{},
		loaders.PluginCommandLoader{},
	}
}

// CommandService 持有解析后的命令表与冲突列表。
type CommandService struct {
	commands  []SlashCommand
	conflicts []CommandConflict
}

// CreateCommandService 加载并解析命令，对应 TS 的 CommandService.create。
// 单个来源加载失败只丢弃它自己的命令。
func CreateCommandService(assistant sdk.AssistantConfig, options ...CommandServiceOptions) *CommandService {
	isRemoteMode := false
	if len(options) > 0 {
		isRemoteMode = options[0].IsRemoteMode
	}
	context := CommandLoadContext{Assistant: assistant, IsRemoteMode: isRemoteMode}
	return createCommandService(createLoaders(isRemoteMode), context)
}

// createCommandService 用给定加载器构建服务，测试可注入替身加载器。
func createCommandService(loaderList []CommandLoader, context CommandLoadContext) *CommandService {
	sets := loadAllCommands(loaderList, context)
	resolved := ResolveCommands(sets)

	for _, conflict := range resolved.Conflicts {
		losers := make([]string, 0, len(conflict.Losers))
		for _, loser := range conflict.Losers {
			losers = append(losers, string(loser.Source))
		}
		util.Logger.Debug("Slash command name conflict", map[string]any{
			"name":   conflict.Name,
			"winner": string(conflict.Winner),
			"losers": losers,
		})
	}

	return &CommandService{commands: resolved.Commands, conflicts: resolved.Conflicts}
}

// loadAllCommands 并发加载全部来源；单个来源错误或 panic 只丢弃它自己的命令。
func loadAllCommands(loaderList []CommandLoader, context CommandLoadContext) []LoadedCommandSet {
	results := make([][]SlashCommand, len(loaderList))
	failed := make([]bool, len(loaderList))
	var wg sync.WaitGroup
	for index, loader := range loaderList {
		wg.Add(1)
		go func(index int, loader CommandLoader) {
			defer wg.Done()
			defer func() {
				if recovered := recover(); recovered != nil {
					util.Logger.Warn("Failed to load "+string(loader.Source())+" slash commands:", recovered)
					failed[index] = true
				}
			}()
			commands, err := loader.LoadCommands(context)
			if err != nil {
				util.Logger.Warn("Failed to load "+string(loader.Source())+" slash commands:", err)
				failed[index] = true
				return
			}
			results[index] = commands
		}(index, loader)
	}
	wg.Wait()

	sets := make([]LoadedCommandSet, 0, len(loaderList))
	for index, loader := range loaderList {
		commands := results[index]
		if failed[index] || commands == nil {
			commands = []SlashCommand{}
		}
		sets = append(sets, LoadedCommandSet{Source: loader.Source(), Commands: commands})
	}
	return sets
}

// GetCommands 返回全部已注册命令。
func (s *CommandService) GetCommands() []SlashCommand {
	return s.commands
}

// GetConflicts 返回名字冲突列表。
func (s *CommandService) GetConflicts() []CommandConflict {
	return s.conflicts
}

// Find 按名字（大小写不敏感、去首尾空白）查找命令。
func (s *CommandService) Find(name string) *SlashCommand {
	key := strings.ToLower(strings.TrimSpace(name))
	for index := range s.commands {
		if strings.ToLower(s.commands[index].Name) == key {
			return &s.commands[index]
		}
	}
	return nil
}

// Matches 返回名字包含查询串的命令（大小写不敏感子串匹配，与建议列表一致）。
func (s *CommandService) Matches(query string) []SlashCommand {
	key := strings.ToLower(strings.TrimSpace(query))
	matched := []SlashCommand{}
	for _, command := range s.commands {
		if strings.Contains(strings.ToLower(command.Name), key) {
			matched = append(matched, command)
		}
	}
	return matched
}

// GetAllSlashCommands 获取全部可用斜杠命令（含系统命令与助手 prompt）。
func GetAllSlashCommands(assistant sdk.AssistantConfig, options ...CommandServiceOptions) []SlashCommand {
	service := CreateCommandService(assistant, options...)
	return append([]SlashCommand{}, service.GetCommands()...)
}
