// 文件用途：SummonTeam 工具：从团队 roster 生成编排脚本（或旧版 lead 驱动路径）运行团队，
// 包含 roster 选择、成员解析、启动预览、工作流/旧路径派发与结果封装。
//
// 来源：core/tools/team.ts
package tools

import (
	"fmt"
	"strings"
	"time"
)

// MAX_TEAM_RUN_MEMBERS 是一次团队运行最多派发的成员数（session/index.ts）。
const MAX_TEAM_RUN_MEMBERS = 16

// TEAM_RUN_MAX_SUBAGENT_DEPTH 是团队运行中 lead 的委派深度上限（subagent/depth.ts）。
const TEAM_RUN_MAX_SUBAGENT_DEPTH = 2

// TeamRunMode 是团队运行策略。
type TeamRunMode string

const (
	TeamRunModeAuto     TeamRunMode = "auto"
	TeamRunModeParallel TeamRunMode = "parallel"
	TeamRunModeSerial   TeamRunMode = "serial"
)

var teamRunModes = []TeamRunMode{TeamRunModeAuto, TeamRunModeParallel, TeamRunModeSerial}

// TeamRosterMember 是 team roster 的一个成员。
type TeamRosterMember struct {
	Name        string
	Description string
	Model       string
	Lead        bool
}

// TeamRoster 是一个团队 roster。
type TeamRoster struct {
	Name    string
	Lead    *TeamRosterMember
	Members []TeamRosterMember
}

// LeadBriefOptions 是 lead 简报的可选项。
type LeadBriefOptions struct {
	Mode    TeamRunMode
	Members []TeamRosterMember
}

// TeamWorkflowLimits 是团队工作流的并发与预算上限。
type TeamWorkflowLimits struct {
	Concurrency  *int
	MaxAgents    *int
	BudgetUsd    *float64
	BudgetTokens *int
}

// TeamWorkflowPlan 是生成好的团队工作流计划。
type TeamWorkflowPlan struct {
	Script string
	Args   any
	Name   string
	Limits any
}

// TeamRunLedger 是一次团队运行的账本引用。
type TeamRunLedger struct {
	RunID string
}

// TeamRunInput 是开启团队运行账本的入参。
type TeamRunInput struct {
	Team          string
	Goal          string
	Mode          TeamRunMode
	Members       []string
	WorkflowGraph any
}

// TeamExecutionResult 是团队执行的简化结果（成功、报告或错误、结论）。
type TeamExecutionResult struct {
	Success  bool
	Response string
	Error    string
	Verdict  SubAgentVerdict
}

// 以下是 core/session、core/workflow、core/subagent 未落盘模块的注入点。
// shortcut: batch 14 的 core/session/teamWorkflow 与 batch 15 的 core/workflow/*、core/subagent/*
// 尚未落盘；落盘后接入 beginTeamRun / startWorkflowRun / hostWorkflowDispatch / executeSubAgent。
var (
	BeginTeamRunHook           func(input TeamRunInput) TeamRunLedger
	FinishTeamRunHook          func(runID, status string)
	BuildTeamWorkflowGraphHook func(team, goal string, mode TeamRunMode, members []TeamRosterMember) any
	BuildTeamWorkflowHook      func(team *TeamRoster, goal string, mode TeamRunMode, members []TeamRosterMember) TeamWorkflowPlan
	TeamWorkflowLimitsHook     func(mode TeamRunMode, memberCount int) TeamWorkflowLimits
	IsLegacyTeamDispatchHook   func() bool
	RunInTeamRunScopeHook      func(runID string, task func() TeamExecutionResult) TeamExecutionResult
	RunLegacyTeamSummonHook    func(resolved *ResolvedSummon, context *ToolRunContext) TeamExecutionResult
	StartTeamWorkflowRunHook   func(plan TeamWorkflowPlan, resolved *ResolvedSummon, context *ToolRunContext) TeamExecutionResult
)

func modeInstruction(mode TeamRunMode) string {
	switch mode {
	case TeamRunModeSerial:
		return "Run strategy: serial. Dispatch these members one at a time, in the order listed: do not start a member until the previous member has finished. Declare each member's files scope."
	case TeamRunModeParallel:
		return "Run strategy: parallel. Dispatch these members together in one batch, one Subagent call per member. Declare each member's files scope so calls with non-overlapping scopes run together; overlapping scopes are serialized."
	case TeamRunModeAuto:
		fallthrough
	default:
		return "Run strategy: auto. Decide the order yourself: dispatch independent members together and dependent members in sequence. Declare each member's files scope so the planner can run non-overlapping work together."
	}
}

// ComposeLeadBrief 组装交给 lead 的简报：目标、本次可派发的 roster 与策略，
// 因为 lead 自身提示词只描述职责、不描述本次运行的成员范围。
func ComposeLeadBrief(team TeamRoster, goal string, options LeadBriefOptions) string {
	allNonLead := make([]TeamRosterMember, 0, len(team.Members))
	for _, member := range team.Members {
		if team.Lead == nil || member.Name != team.Lead.Name {
			allNonLead = append(allNonLead, member)
		}
	}
	scoped := options.Members
	if scoped == nil {
		scoped = allNonLead
	}
	narrowed := len(scoped) < len(allNonLead)
	rosterLines := make([]string, len(scoped))
	for i, member := range scoped {
		rosterLines[i] = fmt.Sprintf("- %s: %s", member.Name, member.Description)
	}
	roster := strings.Join(rosterLines, "\n")

	mode := options.Mode
	if mode == "" {
		mode = TeamRunModeAuto
	}
	lines := []string{fmt.Sprintf("You are the lead of the %s team.", team.Name)}
	if team.Lead != nil && team.Lead.Description != "" {
		lines = append(lines, "Your role: "+team.Lead.Description)
	}
	if strings.TrimSpace(goal) != "" {
		lines = append(lines, "Goal from the main agent:\n"+strings.TrimSpace(goal))
	} else {
		lines = append(lines, "Work from the user's request as described in the conversation; the main agent did not set a separate goal.")
	}
	lines = append(lines, "Team members in scope for this run (dispatch these with the Subagent tool, by name):\n"+roster)
	if narrowed {
		lines = append(lines, "Only these members are in scope for this run; do not dispatch other members.")
	}
	lines = append(lines, modeInstruction(mode))
	lines = append(lines, "Plan the work, dispatch the members the plan needs, and report back with the result: what was done, what verification found, and what still needs a decision. The main agent receives your report.")
	return strings.Join(lines, "\n\n")
}

func teamFailure(message string) string {
	return FormatSubagentToolResult(SubagentToolResultShape{Success: false, Response: message}, false)
}

// resolveRoster 选择 roster：显式名字、当前激活 roster、唯一已加载 roster。
// 不要求先 /team 激活：派发是主 agent 的决定，额外用户命令会让能力不可发现。
func resolveRoster(requested string) (*TeamRoster, []string) {
	var teams []TeamRoster
	if LoadTeamsHook != nil {
		teams = LoadTeamsHook()
	}
	available := make([]string, len(teams))
	for i, team := range teams {
		available[i] = team.Name
	}
	name := strings.TrimSpace(requested)
	if name == "" && GetSessionActiveTeamHook != nil {
		name = GetSessionActiveTeamHook()
	}
	var team *TeamRoster
	if name != "" {
		for i := range teams {
			if teams[i].Name == name {
				t := teams[i]
				team = &t
				break
			}
		}
	} else if len(teams) == 1 {
		t := teams[0]
		team = &t
	}
	return team, available
}

func parseRunMode(raw any) *TeamRunMode {
	if raw == nil {
		mode := TeamRunModeAuto
		return &mode
	}
	if text, ok := raw.(string); ok {
		if text == "" {
			mode := TeamRunModeAuto
			return &mode
		}
		for _, mode := range teamRunModes {
			if string(mode) == text {
				m := mode
				return &m
			}
		}
		return nil
	}
	return nil
}

func nonLeadMembers(team *TeamRoster) []TeamRosterMember {
	members := make([]TeamRosterMember, 0, len(team.Members))
	for _, member := range team.Members {
		if team.Lead != nil && member.Name == team.Lead.Name {
			continue
		}
		members = append(members, member)
	}
	return members
}

type memberSelection struct {
	members []TeamRosterMember
	err     string
}

// selectMembers 按调用方给出顺序解析成员名（serial 模式按顺序运行）；
// 不在 roster 的名字报错而不是悄悄跳过，因为调用方要求的工作无法发生。
func selectMembers(team *TeamRoster, rawMembers any) memberSelection {
	nonLead := nonLeadMembers(team)
	if rawMembers == nil {
		if len(nonLead) == 0 {
			return memberSelection{err: toolText("tools.summonTeamNoMembers",
				"No members to run. Name at least one member of {team}, or leave members unset to run every non-lead member.",
				map[string]any{"team": team.Name})}
		}
		if len(nonLead) > MAX_TEAM_RUN_MEMBERS {
			return memberSelection{err: toolText("tools.summonTeamTooManyMembers",
				"{count} members were requested, but a team run may dispatch at most {max}.",
				map[string]any{"count": len(nonLead), "max": MAX_TEAM_RUN_MEMBERS})}
		}
		return memberSelection{members: nonLead}
	}
	rawList, ok := rawMembers.([]any)
	if !ok {
		return memberSelection{err: toolText("tools.summonTeamNoMembers",
			"No members to run. Name at least one member of {team}, or leave members unset to run every non-lead member.",
			map[string]any{"team": team.Name})}
	}
	names := make([]string, 0)
	for _, value := range rawList {
		text, ok := value.(string)
		if !ok {
			continue
		}
		name := strings.TrimSpace(text)
		if name == "" {
			continue
		}
		duplicate := false
		for _, existing := range names {
			if existing == name {
				duplicate = true
				break
			}
		}
		if !duplicate {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return memberSelection{err: toolText("tools.summonTeamNoMembers",
			"No members to run. Name at least one member of {team}, or leave members unset to run every non-lead member.",
			map[string]any{"team": team.Name})}
	}
	if len(names) > MAX_TEAM_RUN_MEMBERS {
		return memberSelection{err: toolText("tools.summonTeamTooManyMembers",
			"{count} members were requested, but a team run may dispatch at most {max}.",
			map[string]any{"count": len(names), "max": MAX_TEAM_RUN_MEMBERS})}
	}
	members := make([]TeamRosterMember, 0, len(names))
	for _, name := range names {
		var found *TeamRosterMember
		for i := range nonLead {
			if nonLead[i].Name == name {
				member := nonLead[i]
				found = &member
				break
			}
		}
		if found == nil {
			memberNames := make([]string, len(nonLead))
			for i, member := range nonLead {
				memberNames[i] = member.Name
			}
			joined := strings.Join(memberNames, ", ")
			if joined == "" {
				joined = "none"
			}
			return memberSelection{err: toolText("tools.summonTeamUnknownMember",
				"Team member \"{name}\" is not a dispatchable member of team {team}. Members: {members}.",
				map[string]any{"name": name, "team": team.Name, "members": joined})}
		}
		members = append(members, *found)
	}
	return memberSelection{members: members}
}

// ResolvedSummon 是解析后的 SummonTeam 调用。
type ResolvedSummon struct {
	Team    TeamRoster
	Lead    TeamRosterMember
	Members []TeamRosterMember
	Mode    TeamRunMode
	Goal    string
	Error   string
}

// resolveSummon 在不派发任何东西的前提下解析调用，preprocess 与 run 共用，
// 保证用户批准的计划就是执行的计划；失败以与原工具一致的错误字符串返回。
func resolveSummon(args map[string]any, legacy bool) ResolvedSummon {
	goal := ""
	if value, ok := args["goal"].(string); ok {
		goal = strings.TrimSpace(value)
	}
	mode := parseRunMode(args["mode"])
	if mode == nil {
		return ResolvedSummon{Error: toolText("tools.summonTeamUnknownMode",
			"Unknown run mode \"{mode}\". Use auto, parallel or serial.",
			map[string]any{"mode": fmt.Sprint(args["mode"])})}
	}
	requestedTeam := ""
	if value, ok := args["team"].(string); ok {
		requestedTeam = strings.TrimSpace(value)
	}
	team, available := resolveRoster(requestedTeam)
	if team == nil {
		joined := strings.Join(available, ", ")
		if joined == "" {
			joined = "none"
		}
		if requestedTeam != "" {
			return ResolvedSummon{Error: toolText("tools.summonTeamUnknownTeam",
				"No roster named \"{name}\". Available rosters: {available}.",
				map[string]any{"name": requestedTeam, "available": joined})}
		}
		return ResolvedSummon{Error: toolText("tools.summonTeamNoActiveTeam",
			"No roster could be chosen. Name one with the team argument. Available rosters: {available}.",
			map[string]any{"available": joined})}
	}
	if team.Lead == nil {
		return ResolvedSummon{Error: toolText("tools.summonTeamNoLead",
			"Team {team} has no lead, so it cannot be summoned. Fix its roster so exactly one member has lead: true.",
			map[string]any{"team": team.Name})}
	}
	selection := selectMembers(team, args["members"])
	if selection.err != "" {
		return ResolvedSummon{Error: selection.err}
	}
	if ResolveAgentState(team.Lead.Name) == nil {
		return ResolvedSummon{Error: toolText("tools.summonTeamUnresolvedLead",
			"Could not resolve the lead {name} for team {team}.",
			map[string]any{"name": team.Lead.Name, "team": team.Name})}
	}
	if !legacy {
		// 工作流路径按名字派发每个选中成员：先全部解析，成员无法解析时在派发前失败，
		// 而不是 fan-out 到一半才失败。旧路径保留旧行为：成员问题由 lead 自己发现。
		for _, member := range selection.members {
			if ResolveAgentState(member.Name) == nil {
				memberNames := make([]string, len(selection.members))
				for i, candidate := range selection.members {
					memberNames[i] = candidate.Name
				}
				joined := strings.Join(memberNames, ", ")
				if joined == "" {
					joined = "none"
				}
				return ResolvedSummon{Error: toolText("tools.summonTeamUnknownMember",
					"Team member \"{name}\" is not a dispatchable member of team {team}. Members: {members}.",
					map[string]any{"name": member.Name, "team": team.Name, "members": joined})}
			}
		}
	}
	return ResolvedSummon{
		Team:    *team,
		Lead:    *team.Lead,
		Members: selection.members,
		Mode:    *mode,
		Goal:    goal,
	}
}

// summonPlanPreview 生成确认预览（权限策略为 ask 时展示；拒绝在 run 之前发生，零派发）。
func summonPlanPreview(resolved ResolvedSummon, legacy bool) string {
	limits := TeamWorkflowLimits{}
	if TeamWorkflowLimitsHook != nil {
		limits = TeamWorkflowLimitsHook(resolved.Mode, len(resolved.Members))
	}
	budgets := make([]string, 0, 2)
	if limits.BudgetUsd != nil {
		budgets = append(budgets, fmt.Sprintf("$%v", *limits.BudgetUsd))
	}
	if limits.BudgetTokens != nil {
		budgets = append(budgets, fmt.Sprintf("%d tokens", *limits.BudgetTokens))
	}
	titleKey := "tools.summonTeamPlanTitle"
	titleEnglish := "SummonTeam: {team} ({mode}) via a generated workflow script"
	if legacy {
		titleKey = "tools.summonTeamPlanLegacyTitle"
		titleEnglish = "SummonTeam: {team} ({mode}) via legacy lead dispatch (TNT_TEAM_LEGACY=1)"
	}
	lines := []string{
		toolText(titleKey, titleEnglish, map[string]any{"team": resolved.Team.Name, "mode": resolved.Mode}),
		toolText("tools.summonTeamPlanMembers", "Members in scope: {members}", map[string]any{
			"members": joinMemberNames(resolved.Members),
		}),
		toolText("tools.summonTeamPlanLead",
			"Lead {lead} plans (auto) and synthesizes the final report; member reports stay in the script.",
			map[string]any{"lead": resolved.Lead.Name}),
	}
	if !legacy {
		concurrency := 8
		if limits.Concurrency != nil {
			concurrency = *limits.Concurrency
		}
		maxAgents := len(resolved.Members) + 2
		if limits.MaxAgents != nil {
			maxAgents = *limits.MaxAgents
		}
		budget := strings.Join(budgets, ", ")
		if budget == "" {
			budget = toolText("tools.summonTeamPlanNoBudget",
				"none set (TNT_TEAM_BUDGET_USD / TNT_TEAM_BUDGET_TOKENS set one; the agent-count cap still applies)", nil)
		}
		lines = append(lines,
			toolText("tools.summonTeamPlanLimits",
				"Concurrency: {concurrency}, max agents: {maxAgents}. Budget cap: {budget}.",
				map[string]any{"concurrency": concurrency, "maxAgents": maxAgents, "budget": budget}),
			toolText("tools.summonTeamPlanFrozen",
				"Members cannot message each other during the run; set TNT_TEAM_LEGACY=1 to restore lead-driven dispatch with member briefs.", nil),
		)
	}
	return strings.Join(lines, "\n")
}

func joinMemberNames(members []TeamRosterMember) string {
	names := make([]string, len(members))
	for i, member := range members {
		names[i] = member.Name
	}
	return strings.Join(names, ", ")
}

func beginSummonLedger(resolved ResolvedSummon) TeamRunLedger {
	if BeginTeamRunHook == nil {
		return TeamRunLedger{RunID: "team-run-local"}
	}
	members := make([]string, len(resolved.Members))
	for i, member := range resolved.Members {
		members[i] = member.Name
	}
	var graph any
	if BuildTeamWorkflowGraphHook != nil {
		graph = BuildTeamWorkflowGraphHook(resolved.Team.Name, resolved.Goal, resolved.Mode, resolved.Members)
	}
	return BeginTeamRunHook(TeamRunInput{
		Team:          resolved.Team.Name,
		Goal:          resolved.Goal,
		Mode:          resolved.Mode,
		Members:       members,
		WorkflowGraph: graph,
	})
}

func tickerCallToolResult(context *ToolRunContext, build func() string) func() {
	if context == nil || context.ToolCallID == "" || AddToolResultHook == nil {
		return func() {}
	}
	toolCallID := context.ToolCallID
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				AddToolResultHook(toolCallID, build())
			case <-stop:
				return
			}
		}
	}()
	return func() {
		close(stop)
		<-done
	}
}

func runWorkflowSummon(resolved ResolvedSummon, context *ToolRunContext) string {
	parentSessionID := currentEngineSessionIDForRun()
	if parentSessionID == "" {
		return teamFailure(toolText("tools.noActiveSession", "No active session found", nil))
	}
	if BuildTeamWorkflowHook == nil {
		return teamFailure(toolText("tools.summonTeamWorkflowFailed",
			"The {team} team workflow run failed: {message}",
			map[string]any{"team": resolved.Team.Name, "message": "workflow runtime is not available"}))
	}
	plan := BuildTeamWorkflowHook(&resolved.Team, resolved.Goal, resolved.Mode, resolved.Members)
	run := beginSummonLedger(resolved)
	succeeded := false
	var record *WorkflowRunRecord
	stopTicker := tickerCallToolResult(context, func() string {
		phases := "starting"
		agents := 0
		if record != nil {
			if len(record.Phases) > 0 {
				phases = strings.Join(record.Phases, " → ")
			}
			agents = record.Agents
		}
		return fmt.Sprintf("Team %s (%s): %s, %d agents started", resolved.Team.Name, resolved.Mode, phases, agents)
	})
	defer func() {
		stopTicker()
		if FinishTeamRunHook != nil {
			status := "failed"
			if succeeded {
				status = "completed"
			}
			FinishTeamRunHook(run.RunID, status)
		}
	}()

	execute := func() TeamExecutionResult {
		if StartTeamWorkflowRunHook == nil {
			return TeamExecutionResult{Success: false, Error: "workflow runtime is not available"}
		}
		return StartTeamWorkflowRunHook(plan, &resolved, context)
	}
	var result TeamExecutionResult
	if RunInTeamRunScopeHook != nil {
		result = RunInTeamRunScopeHook(run.RunID, execute)
	} else {
		result = execute()
	}
	if !result.Success {
		message := result.Error
		if message == "" {
			message = "failed"
		}
		return teamFailure(toolText("tools.summonTeamWorkflowFailed",
			"The {team} team workflow run failed: {message}",
			map[string]any{"team": resolved.Team.Name, "message": message}))
	}
	succeeded = true
	verdict := result.Verdict
	if verdict == "" {
		verdict = ParseVerdict(result.Response)
	}
	return FormatSubagentToolResult(SubagentToolResultShape{
		Success:  true,
		Response: result.Response,
		Verdict:  verdict,
	}, NoteVerificationOutcome(verdict))
}

func runLegacySummon(resolved ResolvedSummon, context *ToolRunContext) string {
	if ResolveAgentState(resolved.Lead.Name) == nil {
		return teamFailure(toolText("tools.summonTeamUnresolvedLead",
			"Could not resolve the lead {name} for team {team}.",
			map[string]any{"name": resolved.Lead.Name, "team": resolved.Team.Name}))
	}
	if currentEngineSessionIDForRun() == "" {
		return teamFailure(toolText("tools.noActiveSession", "No active session found", nil))
	}
	run := beginSummonLedger(resolved)
	succeeded := false
	defer func() {
		if FinishTeamRunHook != nil {
			status := "failed"
			if succeeded {
				status = "completed"
			}
			FinishTeamRunHook(run.RunID, status)
		}
	}()
	var result TeamExecutionResult
	if RunLegacyTeamSummonHook != nil {
		if RunInTeamRunScopeHook != nil {
			result = RunInTeamRunScopeHook(run.RunID, func() TeamExecutionResult {
				return RunLegacyTeamSummonHook(&resolved, context)
			})
		} else {
			result = RunLegacyTeamSummonHook(&resolved, context)
		}
	} else {
		result = TeamExecutionResult{Success: false, Error: "subagent runtime is not available"}
	}
	succeeded = result.Success
	if !result.Success {
		message := result.Error
		if message == "" {
			message = result.Response
		}
		if message == "" {
			message = toolText("tools.summonTeamFailed",
				"The {team} lead failed before reporting: {message}",
				map[string]any{"team": resolved.Team.Name, "message": "no report"})
		}
		return teamFailure(message)
	}
	nudge := NoteVerificationOutcome(result.Verdict)
	return FormatSubagentToolResult(SubagentToolResultShape{
		Success:  true,
		Response: result.Response,
		Verdict:  result.Verdict,
	}, nudge)
}

// SUMMON_TEAM_TOOL_META 是 SummonTeam 工具元信息。
var SUMMON_TEAM_TOOL_META = &Tool{
	Name:          "SummonTeam",
	DisplayName:   "Summon Team",
	Description:   "Run a team on a task. A team is a roster of role templates; SummonTeam generates a workflow script from the roster and runs it deterministically, and this tool returns the lead's synthesized report. In auto mode the lead first plans assignments and chooses which of the selected members are needed; parallel dispatches every selected member together; serial runs them one at a time in order, handing each the previous reports. Members cannot message each other during the run, and they do not see this conversation, so state a self-contained goal. Use it for work that needs several experts; dispatch a single expert with Subagent instead, and write your own orchestration with the Workflow tool (roster members are available there as agentType role templates). No prior /team activation is needed: name a roster with team, or let the active or only roster be used. The user confirms the run (team, mode, members, limits) before it starts. Set TNT_TEAM_LEGACY=1 to restore the legacy lead-driven dispatch, where the lead plans and dispatches members itself and member briefs apply.",
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilitySelf,
	Parameters: ToolParametersSchema{
		Type: "object",
		Properties: map[string]ParameterSchema{
			"goal": {
				Type:        "string",
				Description: "What the whole team should accomplish: the objective, constraints, and anything already ruled out. Members do not see this conversation, so make it self-contained. Optional, but without it each member only does its role's standard pass.",
			},
			"team": {
				Type:        "string",
				Description: "Optional. Roster name to run, as listed by ListSubagents. Defaults to the active roster, or the only roster when just one is loaded.",
			},
			"mode": {
				Type:        "string",
				Enum:        []string{"auto", "parallel", "serial"},
				Description: "How the members run. auto lets the lead plan assignments and pick the needed subset, then runs them in parallel; parallel dispatches every selected member together; serial runs them one at a time in order. Defaults to auto.",
			},
			"members": {
				Type:        "array",
				Items:       &ParameterSchemaItems{Type: "string"},
				Description: "Member names in scope for this run, in order. Defaults to every non-lead member of the team. In parallel and serial mode every selected member is dispatched.",
			},
		},
	},
	Run: func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		return "", nil
	},
}

func isLegacyTeamDispatch() bool {
	if IsLegacyTeamDispatchHook != nil {
		return IsLegacyTeamDispatchHook()
	}
	return false
}

// summonTeamTool 构造 SummonTeam 工具。
func summonTeamTool() *Tool {
	tool := *SUMMON_TEAM_TOOL_META
	tool.Interruptible = ToolInterruptibilitySelf
	tool.Description = SUMMON_TEAM_TOOL_META.Description +
		" For deterministic multi-stage or large fan-out work, prefer the Workflow tool: roster members are available there as agentType role templates, and intermediate results stay out of your context."
	tool.Preprocess = func(args map[string]any) (PreprocessToolCallResult, error) {
		legacy := isLegacyTeamDispatch()
		resolved := resolveSummon(args, legacy)
		content := summonPlanPreview(resolved, legacy)
		if resolved.Error != "" {
			content = resolved.Error
		}
		return PreprocessToolCallResult{
			Args:    args,
			Preview: []ToolCallPreview{{Type: "text", Content: content}},
		}, nil
	}
	tool.Run = func(args map[string]any, context *ToolRunContext) (ToolRunResult, error) {
		legacy := isLegacyTeamDispatch()
		resolved := resolveSummon(args, legacy)
		if resolved.Error != "" {
			return teamFailure(resolved.Error), nil
		}
		if legacy {
			return runLegacySummon(resolved, context), nil
		}
		return runWorkflowSummon(resolved, context), nil
	}
	return &tool
}

// SummonTeamTool 是 SummonTeam 工具实例。
var SummonTeamTool = summonTeamTool()
