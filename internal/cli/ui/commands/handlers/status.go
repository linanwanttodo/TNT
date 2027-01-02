// /status、/doctor、/goals 处理器：把会话/模型/权限/配置/版本状态列成清单，
// 复用 `tnt doctor` 的状态目录健康报告与 `tnt goals` 的自主目标管理。
//
// 来源：extensions/cli/src/ui/commands/handlers/status.ts
package handlers

import (
	"bytes"
	"os"
	"strconv"
	"strings"

	clicommands "github.com/linanwanttodo/TNT/internal/cli/commands"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/mcp"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/version"
)

func statusRow(label, value string) string {
	return "  " + cmdDim(padEndRunes(label, 14)) + " " + value
}

// HandleStatus 汇总当前模型、会话、工作区与权限状态。
func HandleStatus() SlashCommandResult {
	lines := []string{}

	modelName := ""
	provider := ""
	if services.Services.Model != nil {
		if state := services.Services.Model.GetState(); state.Model != nil {
			modelName = state.Model.Name
			if modelName == "" {
				modelName = state.Model.Model
			}
			provider = state.Model.Provider
		}
	}
	if modelName == "" {
		modelName = cmdDim("-")
	}
	lines = append(lines, statusRow(i18n.T("status.field.model", nil), cmdCyan(modelName)))
	if provider != "" {
		lines = append(lines, statusRow(i18n.T("status.field.provider", nil), provider))
	}
	if services.Services.Model != nil {
		effort := EffectiveReasoningDepth(services.Services.Model.GetState().Model)
		lines = append(lines, statusRow(i18n.T("status.field.effort", nil), effort))
	}

	sessionID := session.GetCurrentSessionID()
	if sessionID == "" {
		sessionID = cmdDim("-")
	}
	lines = append(lines, statusRow(i18n.T("status.field.session", nil), sessionID))

	cwd, _ := os.Getwd()
	lines = append(lines, statusRow(i18n.T("status.field.directory", nil), cwd))

	mode := ""
	if services.Services.ToolPermissions != nil {
		mode = string(services.Services.ToolPermissions.GetCurrentMode())
	}
	if mode == "" {
		mode = cmdDim("-")
	}
	lines = append(lines, statusRow(i18n.T("status.field.permissions", nil), mode))

	toolsMode := "tools.mode.core"
	if session.GetSessionFullMode() {
		toolsMode = "tools.mode.full"
	}
	lines = append(lines, statusRow(i18n.T("status.field.tools", nil), i18n.T(toolsMode, nil)))

	servers := mcp.LoadMcpJSONServers(cwd, true)
	lines = append(lines, statusRow(i18n.T("status.field.mcp", nil), strconv.Itoa(len(servers))))

	configPath := coreconfig.DefaultConfigPath()
	if state := services.Services.Config.GetState(); state.ConfigPath != nil && *state.ConfigPath != "" {
		configPath = *state.ConfigPath
	}
	lines = append(lines, statusRow(i18n.T("status.field.config", nil), configPath))
	lines = append(lines, statusRow(i18n.T("status.field.version", nil), version.Version))
	return SlashCommandResult{Output: strings.Join(lines, "\n"), OpenReport: true, ReportTitle: i18n.T("status.title", nil)}
}

// HandleDoctor 输出状态目录健康报告（只读）。
func HandleDoctor() SlashCommandResult {
	var written []string
	_, err := clicommands.DoctorCommand(clicommands.DoctorOptions{
		Write: func(text string) { written = append(written, text) },
	})
	if err != nil {
		return SlashCommandResult{Output: cmdRed(err.Error()), LocalOnly: true}
	}
	return SlashCommandResult{Output: strings.Join(written, "\n"), OpenReport: true, ReportTitle: i18n.T("doctor.title", nil)}
}

// HandleGoals 列出或管理自主目标（走 `tnt goals` 同一实现）。
func HandleGoals(args []string) SlashCommandResult {
	action := "list"
	rest := []string{}
	if len(args) > 0 {
		action = strings.ToLower(strings.TrimSpace(args[0]))
		rest = args[1:]
	}
	var stdout, stderr bytes.Buffer
	code := clicommands.GoalsCommandTo(action, rest, clicommands.GoalOptions{}, &stdout, &stderr)
	out := strings.TrimSpace(stdout.String())
	errText := strings.TrimSpace(stderr.String())
	if code != 0 && out == "" {
		out = errText
	} else if errText != "" {
		out = strings.TrimSpace(out + "\n" + errText)
	}
	if out == "" {
		out = cmdDim(i18n.T("goals.empty", nil))
	}
	return SlashCommandResult{Output: out, LocalOnly: true}
}
