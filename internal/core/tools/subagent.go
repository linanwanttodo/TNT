// 文件用途：Subagent / ListSubagents 工具：把可派发的名字解析为可运行状态、
// 组装简报、偏好/前台后台派发与恢复子会话，并列出可委派的 agent 与团队 roster。
// 另含子代理报告格式与 VERDICT 解析/验证提醒状态（供 team/controls 共用）。
//
// 来源：core/tools/subagent.ts
package tools

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// SubAgentVerdict 是子代理报告的验证结论。
type SubAgentVerdict = string

const (
	SubAgentVerdictPass    SubAgentVerdict = "pass"
	SubAgentVerdictFail    SubAgentVerdict = "fail"
	SubAgentVerdictPartial SubAgentVerdict = "partial"
)

const spotCheckGuidance = "This report ended in PASS. Spot-check it: re-run two or three of the commands it cites and confirm each PASS has an output block that matches what you see. A mismatch counts as unverified."

const unverifiedNudgeText = "Reminder: the last three verification reports all ended in PASS and none has been spot-checked. Re-run a couple of the commands each cites and compare the outputs before relying on them. Do not mention this reminder to the user."

const verificationNudgeThreshold = 3

// 报告行必须独占一行且只有一个关键词：行内匹配会让"句子里写着 VERDICT: PASS"也报出结论，
// 报告自己引用的模板也会首行命中，因此以最后一个独占行结论为准。
var verdictLineRE = regexp.MustCompile(`(?im)^[ \t]*VERDICT:[ \t]*(PASS|FAIL|PARTIAL)[ \t]*$`)

// ParseVerdict 从报告里解析最后一个独占行的 VERDICT 结论。
func ParseVerdict(report string) SubAgentVerdict {
	matches := verdictLineRE.FindAllStringSubmatch(report, -1)
	if len(matches) == 0 {
		return ""
	}
	return strings.ToLower(matches[len(matches)-1][1])
}

var consecutiveUnreviewedPasses int

// NoteVerificationOutcome 记录一次验证结论并返回未验证连续次数是否越过阈值；
// FAIL/PARTIAL 是调用方必须处理的结论，连续计数在那里清零。
func NoteVerificationOutcome(verdict SubAgentVerdict) bool {
	if verdict != SubAgentVerdictPass {
		consecutiveUnreviewedPasses = 0
		return false
	}
	consecutiveUnreviewedPasses++
	if consecutiveUnreviewedPasses >= verificationNudgeThreshold {
		consecutiveUnreviewedPasses = 0
		return true
	}
	return false
}

// ResetVerificationNudge 清零连续未验证计数（新会话或显式复核时）。
func ResetVerificationNudge() {
	consecutiveUnreviewedPasses = 0
}

// SubagentToolResultShape 是子代理工具返回内容的结构。
type SubagentToolResultShape struct {
	Success  bool
	Response string
	Verdict  SubAgentVerdict
	// StructuredJSON 是通过 schema 校验后的结构化结果；StructuredWarning 是宽松模式下的告警。
	StructuredJSON    string
	StructuredWarning string
}

// FormatSubagentToolResult 组装返回给父级的文本：首行徽标先亮出结论，
// 报告正文原样跟随，元数据块保留机器字段，提示尾巴只面向父级。
func FormatSubagentToolResult(result SubagentToolResultShape, unverifiedNudge bool) string {
	lines := make([]string, 0, 10)
	if result.Verdict != "" {
		lines = append(lines, fmt.Sprintf("[VERDICT: %s]", strings.ToUpper(result.Verdict)))
	}
	if result.Response != "" {
		lines = append(lines, result.Response)
	}
	if result.StructuredJSON != "" {
		lines = append(lines, "<structured_output>"+result.StructuredJSON+"</structured_output>")
	}
	if result.StructuredWarning != "" {
		lines = append(lines, "[structured output warning] "+result.StructuredWarning)
	}
	lines = append(lines, "<task_metadata>")
	status := "failed"
	if result.Success {
		status = "completed"
	}
	lines = append(lines, "status: "+status)
	if result.Verdict != "" {
		lines = append(lines, "verdict: "+result.Verdict)
	}
	if result.StructuredJSON != "" || result.StructuredWarning != "" {
		validity := "invalid"
		if result.StructuredJSON != "" {
			validity = "valid"
		}
		lines = append(lines, "structured_output: "+validity)
	}
	lines = append(lines, "</task_metadata>")
	if result.Verdict == SubAgentVerdictPass {
		lines = append(lines, spotCheckGuidance)
	}
	if unverifiedNudge {
		lines = append(lines, unverifiedNudgeText)
	}
	return strings.Join(lines, "\n")
}

// ModelAgentState 是可运行的子代理配置（TS ModelServiceState 的最小运行形态）。
type ModelAgentState struct {
	Name        string
	Description string
}

// DispatchableAgent 是名字解析链给出的可派发代理信息。
type DispatchableAgent struct {
	Kind           string
	Model          string
	SystemMessage  string
	Isolation      string
	Background     bool
	MaxTurns       *int
	AllowedTools   []string
	PermissionMode string
	Skills         []string
	Restriction    string
	DeniedTools    []string
}

// SubagentRuntimeConfig 是一次派发的运行时限制。
type SubagentRuntimeConfig struct {
	MaxTurns       *int
	AllowedTools   []string
	PermissionMode string
	Skills         []string
	Isolation      string
	// Fork 为 true 时子代理继承父系统提示前缀与最近历史，默认只读。
	Fork              bool
	ForkSystemMessage string
	ForkHistory       []core.ChatHistoryItem
	OutputSchema      json.RawMessage
	SchemaMode        string
}

// SubagentBrief 是组装后的子代理简报。
type SubagentBrief struct {
	Composed bool
	Prompt   string
}

// SubagentDispatch 是后台派发结果。
type SubagentDispatch struct {
	RunID     string
	SessionID string
	Status    string
}

// SubagentRunResult 是一次同步执行结果。
type SubagentRunResult struct {
	Success  bool
	Response string
	Error    string
	Verdict  SubAgentVerdict
	// StructuredJSON 是通过 schema 校验后的结果；StructuredWarning 是宽松模式的告警。
	StructuredJSON    string
	StructuredWarning string
}

// 以下是 core/subagent、core/session、core/services 未落盘模块的注入点。
// shortcut: batch 15 的 core/subagent/*、core/services/ModelService 与 batch 14 的 core/session
// 尚未落盘；这里定义注入点，落盘后接入 resolveAgentState / dispatchSubAgent / executeSubAgent 等真实实现。
var (
	ResolveDispatchableAgentHook        func(name string) *DispatchableAgent
	ResolveHostedAgentStateHook         func(name string) *ModelAgentState
	GetSubagentNamesHook                func() []string
	GenerateSubagentToolDescriptionHook func() string
	ComposeSubagentBriefHook            func(memberName, description, prompt string, restriction string, deniedTools, files []string) SubagentBrief
	DispatchSubAgentHook                func(agent *ModelAgentState, prompt, parentSessionID string, teamRunID string, runtimeConfig SubagentRuntimeConfig, onOutput func(string)) *SubagentDispatch
	ResumeSubagentRunHook               func(sessionID, prompt string, agent *ModelAgentState, parentSessionID, teamRunID string, runtimeConfig SubagentRuntimeConfig) *SubagentDispatch
	ExecuteSubAgentHook                 func(agent *ModelAgentState, prompt, parentSessionID string, runtimeConfig SubagentRuntimeConfig, onOutput func(string)) SubagentRunResult
	GetCurrentTeamRunMemberHook         func(name string) (runID string)
	GetTeamBriefsHook                   func(runID string) []TeamBrief
	GetSessionTeamModelOverrideHook     func(name string) string
	GetSubagentModelsHook               func() []ModelAgentState
	IsSubagentEnabledHook               func(name string) bool
	GetPluginAgentsHook                 func() []PluginAgent
	LoadMarkdownAgentsHook              func() []MarkdownAgent
	GetSessionActiveTeamHook            func() string
	LoadTeamsHook                       func() []TeamRoster
	GetSessionTeamModelOverridesHook    func() map[string]string
	FindConfiguredModelHook             func(name string) (modelName, model string, ok bool)
	ParentForkContextProvider           func() (systemMessage string, history []core.ChatHistoryItem)
)

// PluginAgent 是插件贡献的 agent。
type PluginAgent struct {
	Name        string
	Description string
	Content     string
}

// MarkdownAgent 是 markdown 定义的 agent。
type MarkdownAgent struct {
	Name          string
	Description   string
	SystemMessage string
	Enabled       bool
}

// TeamBrief 是团队内简报。
type TeamBrief struct {
	From    string
	To      string
	Content string
}

// ResolveAgentState 把可派发名字解析为可运行状态；未配置的团队/插件成员继承会话模型。
// shortcut: ModelService 与 subagent 解析链未落盘，这里经 ResolveHostedAgentStateHook 注入。
func ResolveAgentState(name string) *ModelAgentState {
	if ResolveHostedAgentStateHook == nil {
		return nil
	}
	return ResolveHostedAgentStateHook(name)
}

// 团队成员/插件 agent 通过 resolveAgentState 共享模型名查询。
var _ = GetSessionTeamModelOverrideHook

func isolationFor(args map[string]any, dispatchable *DispatchableAgent) string {
	if value, ok := args["isolation"].(string); ok && value == "worktree" {
		return "worktree"
	}
	if dispatchable != nil {
		return dispatchable.Isolation
	}
	return ""
}

func shouldDispatchInBackground(args map[string]any, dispatchable *DispatchableAgent) bool {
	runInBackground := args["run_in_background"]
	if flag, ok := runInBackground.(bool); ok && flag {
		return true
	}
	if dispatchable != nil && dispatchable.Background {
		return true
	}
	hasTeamRun := false
	if GetCurrentTeamRunIDProvider != nil {
		hasTeamRun = GetCurrentTeamRunIDProvider() != ""
	}
	return runInBackground != false && !hasTeamRun
}

func currentEngineSessionIDForRun() string {
	if CurrentEngineSessionIDProvider == nil {
		return ""
	}
	return CurrentEngineSessionIDProvider()
}

// SUBAGENT_TOOL_META 是 Subagent 工具的元信息，run 返回空串由 subagentTool 覆盖。
var SUBAGENT_TOOL_META = &Tool{
	Name:          "Subagent",
	DisplayName:   "Subagent",
	Description:   "Use a subagent to handle a specialized task.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"description", "prompt", "subagent_name"},
		Properties: map[string]ParameterSchema{
			"description": {
				Type:        "string",
				Description: "A short description of the task",
			},
			"prompt": {
				Type:        "string",
				Description: "The task for the agent to perform",
			},
			"subagent_name": {
				Type:        "string",
				Description: "The type of specialized agent to use for this task.",
			},
			"files": {
				Type:        "array",
				Items:       &ParameterSchemaItems{Type: "string"},
				Description: "The paths this agent will read or write. Subagent calls whose file scopes do not overlap may run in parallel; scopes that overlap are serialized. Omit to run exclusively, serialized against every other subagent.",
			},
			"run_in_background": {
				Type:        "boolean",
				Description: "Return a run id immediately and let the child work in the background (default true). Set false only when the caller needs the final report before continuing.",
			},
			"session_id": {
				Type:        "string",
				Description: "Resume a previous child conversation instead of starting a new one.",
			},
			"isolation": {
				Type:        "string",
				Enum:        []string{"worktree"},
				Description: "Run filesystem and shell tools in a temporary git worktree. The worktree is removed when the run ends.",
			},
			"fork": {
				Type:        "boolean",
				Description: "Derive this subagent as a fork: it inherits the parent system prompt prefix and recent conversation history (trimmed to a token budget), and by default keeps only the read-only tools from the parent pool. Use it when the subagent needs the current conversation as background instead of a restated brief.",
			},
			"output_schema": {
				Type:        "object",
				Description: "Optional JSON schema the subagent's final report must validate against. The parent receives the parsed JSON in a structured block; schema_mode decides what happens on mismatch.",
			},
			"schema_mode": {
				Type:        "string",
				Enum:        []string{"strict", "permissive"},
				Description: "How strictly output_schema is enforced. strict (default) retries once and then fails the delegation; permissive keeps the raw report and adds a warning.",
			},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// LIST_SUBAGENTS_TOOL_META 是 ListSubagents 工具的元信息。
var LIST_SUBAGENTS_TOOL_META = &Tool{
	Name:          "ListSubagents",
	DisplayName:   "List Subagents",
	Description:   "List the specialized agents available for delegation, with a one-line description of each.",
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Parameters: ToolParametersSchema{
		Type:       "object",
		Properties: map[string]ParameterSchema{},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

// AddToolResultHook 把子代理流式输出写回父级工具调用（engineServices().chatHistory.addToolResult）。
// shortcut: core/engine/context.ts（batch 07）未落盘；落盘后接入真实 chatHistory。
var AddToolResultHook func(toolCallID, output string)

// subagentTool 构造 Subagent 工具。
func subagentTool() *Tool {
	tool := *SUBAGENT_TOOL_META
	tool.Interruptible = ToolInterruptibilitySelf
	if GenerateSubagentToolDescriptionHook != nil {
		tool.Description = GenerateSubagentToolDescriptionHook()
	} else {
		tool.Description = SUBAGENT_TOOL_META.Description
	}
	tool.Parameters = ToolParametersSchema{
		Type:     SUBAGENT_TOOL_META.Parameters.Type,
		Required: SUBAGENT_TOOL_META.Parameters.Required,
		Properties: map[string]ParameterSchema{
			"subagent_name": {
				Type:        "string",
				Description: "The type of specialized agent to use for this task. Call the agent listing tool to see the available agents.",
			},
		},
	}
	for key, value := range SUBAGENT_TOOL_META.Parameters.Properties {
		tool.Parameters.Properties[key] = value
	}
	tool.Preprocess = func(args map[string]any) (PreprocessToolCallResult, error) {
		name, _ := args["subagent_name"].(string)
		description, _ := args["description"].(string)
		agent := ResolveAgentState(name)
		if agent == nil {
			available := []string{}
			if GetSubagentNamesHook != nil {
				available = GetSubagentNamesHook()
			}
			return PreprocessToolCallResult{}, fmt.Errorf("%s", toolText("tools.unknownAgentTypeWithList",
				"Unknown agent type: {name}. Available agents: {agents}",
				map[string]any{"name": name, "agents": strings.Join(available, ", ")}))
		}
		return PreprocessToolCallResult{
			Args: args,
			Preview: []ToolCallPreview{
				{Type: "text", Content: fmt.Sprintf("Spawning %s to: %s", agent.Name, description)},
			},
		}, nil
	}
	tool.Run = func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		description, _ := args["description"].(string)
		prompt, _ := args["prompt"].(string)
		subagentName, _ := args["subagent_name"].(string)
		sessionID, _ := args["session_id"].(string)

		logger := util.GetLogger()
		logger.Debug("subagent args", args)

		agent := ResolveAgentState(subagentName)
		if agent == nil {
			return nil, fmt.Errorf("%s", toolText("tools.unknownAgentType", "Unknown agent type: {name}", map[string]any{"name": subagentName}))
		}
		parentSessionID := currentEngineSessionIDForRun()
		if parentSessionID == "" {
			return nil, fmt.Errorf("%s", toolText("tools.noActiveSession", "No active session found", nil))
		}

		var dispatchable *DispatchableAgent
		if ResolveDispatchableAgentHook != nil {
			dispatchable = ResolveDispatchableAgentHook(subagentName)
		}
		runtimeConfig := SubagentRuntimeConfig{Isolation: isolationFor(args, dispatchable)}
		if fork, ok := args["fork"].(bool); ok && fork {
			runtimeConfig.Fork = true
			if ParentForkContextProvider != nil {
				runtimeConfig.ForkSystemMessage, runtimeConfig.ForkHistory = ParentForkContextProvider()
			}
		}
		if rawSchema, ok := args["output_schema"]; ok && rawSchema != nil {
			if encoded, err := json.Marshal(rawSchema); err == nil && string(encoded) != "null" {
				runtimeConfig.OutputSchema = encoded
			}
		}
		if schemaMode, ok := args["schema_mode"].(string); ok && schemaMode != "" {
			if schemaMode != "strict" && schemaMode != "permissive" {
				return nil, fmt.Errorf("invalid schema_mode: %s (use strict or permissive)", schemaMode)
			}
			runtimeConfig.SchemaMode = schemaMode
		}
		if dispatchable != nil {
			runtimeConfig.MaxTurns = dispatchable.MaxTurns
			runtimeConfig.AllowedTools = dispatchable.AllowedTools
			runtimeConfig.PermissionMode = dispatchable.PermissionMode
			runtimeConfig.Skills = dispatchable.Skills
		}
		teamRunID := ""
		if GetCurrentTeamRunMemberHook != nil {
			teamRunID = GetCurrentTeamRunMemberHook(subagentName)
		}
		var teamBriefs []TeamBrief
		if teamRunID != "" && GetTeamBriefsHook != nil {
			teamBriefs = GetTeamBriefsHook(teamRunID)
		}
		teamContext := ""
		if len(teamBriefs) > 0 {
			parts := make([]string, len(teamBriefs))
			for i, brief := range teamBriefs {
				parts[i] = fmt.Sprintf("- %s → %s: %s", brief.From, brief.To, brief.Content)
			}
			teamContext = "\n\nTeam briefs available at dispatch:\n" + strings.Join(parts, "\n")
		}
		dispatchPrompt := prompt + teamContext
		var files []string
		if raw, ok := args["files"].([]any); ok {
			for _, value := range raw {
				if text, ok := value.(string); ok {
					files = append(files, text)
				}
			}
		}
		brief := SubagentBrief{Composed: true, Prompt: dispatchPrompt}
		if ComposeSubagentBriefHook != nil {
			restriction := ""
			var denied []string
			if dispatchable != nil {
				restriction = dispatchable.Restriction
				denied = dispatchable.DeniedTools
			}
			normalizedDescription := ""
			if description != "" {
				normalizedDescription = description
			}
			brief = ComposeSubagentBriefHook(subagentName, normalizedDescription, dispatchPrompt, restriction, denied, files)
		}
		logger.Debug("subagent brief", "agent", subagentName, "composed", brief.Composed)

		var onOutputUpdate func(string)
		if runContext != nil && runContext.ToolCallID != "" && AddToolResultHook != nil {
			toolCallID := runContext.ToolCallID
			onOutputUpdate = func(output string) {
				AddToolResultHook(toolCallID, output)
			}
		}

		if strings.TrimSpace(sessionID) != "" {
			if ResumeSubagentRunHook == nil {
				return fmt.Sprintf("Could not resume child session %s.", sessionID), nil
			}
			resumed := ResumeSubagentRunHook(strings.TrimSpace(sessionID), brief.Prompt, agent, parentSessionID, teamRunID, runtimeConfig)
			if resumed != nil {
				return fmt.Sprintf("Subagent session resumed.\nrun_id: %s\nsession_id: %s\nstatus: %s",
					resumed.RunID, resumed.SessionID, resumed.Status), nil
			}
			return fmt.Sprintf("Could not resume child session %s.", sessionID), nil
		}

		if shouldDispatchInBackground(args, dispatchable) {
			// 不关联父级取消：后台运行会活过本轮，由会话注册表（TaskStop 等）后续可停止。
			if DispatchSubAgentHook == nil {
				return nil, fmt.Errorf("subagent runtime is not available")
			}
			dispatched := DispatchSubAgentHook(agent, brief.Prompt, parentSessionID, teamRunID, runtimeConfig, onOutputUpdate)
			if dispatched == nil {
				return nil, fmt.Errorf("subagent runtime is not available")
			}
			return strings.Join([]string{
				"Subagent dispatched in the background.",
				"run_id: " + dispatched.RunID,
				"session_id: " + dispatched.SessionID,
				"status: " + dispatched.Status,
				"Use TaskOutput to read the report, SendMessage to steer or resume it, and TaskStop to stop it.",
			}, "\n"), nil
		}

		if ExecuteSubAgentHook == nil {
			return nil, fmt.Errorf("subagent runtime is not available")
		}
		result := ExecuteSubAgentHook(agent, brief.Prompt, parentSessionID, runtimeConfig, onOutputUpdate)
		logger.Debug("subagent result", result)

		nudge := NoteVerificationOutcome(result.Verdict)
		output := FormatSubagentToolResult(SubagentToolResultShape{
			Success:           result.Success,
			Response:          result.Response,
			Verdict:           result.Verdict,
			StructuredJSON:    result.StructuredJSON,
			StructuredWarning: result.StructuredWarning,
		}, nudge)
		if brief.Composed {
			return output + "\n\nBrief:\n" + brief.Prompt, nil
		}
		return output, nil
	}
	return &tool
}

// SubagentTool 是 Subagent 工具实例。
var SubagentTool = subagentTool()

// ListSubagentsTool 见 subagentListingTool（subagent.go 内实现完整列表逻辑）。
var ListSubagentsTool = subagentListingTool()

func subagentListingTool() *Tool {
	tool := *LIST_SUBAGENTS_TOOL_META
	tool.Interruptible = ToolInterruptibilitySelf
	tool.Run = func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		lines := make([]string, 0)
		enabled := func(name string) bool {
			if IsSubagentEnabledHook == nil {
				return true
			}
			return IsSubagentEnabledHook(name)
		}
		if GetSubagentModelsHook != nil {
			for _, agent := range GetSubagentModelsHook() {
				if !enabled("builtin:" + agent.Name) {
					continue
				}
				description := strings.TrimSpace(agent.Description)
				if idx := strings.Index(description, "\n"); idx >= 0 {
					description = description[:idx]
				}
				if description == "" {
					description = "no description"
				}
				lines = append(lines, fmt.Sprintf("- %s: %s", agent.Name, description))
			}
		}
		if GetPluginAgentsHook != nil {
			for _, agent := range GetPluginAgentsHook() {
				firstLine := ""
				trimmed := strings.TrimSpace(agent.Content)
				if idx := strings.Index(trimmed, "\n"); idx >= 0 {
					firstLine = trimmed[:idx]
				} else {
					firstLine = trimmed
				}
				description := agent.Description
				if description == "" {
					description = firstLine
				}
				lines = append(lines, fmt.Sprintf("- plugin:%s: %s", agent.Name, description))
			}
		}
		if LoadMarkdownAgentsHook != nil {
			for _, agent := range LoadMarkdownAgentsHook() {
				exists := false
				prefix := fmt.Sprintf("- %s:", agent.Name)
				for _, line := range lines {
					if strings.HasPrefix(line, prefix) {
						exists = true
						break
					}
				}
				if exists || !agent.Enabled {
					continue
				}
				description := agent.Description
				if description == "" {
					if idx := strings.Index(agent.SystemMessage, "\n"); idx >= 0 {
						description = agent.SystemMessage[:idx]
					} else {
						description = agent.SystemMessage
					}
				}
				if description == "" {
					description = "agent"
				}
				lines = append(lines, fmt.Sprintf("- %s: %s", agent.Name, description))
			}
		}
		activeTeamName := ""
		if GetSessionActiveTeamHook != nil {
			activeTeamName = GetSessionActiveTeamHook()
		}
		var teams []TeamRoster
		if LoadTeamsHook != nil {
			teams = LoadTeamsHook()
		}
		var activeTeam *TeamRoster
		rosterLines := make([]string, 0, len(teams))
		for i := range teams {
			team := teams[i]
			if team.Name == activeTeamName {
				activeTeam = &team
			}
			memberNames := make([]string, 0)
			leadName := "no lead"
			if team.Lead != nil {
				leadName = team.Lead.Name
			}
			for _, member := range team.Members {
				if team.Lead != nil && member.Name == team.Lead.Name {
					continue
				}
				memberNames = append(memberNames, member.Name)
			}
			members := strings.Join(memberNames, ", ")
			if members == "" {
				members = "no members"
			}
			state := ""
			if team.Name == activeTeamName {
				state = " (active)"
			}
			rosterLines = append(rosterLines, fmt.Sprintf("- %s%s: %s leads [%s]", team.Name, state, leadName, members))
		}
		if activeTeam != nil {
			var overrides map[string]string
			if GetSessionTeamModelOverridesHook != nil {
				overrides = GetSessionTeamModelOverridesHook()
			}
			for _, member := range activeTeam.Members {
				already := false
				if GetSubagentModelsHook != nil {
					for _, agent := range GetSubagentModelsHook() {
						if agent.Name == member.Name {
							already = true
							break
						}
					}
				}
				if already {
					continue
				}
				override := overrides[member.Name]
				requested := override
				if requested == "" {
					requested = member.Model
				}
				modelLabel := ""
				if requested != "" {
					if FindConfiguredModelHook != nil {
						if name, model, ok := FindConfiguredModelHook(requested); ok {
							modelLabel = name
							if modelLabel == "" {
								modelLabel = model
							}
						}
					}
					if modelLabel == "" {
						modelLabel = "session default"
					}
				} else {
					modelLabel = "session default"
				}
				assignment := ""
				if override != "" {
					assignment = " (assigned)"
				}
				lines = append(lines, fmt.Sprintf("- %s: %s [model: %s%s]", member.Name, member.Description, modelLabel, assignment))
			}
		}
		sections := make([]string, 0, 2)
		if len(lines) > 0 {
			sections = append(sections, "Available subagents:\n"+strings.Join(lines, "\n"))
		} else {
			sections = append(sections, "No subagents are configured.")
		}
		if len(rosterLines) > 0 {
			sections = append(sections, "Available teams:\n"+strings.Join(rosterLines, "\n"))
		}
		return strings.Join(sections, "\n\n"), nil
	}
	return &tool
}
