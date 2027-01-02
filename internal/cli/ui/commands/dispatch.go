// 斜杠命令分发：把输入解析成命令名与参数，依次查进程内处理器、助手 prompt、
// invokable rule、本地命令、技能、插件命令，未命中时按普通文本返回 nil。
//
// 来源：extensions/cli/src/ui/commands/dispatch.ts
//
// 同包并行线程契约（types.go / service.go / loaders）：
//   - SlashCommandResult 含 Output/NewInput/LocalOnly/Exit 等值字段；
//   - CommandHandler 为 func(args []string, assistant sdk.AssistantConfig) SlashCommandResult；
//   - GetAllSlashCommands(assistant sdk.AssistantConfig) []SlashCommand；
//   - loaders.FindPluginCommand(name string) *plugins.PluginCommands，
//     loaders.BuildPluginCommandInput(command plugins.PluginCommands, args []string) string。
package commands

import (
	"os"
	"strings"

	clicommands "github.com/linanwanttodo/TNT/internal/cli/commands"
	"github.com/linanwanttodo/TNT/internal/cli/ui/commands/handlers"
	"github.com/linanwanttodo/TNT/internal/cli/ui/commands/loaders"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core/commands/registry"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

var commandHandlers = handlers.CreateCommandHandlers()

// HandleSlashCommands 处理以 `/` 开头的输入；不是命令或无法匹配时返回 nil，
// 让调用方把输入当普通文本交给模型。
func HandleSlashCommands(input string, assistant sdk.AssistantConfig) *SlashCommandResult {
	// 只认第一个字符就是 `/` 的输入；裸 `/` 也返回 nil。
	parsed := registry.ParseSlashInput(input)
	if parsed == nil {
		return nil
	}

	// 解析器在 `/` 处截断名字，所以 `/usr/bin`、`/help/foo` 会被解析成名字加 `/...` 余量。
	// 旧实现按空白切分会把整段当名字、匹配不到后留作普通文本；保持这一行为，
	// 不要对 `/help/foo` 直接运行 `/help`。
	if len(input) > 1+len(parsed.Name) && input[1+len(parsed.Name)] == '/' {
		return nil
	}

	// 查找用输入原样大小写：处理器、prompt、rule 名区分大小写；
	// 大小写不敏感的来源（本地命令、技能、插件）在自己的 finder 或 normalizedName 里归一化。
	command := parsed.Name
	args := parsed.Args
	rawArgs := parsed.RawArgs

	telemetry.TelemetryServiceInstance.RecordSlashCommand(command)

	// `/skills:<name>`（以及输入法产生的全角冒号）直接指定一个技能，
	// 与 `/skills <name>` 走同一处理器。
	colon := strings.IndexAny(command, ":：")
	if colon > 0 {
		namespace := strings.ToLower(command[:colon])
		colonWidth := len(string([]rune(command[colon:])[0]))
		member := command[colon+colonWidth:]
		if (namespace == "skills" || namespace == "skill") && member != "" {
			if handler, ok := commandHandlers["skills"]; ok {
				result := handler([]string{member}, assistant)
				return &result
			}
		}
	}

	if handler, ok := commandHandlers[command]; ok {
		result := handler(args, assistant)
		return &result
	}

	if prompt, ok := findAssistantPrompt(assistant, command); ok {
		return &SlashCommandResult{NewInput: prompt + rawArgs}
	}

	if rule, ok := findInvokableRule(assistant, command); ok {
		return &SlashCommandResult{NewInput: rule + " " + rawArgs}
	}

	// Prompt 型 markdown 命令按新输入转发，与插件命令相同。
	rawArgList := []string{}
	if rawArgs != "" {
		rawArgList = []string{rawArgs}
	}
	cwd, _ := os.Getwd()
	localCommand := clicommands.FindLocalCommand(command, cwd)
	if localCommand != nil && localCommand.Enabled {
		return &SlashCommandResult{NewInput: clicommands.BuildLocalCommandInput(*localCommand, rawArgList)}
	}

	skillsResult := coreutils.LoadMarkdownSkills()
	enabledSkills := make([]coreutils.Skill, 0, len(skillsResult.Skills))
	for _, skill := range skillsResult.Skills {
		if skill.Enabled == nil || *skill.Enabled {
			enabledSkills = append(enabledSkills, skill)
		}
	}
	if len(enabledSkills) > 0 {
		for _, skill := range enabledSkills {
			if coreutils.GetSkillSlashCommandName(skill) == parsed.NormalizedName ||
				strings.ToLower(strings.TrimSpace(skill.Name)) == parsed.NormalizedName {
				return &SlashCommandResult{NewInput: cliutils.BuildSkillInvocationInput(skill.Name)}
			}
		}
	}

	if tuiCommand, ok := plugins.FindTUICommand(command); ok {
		output, err := tuiCommand.Run(rawArgList)
		if err != nil {
			return &SlashCommandResult{Output: err.Error(), LocalOnly: true}
		}
		return &SlashCommandResult{Output: output, LocalOnly: true}
	}

	pluginCommand := loaders.FindPluginCommand(command)
	if pluginCommand != nil {
		return &SlashCommandResult{NewInput: loaders.BuildPluginCommandInput(*pluginCommand, rawArgList)}
	}

	allCommands := GetAllSlashCommands(assistant)
	hasMatches := false
	for _, cmd := range allCommands {
		if strings.Contains(strings.ToLower(cmd.Name), parsed.NormalizedName) {
			hasMatches = true
			break
		}
	}
	if !hasMatches {
		return nil
	}

	return &SlashCommandResult{Output: i18n.T("common.slashUnknownCommand", map[string]any{"command": command})}
}

func findAssistantPrompt(assistant sdk.AssistantConfig, name string) (string, bool) {
	raw, ok := assistant["prompts"]
	if !ok {
		return "", false
	}
	for _, entry := range asAnySlice(raw) {
		prompt, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		if promptName, _ := prompt["name"].(string); promptName == name {
			text, _ := prompt["prompt"].(string)
			return text, true
		}
	}
	return "", false
}

func findInvokableRule(assistant sdk.AssistantConfig, name string) (string, bool) {
	raw, ok := assistant["rules"]
	if !ok {
		return "", false
	}
	for _, entry := range asAnySlice(raw) {
		rule, ok := entry.(map[string]any)
		if !ok {
			continue
		}
		invokable, _ := rule["invokable"].(bool)
		ruleName, _ := rule["name"].(string)
		if invokable && ruleName == name {
			text, _ := rule["rule"].(string)
			return text, true
		}
	}
	return "", false
}

// asAnySlice 把 map 配置里的列表值（[]any / []map[string]any）规整成 []any。
func asAnySlice(value any) []any {
	switch typed := value.(type) {
	case []any:
		return typed
	case []map[string]any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = item
		}
		return out
	default:
		return nil
	}
}
