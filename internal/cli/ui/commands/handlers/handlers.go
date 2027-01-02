// 进程内内置命令处理器映射：prompt、rule、skill、plugin 贡献的命令由分发器按名解析，
// 不在这里。文件同时放置 handlers 包内共用的小工具（ANSI 着色、JS 式数字解析）。
//
// 来源：extensions/cli/src/ui/commands/handlers/index.ts
//
// 同包并行线程契约：各 handler 文件导出 HandleXxx(args []string) SlashCommandResult
// （带可选 deps 的用可变参数），函数名与 TS 导出名一一对应。
package handlers

import (
	"strconv"
	"strings"

	clicommands "github.com/linanwanttodo/TNT/internal/cli/commands"
	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

// SlashCommandResult 是处理器返回结果（对应 TS types.ts 的 SlashCommandResult）。
// handlers 包不能导入 commands（commands 分发器要导入 handlers），所以结果结构在
// 本包定义，commands 侧逐字段转换；字段与 TS 接口一一对应。
type SlashCommandResult struct {
	Output                string `json:"output,omitempty"`
	NewInput              string `json:"newInput,omitempty"`
	LoadSessionID         string `json:"loadSessionId,omitempty"`
	DiffContent           string `json:"diffContent,omitempty"`
	LocalOnly             bool   `json:"localOnly,omitempty"`
	Exit                  bool   `json:"exit,omitempty"`
	Clear                 bool   `json:"clear,omitempty"`
	OpenModelSelector     bool   `json:"openModelSelector,omitempty"`
	OpenThinkingSelector  bool   `json:"openThinkingSelector,omitempty"`
	OpenMcpSelector       bool   `json:"openMcpSelector,omitempty"`
	OpenMcpMarketplace    bool   `json:"openMcpMarketplace,omitempty"`
	OpenPluginsBrowser    bool   `json:"openPluginsBrowser,omitempty"`
	OpenUsageScreen       bool   `json:"openUsageScreen,omitempty"`
	OpenSkillsBrowser     bool   `json:"openSkillsBrowser,omitempty"`
	OpenUpdateSelector    bool   `json:"openUpdateSelector,omitempty"`
	OpenSessionSelector   bool   `json:"openSessionSelector,omitempty"`
	OpenSubagentsSelector bool   `json:"openSubagentsSelector,omitempty"`
	OpenTreeSelector      bool   `json:"openTreeSelector,omitempty"`
	OpenTeamTasksSelector bool   `json:"openTeamTasksSelector,omitempty"`
	OpenJobsSelector      bool   `json:"openJobsSelector,omitempty"`
	OpenTaskBoard         bool   `json:"openTaskBoard,omitempty"`
	OpenExportSelector    bool   `json:"openExportSelector,omitempty"`
	OpenThemeSelector     bool   `json:"openThemeSelector,omitempty"`
	OpenLanguageSelector  bool   `json:"openLanguageSelector,omitempty"`
	OpenConfigSelector    bool   `json:"openConfigSelector,omitempty"`
	Compact               bool   `json:"compact,omitempty"`
	OpenReport            bool   `json:"openReport,omitempty"`
	ReportTitle           string `json:"reportTitle,omitempty"`
}

// CommandHandler 是进程内斜杠命令处理器的签名（对应 TS CommandHandler）。
// 用类型别名让 map[string]func(...) 与本类型互换。
type CommandHandler = func(args []string, assistant sdk.AssistantConfig) SlashCommandResult

// CreateCommandHandlers 返回内置命令名到处理器的映射。
func CreateCommandHandlers() map[string]CommandHandler {
	return map[string]CommandHandler{
		"help": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleHelp()
		},
		"clear": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return SlashCommandResult{Clear: true, Output: i18n.T("session.cleared", nil)}
		},
		"exit": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return SlashCommandResult{Exit: true, Output: i18n.T("session.goodbye", nil)}
		},
		"info": func([]string, sdk.AssistantConfig) SlashCommandResult {
			result := startup.HandleInfoSlashCommand()
			return SlashCommandResult{Exit: result.Exit, Output: result.Output}
		},
		"model": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return SlashCommandResult{OpenModelSelector: true}
		},
		"brief": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleBrief(args)
		},
		"effort": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleThink(args)
		},
		"vim": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleVim(args)
		},
		"debug": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleDebug()
		},
		"theme": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return SlashCommandResult{OpenThemeSelector: true}
		},
		"config": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleConfig(args)
		},
		"compact": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return SlashCommandResult{Compact: true}
		},
		"full": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleFull(args)
		},
		"checkpoint": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleCheckpoint(args)
		},
		"mcp": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleMcp(args)
		},
		"resume": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return SlashCommandResult{OpenSessionSelector: true}
		},
		"fork": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleFork()
		},
		"tree": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleTree()
		},
		"title": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleTitle(args)
		},
		"rename": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleTitle(args)
		},
		"goal": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleGoal(args)
		},
		"plugins": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandlePlugins(args)
		},
		"worktree": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleWorktree(args)
		},
		"output-style": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleOutputStyle(args)
		},
		"meeting": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleMeeting(args)
		},
		"peer": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandlePeerCommand(args)
		},
		"loop": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleLoop(args)
		},
		"ide": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleIdeCommand(args)
		},
		"lsp": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleLsp(args)
		},
		"profile": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleProfile(args)
		},
		"plan": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandlePlan(args)
		},
		"diagnostics": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleDiagnostics(args)
		},
		"index": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleIndex(args)
		},
		"init": func(args []string, assistant sdk.AssistantConfig) SlashCommandResult {
			result := clicommands.HandleInit(args, assistant)
			return SlashCommandResult{NewInput: result.NewInput}
		},
		"update": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return SlashCommandResult{OpenUpdateSelector: true}
		},
		"jobs": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleJobs()
		},
		"tasks": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleTaskBoard()
		},
		"cost": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleCost()
		},
		"usage": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleUsage()
		},
		"ssh": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleSsh(args)
		},
		"todos": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleTodos()
		},
		"skills": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleSkills(args)
		},
		"manual": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleManual(args)
		},
		"import-skill": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleImportSkill(args)
		},
		"sessions": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleSessions()
		},
		"subagents": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleSubagents()
		},
		"workflow": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleWorkflow(args)
		},
		"workflows": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleWorkflows()
		},
		"back": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleBackToParent()
		},
		"parent": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleBackToParent()
		},
		"export": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleExport(args)
		},
		"import": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleImport(args)
		},
		"language": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleLanguage(args)
		},
		"context": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleContext(args)
		},
		"permissions": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandlePermissions(args)
		},
		"memory": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleMemory(args)
		},
		"hooks": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleHooks(args)
		},
		"agents": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleAgents(args)
		},
		"status": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleStatus()
		},
		"doctor": func([]string, sdk.AssistantConfig) SlashCommandResult {
			return HandleDoctor()
		},
		"goals": func(args []string, _ sdk.AssistantConfig) SlashCommandResult {
			return HandleGoals(args)
		},
	}
}

// firstDeps 对应 TS 的可选 deps 参数：未传时用零值。
func firstDeps(deps []ManagementDeps) ManagementDeps {
	if len(deps) > 0 {
		return deps[0]
	}
	return ManagementDeps{}
}

// cmdAnsi 对应 chalk 的彩色文本（打开码 + 文本 + 关闭码）。
func cmdAnsi(code, resetCode, text string) string {
	return "\x1b[" + code + "m" + text + "\x1b[" + resetCode + "m"
}

func cmdBold(text string) string   { return cmdAnsi("1", "22", text) }
func cmdDim(text string) string    { return cmdAnsi("2", "22", text) }
func cmdCyan(text string) string   { return cmdAnsi("36", "39", text) }
func cmdGreen(text string) string  { return cmdAnsi("32", "39", text) }
func cmdRed(text string) string    { return cmdAnsi("31", "39", text) }
func cmdYellow(text string) string { return cmdAnsi("33", "39", text) }
func cmdWhite(text string) string  { return cmdAnsi("37", "39", text) }

// jsParseInt 复刻 JS 的 parseInt(str, 10)：跳过前导空白，取最长数字前缀。
func jsParseInt(raw string) (int, bool) {
	trimmed := strings.TrimLeft(raw, " \t\n\r\f\v")
	sign := 1
	if strings.HasPrefix(trimmed, "-") {
		sign = -1
		trimmed = trimmed[1:]
	} else if strings.HasPrefix(trimmed, "+") {
		trimmed = trimmed[1:]
	}
	end := 0
	for end < len(trimmed) && trimmed[end] >= '0' && trimmed[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0, false
	}
	value, err := strconv.Atoi(trimmed[:end])
	if err != nil {
		return 0, false
	}
	return sign * value, true
}
