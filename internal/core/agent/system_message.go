// 系统提示词装配入口（两个宿主共享的规则材料）：记忆层、markdown 规则、
// config.yaml 规则与 RTK 指引，再交给 prompt 包组装成系统提示词。
//
// 来源：core/agent/systemMessage.ts
package agent

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/settings"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// 重新导出 prompt 包的斜杠面（对应 TS 的 export { ... } from "../prompt/systemMessage.js"）。
var (
	BuildOutputStyleSection         = prompt.BuildOutputStyleSection
	SystemSectionMarkers            = prompt.SystemSectionMarkers
	DescribeSystemMessageChange     = prompt.DescribeSystemMessageChange
	DescribeSystemMessageTextChange = prompt.DescribeSystemMessageTextChange
	JoinSystemMessageSections       = prompt.JoinSystemMessageSections
	SplitSystemMessageBySections    = prompt.SplitSystemMessageBySections
	FormatGitStatus                 = prompt.FormatGitStatus
	RulesPreamble                   = prompt.RulesPreamble
	SectionRegistry                 = prompt.SectionRegistry()
)

// SystemMessageSection 与 RuleSource 是 prompt 包同名类型的别名。
type (
	SystemMessageSection = prompt.SystemMessageSection
	RuleSource           = prompt.RuleSource
)

// SSHSession 是活动 SSH 会话的最小信息。
type SSHSession struct {
	Destination string
	RemoteRoot  string
	RemoteCwd   string
}

// Team 是活动团队的标识信息。
type Team struct {
	Name string
}

// SystemMessageHost 提供尚未落盘的跨批次依赖（服务容器、会话、团队、插件、SSH）。
// 零值表示这些来源当前不可用（与 TS 中服务容器未初始化时一致）。
type SystemMessageHost struct {
	// ActiveModelIdentity 返回当前会话回答问题的模型身份。
	ActiveModelIdentity func() (model, provider string, ok bool)
	// ActiveSSHSession 返回当前 SSH 会话（没有时返回 nil）。
	ActiveSSHSession func() *SSHSession
	// SessionActiveTeam 返回会话的活动团队名。
	SessionActiveTeam func() string
	// SessionGoal 返回会话目标。
	SessionGoal func() string
	// SessionOutputStyle 返回会话级输出风格名。
	SessionOutputStyle func() string
	// GetTeam 按名字与工作区读取团队。
	GetTeam func(name, cwd string) *Team
	// OutputStyles 返回已安装插件的输出风格。
	OutputStyles func() []prompt.OutputStyleText
	// SelectForcedOutputStyle 选择配置强制指定的输出风格。
	SelectForcedOutputStyle func(styles []prompt.OutputStyleText) *prompt.OutputStyleText
	// SessionFullMode 报告当前会话是否开启全量工具与完整提示。
	SessionFullMode func() bool
}

var systemMessageHost SystemMessageHost

// SetSystemMessageHost 注入宿主的跨批次依赖实现。
func SetSystemMessageHost(host SystemMessageHost) {
	systemMessageHost = host
}

func activeModelIdentity() (string, string) {
	if systemMessageHost.ActiveModelIdentity == nil {
		return "", ""
	}
	model, provider, ok := systemMessageHost.ActiveModelIdentity()
	if !ok {
		return "", ""
	}
	return model, provider
}

func getActiveSSHSession() *SSHSession {
	if systemMessageHost.ActiveSSHSession == nil {
		return nil
	}
	return systemMessageHost.ActiveSSHSession()
}

func getSessionActiveTeam() string {
	if systemMessageHost.SessionActiveTeam == nil {
		return ""
	}
	return systemMessageHost.SessionActiveTeam()
}

func getSessionGoal() string {
	if systemMessageHost.SessionGoal == nil {
		return ""
	}
	return systemMessageHost.SessionGoal()
}

func getSessionOutputStyle() string {
	if systemMessageHost.SessionOutputStyle == nil {
		return ""
	}
	return systemMessageHost.SessionOutputStyle()
}

// EnvironmentSection 返回带模型身份与可选 SSH 会话说明的环境块。
func EnvironmentSection() string {
	model, provider := activeModelIdentity()
	base := prompt.DefaultEnvironmentSection(util.WorkspaceRoot(context.Background()), prompt.EnvironmentSectionOptions{
		ModelIdentity: prompt.ModelIdentity{Model: model, Provider: provider},
	})
	ssh := getActiveSSHSession()
	if ssh == nil {
		return base
	}
	remoteRoot := ssh.RemoteRoot
	if remoteRoot == "" {
		remoteRoot = ssh.RemoteCwd
	}
	if remoteRoot == "" {
		remoteRoot = "~"
	}
	return base + "\n\nSSH session: " + ssh.Destination + " (remote root " + remoteRoot +
		"). Read, Write, Edit, MultiEdit, Glob and Search operate on the remote host through the shared SSH connection. Codebase indexing, embeddings, semantic search and language server tools are disabled in this session."
}

func selectOutputStyle(styles []prompt.OutputStyleText) *prompt.OutputStyleText {
	settingsStyle, _ := settings.ReadSettingsString("outputStyle", "", "")
	candidates := []struct {
		name   string
		source string
	}{
		{name: getSessionOutputStyle(), source: "session"},
		{name: settingsStyle, source: "settings"},
	}
	for _, candidate := range candidates {
		if candidate.name == "" {
			continue
		}
		for i := range styles {
			if styles[i].Name == candidate.name {
				selected := styles[i]
				return &selected
			}
		}
		util.SessionLog.Warn(fmt.Sprintf("Output style %s from %s is not installed; trying the next source", candidate.name, candidate.source))
	}
	if systemMessageHost.SelectForcedOutputStyle == nil {
		return nil
	}
	return systemMessageHost.SelectForcedOutputStyle(styles)
}

func memoryLayers(profile string) []prompt.RuleSource {
	if !utils.IsMemoryEnabled() {
		return nil
	}
	recall := utils.IsMemoryRecallEnabled()
	return MemoryRuleSources(MemorySectionsInput{
		Cwd:        util.WorkspaceRoot(context.Background()),
		Home:       util.Env.ContinueHome(),
		ActiveTeam: getSessionActiveTeam(),
		Goal:       getSessionGoal(),
		Profile:    profile,
		Recall:     &recall,
		MaxRecall:  utils.MemoryMaxRecall(),
	})
}

func activeTeamLeadBlock() string {
	activeTeamName := getSessionActiveTeam()
	if activeTeamName == "" || systemMessageHost.GetTeam == nil {
		return ""
	}
	activeTeam := systemMessageHost.GetTeam(activeTeamName, util.WorkspaceRoot(context.Background()))
	if activeTeam == nil {
		return ""
	}
	return fmt.Sprintf(
		"<context name=\"team-reception\" source=\"%s\">\n%s\n</context>",
		activeTeam.Name,
		i18n.T("agent.receptionistDiscipline", map[string]any{"team": activeTeam.Name}),
	)
}

func goalAlignmentBlock() string {
	goal := getSessionGoal()
	if goal == "" {
		return ""
	}
	return "<context name=\"goal-align\">\n" +
		i18n.T("agent.goalAlignmentLine", map[string]any{"goal": strings.TrimSpace(goal)}) +
		"\n</context>"
}

func autoConvokeBlock() string {
	enabled, ok := settings.ReadSettingsBoolean("team.autoConvoke", "", "")
	if !ok || !enabled {
		return ""
	}
	return "<context name=\"team-convoke\">\n" + i18n.T("agent.autoConvoke", nil) + "\n</context>"
}

func rtkGuidance() *string {
	home, _ := os.UserHomeDir()
	if binary := utils.FindRtkBinary(home, nil); binary != nil {
		guidance := utils.RTKGuidance
		return &guidance
	}
	return nil
}

func markdownRulesForPrompt() []prompt.RuleObject {
	rules := LoadMarkdownRulesWithMetadata()
	out := make([]prompt.RuleObject, 0, len(rules))
	for _, rule := range rules {
		sourceFile := ""
		if rule.SourceFile != nil {
			sourceFile = *rule.SourceFile
		}
		out = append(out, prompt.RuleObject{Rule: rule.Rule, Name: rule.Name, SourceFile: sourceFile})
	}
	return out
}

func collectRuleMaterial(additionalRules []string, profile string) []prompt.RuleSource {
	trailing := []prompt.RuleSource{}
	if goalBlock := goalAlignmentBlock(); goalBlock != "" {
		trailing = append(trailing, prompt.RuleSource{ID: "userRules:goal", Text: goalBlock})
	}
	if convokeBlock := autoConvokeBlock(); convokeBlock != "" {
		trailing = append(trailing, prompt.RuleSource{ID: "userRules:convoke", Text: convokeBlock})
	}
	if teamLeadBlock := activeTeamLeadBlock(); teamLeadBlock != "" {
		trailing = append(trailing, prompt.RuleSource{ID: "userRules:team", Text: teamLeadBlock})
	}

	return prompt.CollectSharedRuleSources(prompt.SharedRuleOptions{
		Cwd:             util.WorkspaceRoot(context.Background()),
		LeadingSources:  memoryLayers(profile),
		TrailingSources: trailing,
		AdditionalRules: additionalRules,
		ProcessRule:     config.ProcessRule,
		ConfigYamlRules: func() ([]string, error) { return GetConfigYamlRules(), nil },
		MarkdownRules:   markdownRulesForPrompt,
		RtkGuidance:     rtkGuidance(),
	})
}

// SharedRuleSourcesFor 返回两个宿主共享的规则材料；自己组装提示词的宿主
// 调用它而不手工搭建端口，新层才不会只在一个界面出现。
func SharedRuleSourcesFor(cwd, profile string) []prompt.RuleSource {
	return prompt.CollectSharedRuleSources(prompt.SharedRuleOptions{
		Cwd:             cwd,
		LeadingSources:  memoryLayers(profile),
		ProcessRule:     config.ProcessRule,
		ConfigYamlRules: func() ([]string, error) { return GetConfigYamlRules(), nil },
		MarkdownRules:   markdownRulesForPrompt,
		RtkGuidance:     rtkGuidance(),
	})
}

func pluginOutputStyles() []prompt.OutputStyleText {
	if systemMessageHost.OutputStyles == nil {
		return nil
	}
	return systemMessageHost.OutputStyles()
}

func sessionFullMode() bool {
	if systemMessageHost.SessionFullMode == nil {
		return false
	}
	return systemMessageHost.SessionFullMode()
}

func assemblyInput(mode permissions.PermissionMode, additionalRules []string, format *config.OutputFormat, headless bool, profile string) prompt.SystemMessageAssemblyInput {
	formatText := ""
	if format != nil {
		formatText = string(*format)
	}
	fullMode := sessionFullMode()
	return prompt.SystemMessageAssemblyInput{
		Mode:            string(mode),
		Format:          formatText,
		Headless:        headless,
		Profile:         profile,
		BaseText:        prompt.BasePromptTextForMode(utils.IsMemoryEnabled(), fullMode),
		EnvironmentText: EnvironmentSection(),
		OutputStyle:     selectOutputStyle(pluginOutputStyles()),
		RuleSources:     collectRuleMaterial(additionalRules, profile),
		FullMode:        fullMode,
	}
}

// BuildSystemMessageSections 组装本次系统提示词的全部段。
func BuildSystemMessageSections(mode permissions.PermissionMode, additionalRules []string, format *config.OutputFormat, headless bool, profile string) []prompt.SystemMessageSection {
	return prompt.BuildSystemMessageSections(assemblyInput(mode, additionalRules, format, headless, profile))
}

// ConstructSystemMessage 组装并拼接完整的系统提示词。
func ConstructSystemMessage(mode permissions.PermissionMode, additionalRules []string, format *config.OutputFormat, headless bool, profile string) string {
	return prompt.ConstructSystemMessage(assemblyInput(mode, additionalRules, format, headless, profile))
}
