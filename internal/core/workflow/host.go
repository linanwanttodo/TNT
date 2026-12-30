// core workflow 运行时的 CLI 宿主端口：脚本里一次 agent() 调用变成一次普通
// 子代理派发，走与 Subagent 工具相同的执行器链。深度、restriction、权限、
// 会话持久化与用量记账因此都是派发链的，不是第二套实现。
//
// 这里嵌套 workflow 由构造保证不可能：Workflow 工具只提供给还能委派的运行
// （tools/registry 的 canDelegate），而 workflow 代理位于调用者下一层深度——
// 普通（深度 1/1）与团队领队（深度 2/2）两种情况都到委派上限——所以它的
// 工具集永远不会包含 Workflow（或 Subagent）。它的权限策略还把每个 "ask"
// 变成 "exclude"，而 Workflow 的默认策略是 "ask"。
//
// 跨批次模块（services/ModelService、subagent/executor、subagent/brief、
// subagent/get-agents、config/createLlmApi、session）尚未在 Go 侧落盘，
// 这里以 deps 字段注入，接线由后续批次在 hostWorkflowDispatch 装配。
//
// 来源：core/workflow/host.ts
package workflow

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/team"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// WorkflowChatOptions 是模型配置的聊天选项最小视图。
type WorkflowChatOptions struct {
	BaseSystemMessage any
}

// WorkflowModelConfig 是 host 侧需要的模型配置最小视图。
type WorkflowModelConfig struct {
	Name        string              `json:"name"`
	Model       string              `json:"model"`
	Roles       []string            `json:"roles"`
	ChatOptions WorkflowChatOptions `json:"chatOptions"`
}

// WorkflowModelState 对应 services 的 ModelServiceState。
type WorkflowModelState struct {
	LLMAPI    any                  `json:"llmApi"`
	Model     *WorkflowModelConfig `json:"model"`
	Assistant any                  `json:"assistant"`
}

// WorkflowDispatchableAgent 对应 subagent/get-agents 的 DispatchableAgent。
type WorkflowDispatchableAgent struct {
	Kind           string
	AllowedTools   []string
	DeniedTools    []string
	Restriction    string
	MaxTurns       int
	PermissionMode string
	Skills         []string
	Isolation      string
}

// WorkflowBriefInput 是 composeSubagentBrief 的入参。
type WorkflowBriefInput struct {
	MemberName  string
	Description string
	Prompt      string
	Restriction string
	DeniedTools []string
}

// WorkflowBriefOutput 是 composeSubagentBrief 的返回值。
type WorkflowBriefOutput struct {
	Prompt   string
	Composed bool
}

// WorkflowSubAgentRequest 是 executeSubAgent 的入参最小视图。
type WorkflowSubAgentRequest struct {
	State           WorkflowModelState
	Prompt          string
	ParentSessionID string
	AbortSignal     <-chan struct{}
	MaxTurns        int
	AllowedTools    []string
	HasAllowedTools bool
	PermissionMode  string
	Skills          []string
	Isolation       string
}

// WorkflowSubAgentUsage 是执行器返回的用量。
type WorkflowSubAgentUsage struct {
	SessionID        string
	PromptTokens     int
	CompletionTokens int
	CostUsd          float64
}

// WorkflowSubAgentResult 对应 subagent/executor 的 SubAgentResult。
type WorkflowSubAgentResult struct {
	Success  bool
	Response string
	Error    string
	Usage    *WorkflowSubAgentUsage
}

// ResolveAgentStateFunc 把可派发名称解析成可运行的模型状态。由拥有它的界面
// （tools/subagent）注入，本模块因此不必反向导入 tools 组。
type ResolveAgentStateFunc func(name string, state WorkflowModelState, activeTeam *team.TeamDefinition) *WorkflowModelState

// WorkflowDispatchDeps 是 createWorkflowDispatch 的依赖。
type WorkflowDispatchDeps struct {
	ResolveAgentState ResolveAgentStateFunc
	// BoundTeam 把派发绑定到已解析的名册：成员名只在该团队内解析（并算作
	// 活动团队），这样其它名册的同名成员永远不会被顶替。面向已解析团队的
	// 团队召唤 workflow 路径。
	BoundTeam                *team.TeamDefinition
	ModelServiceState        func() (WorkflowModelState, error)
	ParentSessionID          func() string
	Execute                  func(req WorkflowSubAgentRequest, onOutputUpdate func(string), onHistoryUpdate func([]any)) WorkflowSubAgentResult
	Teams                    func() []team.TeamDefinition
	ActiveTeamName           func() string
	GetAgentNames            func(state WorkflowModelState) []string
	ResolveDispatchableAgent func(name string, state WorkflowModelState, activeTeam *team.TeamDefinition) *WorkflowDispatchableAgent
	ComposeSubagentBrief     func(brief WorkflowBriefInput) WorkflowBriefOutput
	CreateLLMAPI             func(model *WorkflowModelConfig) any
	FindModelByName          func(state WorkflowModelState, name string) *WorkflowModelConfig
}

type resolvedAgent struct {
	state            WorkflowModelState
	dispatchable     *WorkflowDispatchableAgent
	executorResolves bool
}

func findRosterTeam(name string, teams []team.TeamDefinition, activeTeamName string) *team.TeamDefinition {
	for index := range teams {
		if teams[index].Name == activeTeamName {
			for _, member := range teams[index].Members {
				if member.Name == name {
					return &teams[index]
				}
			}
		}
	}
	// 团队名册同时是 workflow 角色模板：任何名册成员都可按名作为 agentType
	// 寻址，无论是否活动团队。第一个带该名称的名册胜出。
	for index := range teams {
		for _, member := range teams[index].Members {
			if member.Name == name {
				return &teams[index]
			}
		}
	}
	return nil
}

func (deps WorkflowDispatchDeps) createLLMAPI(model *WorkflowModelConfig) any {
	if deps.CreateLLMAPI != nil {
		return deps.CreateLLMAPI(model)
	}
	return nil
}

func (deps WorkflowDispatchDeps) agentNames(state WorkflowModelState) []string {
	if deps.GetAgentNames != nil {
		return deps.GetAgentNames(state)
	}
	return nil
}

func (deps WorkflowDispatchDeps) composeBrief(brief WorkflowBriefInput) WorkflowBriefOutput {
	if deps.ComposeSubagentBrief != nil {
		return deps.ComposeSubagentBrief(brief)
	}
	return WorkflowBriefOutput{Prompt: brief.Prompt}
}

func (deps WorkflowDispatchDeps) resolveAgent(req WorkflowAgentRequest, state WorkflowModelState, teams []team.TeamDefinition, activeTeamName string) (resolvedAgent, error) {
	if req.AgentType == "" {
		// 没指定角色：会话模型上的通用代理。
		sessionModel := state.Model
		if sessionModel == nil {
			return resolvedAgent{}, errors.New(LocalizedText(
				"workflow.noSessionModel",
				"No session model is configured for workflow agents.",
				nil,
			))
		}
		copied := *sessionModel
		copied.Name = "general-purpose"
		copied.Roles = []string{"subagent"}
		return resolvedAgent{
			state: WorkflowModelState{
				LLMAPI:    deps.createLLMAPI(&copied),
				Model:     &copied,
				Assistant: state.Assistant,
			},
			executorResolves: true,
		}, nil
	}

	rosterTeam := findRosterTeam(req.AgentType, teams, activeTeamName)
	if deps.ResolveAgentState == nil {
		return resolvedAgent{}, unknownAgentTypeError(deps, req.AgentType, state, teams)
	}
	resolved := deps.ResolveAgentState(req.AgentType, state, rosterTeam)
	if resolved == nil {
		return resolvedAgent{}, unknownAgentTypeError(deps, req.AgentType, state, teams)
	}
	var dispatchable *WorkflowDispatchableAgent
	if deps.ResolveDispatchableAgent != nil {
		dispatchable = deps.ResolveDispatchableAgent(req.AgentType, state, rosterTeam)
	}
	executorResolves := true
	if dispatchable != nil && dispatchable.Kind == "team" && (rosterTeam == nil || rosterTeam.Name != activeTeamName) {
		executorResolves = false
	}
	return resolvedAgent{
		state:            *resolved,
		dispatchable:     dispatchable,
		executorResolves: executorResolves,
	}, nil
}

func unknownAgentTypeError(deps WorkflowDispatchDeps, name string, state WorkflowModelState, teams []team.TeamDefinition) error {
	known := []string{}
	seen := map[string]struct{}{}
	add := func(value string) {
		if _, exists := seen[value]; !exists {
			seen[value] = struct{}{}
			known = append(known, value)
		}
	}
	for _, agentName := range deps.agentNames(state) {
		add(agentName)
	}
	for _, candidate := range teams {
		for _, member := range candidate.Members {
			add(member.Name)
		}
	}
	agents := strings.Join(known, ", ")
	if agents == "" {
		agents = "none"
	}
	return errors.New(LocalizedText(
		"workflow.unknownAgentType",
		`Unknown workflow agentType "{name}". Available agents: {agents}.`,
		map[string]any{"name": name, "agents": agents},
	))
}

// applyModelOverride 应用脚本显式给的 `model`。名册 model 字段过期时回退到
// 会话模型；脚本点名的模型是指令，未知名称必须是错误，绝不静默替换。代理
// 的人设（基础系统消息）保留。
func (deps WorkflowDispatchDeps) applyModelOverride(resolved resolvedAgent, modelName string, state WorkflowModelState) (WorkflowModelState, error) {
	var found *WorkflowModelConfig
	if deps.FindModelByName != nil {
		found = deps.FindModelByName(state, modelName)
	}
	if found == nil {
		return WorkflowModelState{}, errors.New(LocalizedText(
			"workflow.unknownModel",
			`Unknown workflow model "{name}": no configured model matches that name or id.`,
			map[string]any{"name": modelName},
		))
	}
	current := resolved.state.Model
	model := *found
	if current != nil && current.Name != "" {
		model.Name = current.Name
	}
	model.Roles = []string{"subagent"}
	baseSystemMessage := any(nil)
	if current != nil && current.ChatOptions.BaseSystemMessage != nil {
		baseSystemMessage = current.ChatOptions.BaseSystemMessage
	}
	model.ChatOptions = WorkflowChatOptions{BaseSystemMessage: baseSystemMessage}
	return WorkflowModelState{
		LLMAPI:    deps.createLLMAPI(&model),
		Model:     &model,
		Assistant: state.Assistant,
	}, nil
}

var writeToolNames = []string{
	"Edit",
	"Write",
	"MultiEdit",
	"ApplyPatch",
	"Delete",
	"NotebookEdit",
	"Create",
	"Exit",
	"Checklist",
	"UploadArtifact",
	"Computer",
}

// narrowedAllowlist 在执行器看不到名册成员 info 时复现其 restriction 与
// deniedTools。只由内置工具名构成，所以这类成员的 MCP 工具也一并砍掉——比
// 名册承诺更窄，绝不更宽。
func narrowedAllowlist(dispatchable *WorkflowDispatchableAgent) ([]string, bool) {
	excluded := map[string]struct{}{}
	for _, name := range []string{
		"Workflow",
		"Subagent",
		"SummonTeam",
		"ListSubagents",
		"AssignTeamModel",
		"TaskOutput",
		"TaskStop",
	} {
		excluded[name] = struct{}{}
	}
	for _, name := range dispatchable.DeniedTools {
		excluded[name] = struct{}{}
	}
	switch dispatchable.Restriction {
	case "readonly":
		for _, name := range append(append([]string{}, writeToolNames...), "Bash") {
			excluded[name] = struct{}{}
		}
	case "no-writes":
		for _, name := range writeToolNames {
			excluded[name] = struct{}{}
		}
	}
	if len(excluded) == 0 {
		if dispatchable.AllowedTools != nil {
			return append([]string{}, dispatchable.AllowedTools...), true
		}
		return nil, false
	}
	var base []string
	if dispatchable.AllowedTools != nil {
		base = dispatchable.AllowedTools
	} else {
		// 默认策略表列出每个内置工具；这是排除集合的基底（MCP 工具也被砍掉）。
		for _, policy := range permissions.GetDefaultToolPolicies() {
			if policy.Tool != "*" {
				base = append(base, policy.Tool)
			}
		}
	}
	result := make([]string, 0, len(base))
	for _, name := range base {
		if _, blocked := excluded[name]; !blocked {
			result = append(result, name)
		}
	}
	return result, true
}

type dispatchContext struct {
	state            WorkflowModelState
	dispatchable     *WorkflowDispatchableAgent
	executorResolves bool
	parentSessionID  string
	modelLabel       string
}

func (deps WorkflowDispatchDeps) resolveDispatchContext(req WorkflowAgentRequest) (dispatchContext, error) {
	if deps.ModelServiceState == nil {
		return dispatchContext{}, errors.New(LocalizedText(
			"workflow.noSessionModel",
			"No session model is configured for workflow agents.",
			nil,
		))
	}
	state, err := deps.ModelServiceState()
	if err != nil {
		return dispatchContext{}, err
	}
	var teams []team.TeamDefinition
	activeTeamName := ""
	if deps.BoundTeam != nil {
		teams = []team.TeamDefinition{*deps.BoundTeam}
		activeTeamName = deps.BoundTeam.Name
	} else {
		if deps.Teams != nil {
			teams = deps.Teams()
		} else {
			teams = team.LoadTeams(util.WorkspaceRoot(nil))
		}
		if deps.ActiveTeamName != nil {
			activeTeamName = deps.ActiveTeamName()
		}
	}
	resolved, err := deps.resolveAgent(req, state, teams, activeTeamName)
	if err != nil {
		return dispatchContext{}, err
	}
	effectiveState := resolved.state
	if req.Model != "" {
		effectiveState, err = deps.applyModelOverride(resolved, req.Model, state)
		if err != nil {
			return dispatchContext{}, err
		}
	}
	parentSessionID := ""
	if deps.ParentSessionID != nil {
		parentSessionID = deps.ParentSessionID()
	}
	if parentSessionID == "" {
		return dispatchContext{}, errors.New(LocalizedText(
			"workflow.noActiveSession",
			"No active session to dispatch workflow agents from.",
			nil,
		))
	}
	modelLabel := ""
	if effectiveState.Model != nil {
		if effectiveState.Model.Model != "" {
			modelLabel = effectiveState.Model.Model
		} else {
			modelLabel = effectiveState.Model.Name
		}
	}
	return dispatchContext{
		state:            effectiveState,
		dispatchable:     resolved.dispatchable,
		executorResolves: resolved.executorResolves,
		parentSessionID:  parentSessionID,
		modelLabel:       modelLabel,
	}, nil
}

// buildWorkflowBrief：运行时按 req.schema 校验结果，所以 schema 必须传给
// 模型；否则代理用散文回答，运行因它从不知情的校验失败。
func (deps WorkflowDispatchDeps) buildWorkflowBrief(req WorkflowAgentRequest, dispatchable *WorkflowDispatchableAgent) WorkflowBriefOutput {
	prompt := req.Prompt
	if req.Schema != nil {
		data, err := json.MarshalIndent(req.Schema, "", "  ")
		if err == nil {
			prompt = prompt + "\n\n---\nYour final answer must be a single JSON value (no prose, no markdown fences) conforming to this JSON Schema:\n" + string(data)
		}
	}
	memberName := req.AgentType
	if memberName == "" {
		memberName = "general-purpose"
	}
	input := WorkflowBriefInput{
		MemberName:  memberName,
		Description: req.Label,
		Prompt:      prompt,
	}
	if dispatchable != nil {
		input.Restriction = dispatchable.Restriction
		input.DeniedTools = dispatchable.DeniedTools
	}
	return deps.composeBrief(input)
}

type dispatchReporters struct {
	toolCalls       map[string]WorkflowToolCallInfo
	order           []string
	onOutputUpdate  func(output string)
	onHistoryUpdate func(items []any)
}

// 时间线的实时细节：解析后的模型在派发前已知；工具调用与输出从执行器的
// history/output 回调流入。token 用量只有落定才知道（执行器在结果里报告），
// 所以不做实时上报。
func createDispatchReporters(report WorkflowProgressReporter, modelLabel string, attempt int) *dispatchReporters {
	reporters := &dispatchReporters{toolCalls: map[string]WorkflowToolCallInfo{}}
	if report != nil && modelLabel != "" {
		report(WorkflowAgentProgress{Model: modelLabel})
	}
	if report != nil && attempt > 1 {
		report(WorkflowAgentProgress{OutputDelta: "\n"})
	}
	previousOutput := ""
	reporters.onOutputUpdate = func(output string) {
		delta := output
		if strings.HasPrefix(output, previousOutput) {
			delta = output[len(previousOutput):]
		}
		previousOutput = output
		if delta != "" && report != nil {
			report(WorkflowAgentProgress{OutputDelta: delta})
		}
	}
	reporters.onHistoryUpdate = func(items []any) {
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				continue
			}
			states, _ := record["toolCallStates"].([]any)
			for _, rawState := range states {
				state, ok := rawState.(map[string]any)
				if !ok {
					continue
				}
				statusValue, _ := state["status"].(string)
				status := "running"
				switch statusValue {
				case "done":
					status = "completed"
				case "errored", "canceled":
					status = "failed"
				}
				toolCallID, _ := state["toolCallId"].(string)
				name := ""
				if toolCall, ok := state["toolCall"].(map[string]any); ok {
					if function, ok := toolCall["function"].(map[string]any); ok {
						name, _ = function["name"].(string)
					}
				}
				existing, exists := reporters.toolCalls[toolCallID]
				if !exists || existing.Status != status || existing.Name != name {
					call := WorkflowToolCallInfo{ID: toolCallID, Name: name, Status: status}
					if _, seen := reporters.toolCalls[toolCallID]; !seen {
						reporters.order = append(reporters.order, toolCallID)
					}
					reporters.toolCalls[toolCallID] = call
					if report != nil {
						callCopy := call
						report(WorkflowAgentProgress{ToolCall: &callCopy})
					}
				}
			}
		}
	}
	return reporters
}

func (r *dispatchReporters) list() []WorkflowToolCallInfo {
	calls := make([]WorkflowToolCallInfo, 0, len(r.toolCalls))
	for _, id := range r.order {
		calls = append(calls, r.toolCalls[id])
	}
	return calls
}

func resolveDispatchAllowedTools(context dispatchContext) ([]string, bool) {
	if context.executorResolves {
		if context.dispatchable != nil && context.dispatchable.AllowedTools != nil {
			return append([]string{}, context.dispatchable.AllowedTools...), true
		}
		return nil, false
	}
	if context.dispatchable != nil {
		return narrowedAllowlist(context.dispatchable)
	}
	return nil, false
}

func buildDispatchError(result WorkflowSubAgentResult, modelLabel string, toolCalls *dispatchReporters) error {
	// 把失败子代理的用量挂在 rejection 上：core 运行时按 error.usage 记账，
	// 一串昂贵的失败也花不穿预算上限。
	message := result.Error
	if message == "" {
		message = result.Response
	}
	if message == "" {
		message = LocalizedText("workflow.agentFailed", "Workflow agent failed.", nil)
	}
	dispatchErr := &WorkflowDispatchError{Message: message}
	if result.Usage != nil {
		if result.Usage.SessionID != "" {
			dispatchErr.SessionID = result.Usage.SessionID
			dispatchErr.SessionOpenable = true
		}
		dispatchErr.Usage = &UsageTotals{
			PromptTokens:     result.Usage.PromptTokens,
			CompletionTokens: result.Usage.CompletionTokens,
			CostUsd:          result.Usage.CostUsd,
		}
	}
	if modelLabel != "" {
		dispatchErr.Model = modelLabel
	}
	if calls := toolCalls.list(); len(calls) > 0 {
		dispatchErr.ToolCalls = calls
	}
	return dispatchErr
}

func buildDispatchOutcome(result WorkflowSubAgentResult, modelLabel string, toolCalls *dispatchReporters) WorkflowAgentOutcome {
	outcome := WorkflowAgentOutcome{
		Text:  result.Response,
		Model: modelLabel,
	}
	if result.Usage != nil {
		outcome.SessionID = result.Usage.SessionID
		// 子会话由执行器持久化，所以这个 id 命名的是界面可以重新打开的会话。
		if result.Usage.SessionID != "" {
			outcome.SessionOpenable = true
		}
		outcome.Usage = &UsageTotals{
			PromptTokens:     result.Usage.PromptTokens,
			CompletionTokens: result.Usage.CompletionTokens,
			CostUsd:          result.Usage.CostUsd,
		}
	}
	if calls := toolCalls.list(); len(calls) > 0 {
		outcome.ToolCalls = calls
	}
	return outcome
}

// CreateWorkflowDispatch 按 deps 构造 workflow 宿主派发端口。
func CreateWorkflowDispatch(deps WorkflowDispatchDeps) WorkflowDispatch {
	return func(req WorkflowAgentRequest, signal <-chan struct{}, report WorkflowProgressReporter) (WorkflowAgentOutcome, error) {
		if req.Isolation != "" && req.Isolation != "worktree" {
			return WorkflowAgentOutcome{}, errors.New(LocalizedText(
				"workflow.unsupportedIsolation",
				`Unsupported workflow isolation "{isolation}": only "worktree" is available.`,
				map[string]any{"isolation": req.Isolation},
			))
		}
		context, err := deps.resolveDispatchContext(req)
		if err != nil {
			return WorkflowAgentOutcome{}, err
		}
		brief := deps.buildWorkflowBrief(req, context.dispatchable)
		reporters := createDispatchReporters(report, context.modelLabel, req.Attempt)
		if deps.Execute == nil {
			return WorkflowAgentOutcome{}, errors.New("workflow dispatch failed: subagent executor is not wired")
		}
		request := WorkflowSubAgentRequest{
			State:           context.state,
			Prompt:          brief.Prompt,
			ParentSessionID: context.parentSessionID,
			AbortSignal:     signal,
		}
		if context.dispatchable != nil {
			request.MaxTurns = context.dispatchable.MaxTurns
			request.PermissionMode = context.dispatchable.PermissionMode
			request.Skills = context.dispatchable.Skills
			request.Isolation = context.dispatchable.Isolation
		}
		if req.Isolation == "worktree" {
			request.Isolation = "worktree"
		}
		request.AllowedTools, request.HasAllowedTools = resolveDispatchAllowedTools(context)
		result := deps.Execute(request, reporters.onOutputUpdate, reporters.onHistoryUpdate)
		if !result.Success {
			return WorkflowAgentOutcome{}, buildDispatchError(result, context.modelLabel, reporters)
		}
		return buildDispatchOutcome(result, context.modelLabel, reporters), nil
	}
}

// HostWorkflowDispatch 把派发接到活跃服务上（供工具与斜杠命令使用）。
// 跨批次的服务装配（engine/engineServices）由后续批次在调用处提供；本函数
// 保留 TS 的装配形状：模型状态与父会话 id 都来自 engine services。
func HostWorkflowDispatch(resolveAgentState ResolveAgentStateFunc, boundTeam *team.TeamDefinition, deps WorkflowDispatchDeps) WorkflowDispatch {
	deps.ResolveAgentState = resolveAgentState
	deps.BoundTeam = boundTeam
	return CreateWorkflowDispatch(deps)
}
