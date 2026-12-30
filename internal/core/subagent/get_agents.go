// 可派发 agent 的统一解析：ModelService（配置的 agent 与内置角色，配置条目优先）→
// 活动团队的成员 → 插件 agent（plugin:name）。插件 agent 以 no-writes 运行，
// 因为其来源无法保证它会做什么。
//
// 来源：core/subagent/get-agents.ts
package subagent

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ChatOptions 是模型条目的聊天选项（TS 的 AgentChatOptions 最小镜像）。
type ChatOptions struct {
	BaseSystemMessage string
}

// SubAgentModel 是一个模型条目。
type SubAgentModel struct {
	Name        string
	Model       string
	ChatOptions *ChatOptions
}

// ModelServiceState 是服务层的模型状态最小镜像。
type ModelServiceState struct {
	Model  *SubAgentModel
	LLMAPI any
	// SubagentModels 是配置为可派发的模型条目（ModelService.getSubagentModels 的镜像）。
	SubagentModels []*ModelServiceState
}

// TeamMember 是团队名册成员。
type TeamMember struct {
	Name          string
	SystemMessage string
	BuiltInRef    string
	Restriction   *SubagentRestriction
	DeniedTools   []string
	Model         string
}

// TeamDefinition 是团队名册定义。
type TeamDefinition struct {
	Name    string
	Members []TeamMember
}

// PluginAgent 是插件提供的 agent。
type PluginAgent struct {
	Name    string
	Content string
}

// LoadPluginAgents 是插件加载器缝；默认无插件。
var LoadPluginAgents = func() ([]PluginAgent, error) { return nil, nil }

// GetSubagent 按名字查找配置的子 agent 模型状态。
func GetSubagent(modelState *ModelServiceState, name string) *ModelServiceState {
	if modelState == nil {
		return nil
	}
	for _, candidate := range modelState.SubagentModels {
		if candidate != nil && candidate.Model != nil && candidate.Model.Name == name {
			return candidate
		}
	}
	return nil
}

// DispatchableAgent 是统一形状的可派发 agent。
type DispatchableAgent struct {
	SystemMessage  string
	Restriction    *SubagentRestriction
	DeniedTools    []string
	AllowedTools   []string
	PermissionMode *permissions.PermissionMode
	MaxTurns       *int
	Skills         []string
	Background     *bool
	Isolation      *string
	// Model 是名册指定的模型（未解析），派发时按配置解析，找不到回落会话模型。
	Model *string
	Kind  string // model | team | plugin | markdown
}

func pluginAgentByName(name string) *PluginAgent {
	agents, err := LoadPluginAgents()
	if err != nil {
		util.GetLogger().Warn("Failed to load plugin agents:", err)
		return nil
	}
	for i := range agents {
		if agents[i].Name == name {
			return &agents[i]
		}
	}
	return nil
}

func stringPtr(v string) *string { return &v }

func stringSliceCopy(values []string) []string {
	if values == nil {
		return nil
	}
	return append([]string{}, values...)
}

// ResolveDispatchableAgent 解析派发链能够运行的任意名字。
// 查找顺序：ModelService（配置 agent 与内置角色）→ markdown agent → 活动团队成员 → 插件 agent。
func ResolveDispatchableAgent(name string, modelState *ModelServiceState, activeTeam *TeamDefinition) *DispatchableAgent {
	if configured := GetSubagent(modelState, name); configured != nil {
		// 内置角色经 ModelService 作为合成模型条目运行，但其收窄规则在注册表里；
		// 执行器以前按名字重新查，这里直接带上。
		builtIn := BuiltInAgentByName(name)
		if builtIn != nil && !IsSubagentEnabled(SubagentStateKey("builtin", builtIn.Name)) {
			return nil
		}
		systemMessage := ""
		if configured.Model != nil && configured.Model.ChatOptions != nil {
			systemMessage = configured.Model.ChatOptions.BaseSystemMessage
		}
		agent := &DispatchableAgent{SystemMessage: systemMessage, Kind: "model"}
		if builtIn != nil {
			restriction := builtIn.Restriction
			agent.Restriction = &restriction
			agent.DeniedTools = stringSliceCopy(builtIn.DeniedTools)
		}
		return agent
	}

	// markdown agent 是操作者拥有的文件，位于配置 agent 与团队成员之间。
	if markdownAgent := FindMarkdownAgent(name, ""); markdownAgent != nil {
		if !MarkdownAgentIsEnabled(markdownAgent) {
			return nil
		}
		agent := &DispatchableAgent{
			SystemMessage: markdownAgent.SystemMessage,
			DeniedTools:   stringSliceCopy(markdownAgent.DisallowedTools),
			AllowedTools:  stringSliceCopy(markdownAgent.Tools),
			Background:    markdownAgent.Background,
			Isolation:     markdownAgent.Isolation,
			Model:         markdownAgent.Model,
			Kind:          "markdown",
		}
		if markdownAgent.PermissionMode != nil && permissions.IsPermissionMode(*markdownAgent.PermissionMode) {
			if mode := permissions.NormalizePermissionMode(*markdownAgent.PermissionMode); mode != nil {
				agent.PermissionMode = mode
			}
		}
		if markdownAgent.MaxTurns != nil && *markdownAgent.MaxTurns > 0 && *markdownAgent.MaxTurns == float64(int(*markdownAgent.MaxTurns)) {
			maxTurns := int(*markdownAgent.MaxTurns)
			agent.MaxTurns = &maxTurns
		}
		agent.Skills = stringSliceCopy(markdownAgent.Skills)
		return agent
	}

	if activeTeam != nil {
		for _, member := range activeTeam.Members {
			if member.Name != name {
				continue
			}
			var builtIn *BuiltInAgentDefinition
			if member.BuiltInRef != "" {
				builtIn = BuiltInAgentByName(member.BuiltInRef)
			}
			agent := &DispatchableAgent{Kind: "team", Model: stringPtr(member.Model)}
			if builtIn != nil {
				agent.SystemMessage = builtIn.SystemMessage
				restriction := builtIn.Restriction
				agent.Restriction = &restriction
				agent.DeniedTools = stringSliceCopy(builtIn.DeniedTools)
			} else {
				agent.SystemMessage = member.SystemMessage
				if member.Restriction != nil {
					restriction := *member.Restriction
					agent.Restriction = &restriction
				}
				agent.DeniedTools = stringSliceCopy(member.DeniedTools)
			}
			return agent
		}
	}

	if strings.HasPrefix(name, "plugin:") {
		pluginAgent := pluginAgentByName(strings.TrimPrefix(name, "plugin:"))
		if pluginAgent != nil && !IsSubagentEnabled(SubagentStateKey("plugin", pluginAgent.Name)) {
			return nil
		}
		if pluginAgent != nil {
			restriction := RestrictionNoWrites
			return &DispatchableAgent{
				SystemMessage: pluginAgent.Content,
				Restriction:   &restriction,
				Kind:          "plugin",
			}
		}
	}

	return nil
}

// GenerateSubagentToolDescription 生成 Subagent 工具说明。
// 可用 agent 列表刻意不写进这里：它在缓存的提示词前缀里，插值会让每次配置变化
// 重写工具 schema 并让之后的所有缓存 token 失效；需要列表的模型调用单独的列表工具。
func GenerateSubagentToolDescription() string {
	return `Launch a specialized subagent to handle a specific task. A team is the
same dispatch mechanism at a larger scale: you decide whether the work needs one
expert, several experts, or the whole roster. A small single-deliverable task
stays with you; delegate when a fresh, focused context genuinely helps.

Call the agent listing tool to discover which agents are available before
choosing one. For several independent tasks, dispatch them together and declare
non-overlapping file scopes so they run in parallel; overlapping scopes or
dependent steps run in sequence. A session goal is optional context, never a
precondition for delegation.

WRITE THE PROMPT LIKE A BRIEF FOR A COLLEAGUE WHO JUST WALKED IN. They have not
seen this conversation, so state what is being accomplished, what has already been
tried or ruled out, and the file paths and line numbers involved.
Never delegate understanding. "Based on your findings, fix it" is not a brief: say
what to change and where, in the same detail you would write yourself.
Do not delegate a lookup. If you know which file or symbol you want, read it with
Read or Search yourself - a subagent costs a whole run to do one lookup.
While one is working, do not repeat its search. Wait for its report and use it;
duplicated work costs the context both of you are sharing.
`
}

// GetAgentNames 返回可委派的 agent 名（配置 + 启用的 markdown）。
func GetAgentNames(modelState *ModelServiceState) []string {
	configured := make([]string, 0)
	declared := map[string]bool{}
	if modelState != nil {
		for _, entry := range modelState.SubagentModels {
			if entry != nil && entry.Model != nil {
				configured = append(configured, entry.Model.Name)
				declared[strings.ToLower(entry.Model.Name)] = true
			}
		}
	}
	markdown := make([]string, 0)
	for _, agent := range LoadMarkdownAgents("") {
		if declared[strings.ToLower(agent.Name)] || !MarkdownAgentIsEnabled(&agent) {
			continue
		}
		markdown = append(markdown, agent.Name)
	}
	return append(configured, markdown...)
}
