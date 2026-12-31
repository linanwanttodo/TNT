// 子 agent 执行器：派发生命周期（启动、完成、失败、取消）、子聊天历史、
// 权限收窄、并发名额、深度与预算记账都在一处按顺序流转。
//
// 来源：core/subagent/executor.ts
package subagent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// DEFAULT_TEAM_MEMBER_TIMEOUT_MS 是团队成员的墙钟预算：允许真正的实现+测试周期，
// 又短到卡住的供应商能在同一对话里暴露出来。
const DEFAULT_TEAM_MEMBER_TIMEOUT_MS int64 = 15 * 60 * 1000

const MAX_TEAMMATE_IDLE_BLOCKS = 3

// structuredOutputMaxRetries 是 strict 契约失败后补问一次的次数。
const structuredOutputMaxRetries = 1

// CANCELLED_NOTICE 是用户停止后留在子转录里的宿主提示。
const CANCELLED_NOTICE = "Subagent execution was cancelled by the user."

// ChildChatHistory 是托管子运行的聊天历史端口：与执行器持久化的子转录是同一份数组，
// 引擎追加落在子历史里而不会落到父宿主里。
type ChildChatHistory struct {
	history []core.ChatHistoryItem
}

// NewChildChatHistory 构造子聊天历史。
func NewChildChatHistory(history []core.ChatHistoryItem) *ChildChatHistory {
	return &ChildChatHistory{history: history}
}

// IsReady 实现 ChatHistoryPort。
func (h *ChildChatHistory) IsReady() bool { return true }

// GetHistory 返回历史副本。
func (h *ChildChatHistory) GetHistory() []core.ChatHistoryItem {
	return append([]core.ChatHistoryItem{}, h.history...)
}

// GetHistoryForLLM 返回供 LLM 使用的历史副本。
func (h *ChildChatHistory) GetHistoryForLLM(_ *int) []core.ChatHistoryItem {
	return h.GetHistory()
}

// AddUserMessage 追加一条用户消息。
func (h *ChildChatHistory) AddUserMessage(content any, contextItems ...any) core.ChatHistoryItem {
	items := make([]core.ContextItemWithID, 0, len(contextItems))
	for _, item := range contextItems {
		if typed, ok := item.(core.ContextItemWithID); ok {
			items = append(items, typed)
		}
	}
	entry := util.CreateHistoryItem(core.ChatMessage{Role: "user", Content: content}, items)
	h.history = append(h.history, entry)
	return entry
}

func toolCallRawArgumentString(tc map[string]any) string {
	arguments, hasArgs := tc["arguments"]
	if text, ok := arguments.(string); ok {
		return text
	}
	if fn, ok := tc["function"].(map[string]any); ok {
		if args, ok := fn["arguments"].(string); ok {
			return args
		}
	}
	if arguments == nil {
		if fn, ok := tc["function"].(map[string]any); ok {
			if fn["arguments"] == nil {
				return "{}"
			}
			return fmt.Sprint(fn["arguments"])
		}
		return "{}"
	}
	if !hasArgs {
		return "{}"
	}
	encoded, err := json.Marshal(arguments)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

// AddAssistantMessage 追加一条助手消息（含工具调用状态）。
func (h *ChildChatHistory) AddAssistantMessage(content string, toolCalls []map[string]any, usage *core.Usage, reasoning string) core.ChatHistoryItem {
	message := core.ChatMessage{Role: "assistant", Content: content}
	states := make([]core.ToolCallState, 0, len(toolCalls))
	for _, tc := range toolCalls {
		id, _ := tc["id"].(string)
		name := ""
		if fn, ok := tc["function"].(map[string]any); ok {
			if fnName, ok := fn["name"].(string); ok {
				name = fnName
			}
		}
		if name == "" {
			if direct, ok := tc["name"].(string); ok {
				name = direct
			}
		}
		rawArgs := toolCallRawArgumentString(tc)
		parsedArgs := map[string]any{}
		if arguments, ok := tc["arguments"].(map[string]any); ok {
			parsedArgs = arguments
		} else if err := json.Unmarshal([]byte(rawArgs), &parsedArgs); err != nil {
			parsedArgs = map[string]any{}
		}
		message.ToolCalls = append(message.ToolCalls, core.ToolCallDelta{
			ID:   id,
			Type: "function",
			Function: &core.ToolCallFunction{
				Name:      name,
				Arguments: rawArgs,
			},
		})
		states = append(states, core.ToolCallState{
			ToolCallID: id,
			ToolCall: core.ToolCall{
				ID:   id,
				Type: "function",
				Function: core.ToolCallFunction{
					Name:      name,
					Arguments: rawArgs,
				},
			},
			Status:     "generated",
			ParsedArgs: parsedArgs,
		})
	}
	if usage != nil {
		message.Usage = usage
	}
	item := util.CreateHistoryItem(message, []core.ContextItemWithID{}, states)
	if strings.TrimSpace(reasoning) != "" {
		now := time.Now().UnixMilli()
		item.Reasoning = &core.Reasoning{
			Active:  false,
			Text:    reasoning,
			StartAt: now,
			EndAt:   &now,
		}
	}
	h.history = append(h.history, item)
	return item
}

// AddHistoryItem 追加一条已构造的历史条目。
func (h *ChildChatHistory) AddHistoryItem(item core.ChatHistoryItem) core.ChatHistoryItem {
	h.history = append(h.history, item)
	return item
}

// SetHistory 整体替换历史。
func (h *ChildChatHistory) SetHistory(history []core.ChatHistoryItem) {
	h.history = append([]core.ChatHistoryItem{}, history...)
}

func (h *ChildChatHistory) findToolCallState(toolCallID string) *core.ToolCallState {
	for i := len(h.history) - 1; i >= 0; i-- {
		states := h.history[i].ToolCallStates
		for j := range states {
			if states[j].ToolCallID == toolCallID {
				return &states[j]
			}
		}
	}
	return nil
}

// AddToolResult 记录工具结果；内容在存储前脱敏。
func (h *ChildChatHistory) AddToolResult(toolCallID, result string, status ...string) {
	state := h.findToolCallState(toolCallID)
	if state == nil {
		return
	}
	toolStatus := "done"
	if len(status) > 0 {
		toolStatus = status[0]
	}
	state.Status = toolStatus
	redacted := util.RedactSecretsForModel(result, nil)
	state.Output = []core.ContextItem{{
		Name:        "Tool Result",
		Description: "Tool execution result",
		Content:     redacted.Text,
	}}
}

// UpdateToolStatus 更新工具调用状态。
func (h *ChildChatHistory) UpdateToolStatus(toolCallID, status string) {
	state := h.findToolCallState(toolCallID)
	if state != nil {
		state.Status = status
	}
}

// ---- 与尚未落盘批次的集成钩子 -------------------------------------------------

// RunAgentTurnHook 是会话控制器 runAgentTurn 的接入点。
type AgentTurnCallbacks struct {
	OnContent    func(content string)
	OnToolResult func(result string)
}

// AgentTurnOverrides 是传给引擎的覆盖项。
type AgentTurnOverrides struct {
	MaxSteps      *int
	Advertise     permissions.AdvertiseBasis
	SystemMessage string
	PrefixScope   string
	AgentType     string
	SessionID     string
	Permissions   permissions.ToolPermissions
	IsHeadless    bool
	CanDelegate   bool
}

// AgentTurnRequest 是一次子 agent 轮次的请求。
type AgentTurnRequest struct {
	ChatHistory *ChildChatHistory
	Model       *SubAgentModel
	LLMAPI      any
	Context     context.Context
	Overrides   AgentTurnOverrides
	Callbacks   AgentTurnCallbacks
}

// RunAgentTurnHook 由会话控制器注入；未注入时子运行失败并报错。
var RunAgentTurnHook func(ctx context.Context, request AgentTurnRequest) error

// ChildEngineContext 是宿主化子运行的引擎服务信息。
type ChildEngineContext struct {
	Agent         *ModelServiceState
	ChatHistory   *ChildChatHistory
	SystemMessage string
	ChildSession  string
	Permissions   permissions.ToolPermissions
	Mode          permissions.PermissionMode
}

// RunWithChildEngineServicesHook 由宿主注入：在子引擎服务下运行一轮。
var RunWithChildEngineServicesHook func(ctx context.Context, parent *engine.EngineServices, child ChildEngineContext, run func(context.Context) error) error

// SkillPreload 是技能预加载条目。
type SkillPreload struct {
	Name    string
	Content string
	Enabled *bool
}

// LoadMarkdownSkillsHook 是技能加载器接入点。
var LoadMarkdownSkillsHook func(ctx context.Context) []SkillPreload

// LoadTeamsHook 是团队加载器接入点。
var LoadTeamsHook func(workspaceRoot string) []*TeamDefinition

// GetSessionActiveTeamHook 返回当前会话的活动团队名。
var GetSessionActiveTeamHook func(ctx context.Context) string

// TeamRunMember 是团队运行中的成员句柄。
type TeamRunMember struct {
	RunID string
}

// TeamMemberResult 是成员结束记录。
type TeamMemberResult struct {
	Success           bool
	Cancelled         bool
	SubagentSessionID string
	Report            string
	Error             string
}

// 团队运行每个成员的生命周期钩子。
var (
	GetCurrentTeamRunMemberHook func(ctx context.Context, agentType string) *TeamRunMember
	StartTeamMemberRunHook      func(runID, agentType, modelLabel string)
	FinishTeamMemberRunHook     func(runID, agentType string, result TeamMemberResult)
)

// 用户中断事件注册（TS escapeEvents）。
var (
	escapeHandlersMu sync.Mutex
	escapeHandlers   = map[int]func(){}
	escapeSeq        int
)

// RegisterUserEscapeHandler 注册用户中断回调并返回移除函数。
func RegisterUserEscapeHandler(handler func()) func() {
	escapeHandlersMu.Lock()
	escapeSeq++
	id := escapeSeq
	escapeHandlers[id] = handler
	escapeHandlersMu.Unlock()
	return func() {
		escapeHandlersMu.Lock()
		delete(escapeHandlers, id)
		escapeHandlersMu.Unlock()
	}
}

// EmitUserEscape 触发所有已注册的中断回调。
func EmitUserEscape() {
	escapeHandlersMu.Lock()
	handlers := make([]func(), 0, len(escapeHandlers))
	for _, handler := range escapeHandlers {
		handlers = append(handlers, handler)
	}
	escapeHandlersMu.Unlock()
	for _, handler := range handlers {
		handler()
	}
}

// ---- 结果与选项 ---------------------------------------------------------------

// SubAgentResult 是一次子 agent 执行的结果。
type SubAgentResult struct {
	Usage   *SubagentUsageReport
	Verdict *SubAgentVerdict
	// Structured 是给了 outputSchema 时的校验结果；没有 schema 时为 nil。
	Structured     *StructuredOutput
	Response       string
	Error          string
	ChildSessionID string
	Success        bool
	// FalseCompletion 报告子代理自称完成但被宿主证据账本拒绝。
	FalseCompletion bool
}

// ForkRequest 是 fork 子代理时继承父上下文的输入。
type ForkRequest struct {
	// ParentSystemMessage 缺省时用父运行上下文的系统提示。
	ParentSystemMessage string
	ParentHistory       []core.ChatHistoryItem
	MaxContextTokens    int
	RecentTurns         int
	Model               utils.ModelConfig
	Summary             string
	// AllowWrites 为 true 时 fork 子代理保留父工具池的写权限；默认只读。
	AllowWrites bool
}

// SubAgentExecutionOptions 是执行子 agent 的选项。
type SubAgentExecutionOptions struct {
	Agent              *ModelServiceState
	Prompt             string
	ParentSessionID    string
	AbortContext       context.Context
	AbortCancel        context.CancelFunc
	OnOutputUpdate     func(output string)
	ParentContext      *AgentRunContext
	MaxDelegationDepth *int
	MemberTimeoutMs    *int64
	ChildSessionID     *string
	InitialHistory     []core.ChatHistoryItem
	Runtime            *SubagentRun
	RealmID            *RealmID
	OnHistoryUpdate    func(history []core.ChatHistoryItem)
	MaxTurns           *int
	AllowedTools       []string
	PermissionMode     *permissions.PermissionMode
	Restriction        *SubagentRestriction
	DeniedTools        []string
	Skills             []string
	Isolation          *string
	WorkspaceRoot      *string
	// Fork 非空时子 agent 继承父系统提示前缀与最近历史（按预算截断）。
	Fork *ForkRequest
	// OutputSchema 非空时按 schema 校验子 agent 报告，SchemaMode 默认 strict。
	OutputSchema json.RawMessage
	SchemaMode   SchemaMode
}

// TeamMemberTimeoutMs 返回环境变量配置的成员超时（毫秒）；非法值回退默认。
func TeamMemberTimeoutMs() int64 {
	raw := strings.TrimSpace(os.Getenv("TNT_TEAM_MEMBER_TIMEOUT_MS"))
	if raw == "" {
		return DEFAULT_TEAM_MEMBER_TIMEOUT_MS
	}
	value, err := strconv.ParseFloat(raw, 64)
	if err != nil || value <= 0 || value != float64(int64(value)) {
		return DEFAULT_TEAM_MEMBER_TIMEOUT_MS
	}
	return int64(value)
}

func buildAgentSystemMessage(ctx context.Context, agent *ModelServiceState, mode string, dispatchablePrompt string, skills []string) string {
	baseMessage := ""
	if engine.HasEngineServices(ctx) {
		services := engine.GetEngineServices(ctx)
		if services != nil && services.SystemMessage != nil {
			if text, err := services.SystemMessage.GetSystemMessage(mode); err == nil {
				baseMessage = text
			}
		}
	}
	agentPrompt := ""
	if agent != nil && agent.Model != nil && agent.Model.ChatOptions != nil {
		agentPrompt = agent.Model.ChatOptions.BaseSystemMessage
	}
	if agentPrompt == "" {
		agentPrompt = dispatchablePrompt
	}
	parts := make([]string, 0, 3)
	if baseMessage != "" {
		parts = append(parts, baseMessage)
	}
	if agentPrompt != "" {
		parts = append(parts, agentPrompt)
	}
	if len(skills) > 0 && LoadMarkdownSkillsHook != nil {
		available := LoadMarkdownSkillsHook(ctx)
		preloaded := make([]string, 0)
		for _, name := range skills {
			for _, skill := range available {
				if skill.Name == name && (skill.Enabled == nil || *skill.Enabled) {
					preloaded = append(preloaded, "<skill_name>"+skill.Name+"</skill_name>\n<skill_content>"+skill.Content+"</skill_content>")
					break
				}
			}
		}
		if len(preloaded) > 0 {
			parts = append(parts, "<preloaded_skills>\n"+strings.Join(preloaded, "\n\n")+"\n</preloaded_skills>")
		}
	}
	return strings.Join(parts, "\n\n")
}

func resolvedModelLabel(agent *ModelServiceState) *string {
	if agent == nil || agent.Model == nil {
		return nil
	}
	if agent.Model.Model != "" {
		value := agent.Model.Model
		return &value
	}
	if agent.Model.Name != "" {
		value := agent.Model.Name
		return &value
	}
	return nil
}

func resolveParentAndDepth(ctx context.Context, options SubAgentExecutionOptions, ambient *DispatchScope) (*AgentRunContext, int) {
	maxDepth := DEFAULT_MAX_SUBAGENT_DEPTH
	if options.MaxDelegationDepth != nil {
		maxDepth = *options.MaxDelegationDepth
	} else if ambient != nil {
		maxDepth = ambient.MaxDelegationDepth
	}
	if options.ParentContext != nil {
		return options.ParentContext, maxDepth
	}
	if ambient != nil && ambient.Context != nil {
		return ambient.Context, maxDepth
	}
	hosted := engine.HasEngineServices(ctx)
	delegationDepth := 0
	if !hosted {
		delegationDepth = CurrentSessionDelegationDepth()
	}
	parentMode := permissions.PermissionModeDefault
	parentPermissions := permissions.ToolPermissions{Policies: permissions.GetDefaultToolPolicies()}
	isHeadless := true
	if engine.HasEngineServices(ctx) {
		services := engine.GetEngineServices(ctx)
		if services != nil && services.ToolPermissions != nil {
			state := services.ToolPermissions.GetState()
			parentMode = state.CurrentMode
			isHeadless = services.ToolPermissions.IsHeadless()
			if typed, ok := state.Permissions.(permissions.ToolPermissions); ok {
				parentPermissions = typed
			}
		}
	}
	abortCtx := options.AbortContext
	if abortCtx == nil {
		abortCtx = context.Background()
	}
	parent := &AgentRunContext{
		ID:              options.ParentSessionID,
		DelegationDepth: delegationDepth,
		SystemMessage:   "",
		Permissions:     parentPermissions,
		Mode:            parentMode,
		AbortSignal:     abortCtx,
		Advertise: permissions.AdvertiseBasis{
			Permissions: parentPermissions,
			IsHeadless:  isHeadless,
			Mode:        parentMode,
		},
	}
	return parent, maxDepth
}

// CurrentSessionDelegationDepth 由会话层注入当前会话持久化的委派深度。
var CurrentSessionDelegationDepth = func() int { return 0 }

func createRunAbortContext(base context.Context, isolated bool) (context.Context, context.CancelFunc) {
	if !isolated {
		return base, func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	if base != nil {
		if base.Err() != nil {
			cancel()
		} else {
			go func() {
				select {
				case <-base.Done():
					cancel()
				case <-ctx.Done():
				}
			}()
		}
	}
	return ctx, cancel
}

func runTurnWithTimeout(ctx context.Context, runTurn func() error, cancel context.CancelFunc, agentType string, timeoutMs int64) error {
	timedOut := make(chan error, 1)
	timer := time.AfterFunc(time.Duration(timeoutMs)*time.Millisecond, func() {
		if cancel != nil {
			cancel()
		}
		minutes := int64((timeoutMs + 30_000) / 60_000)
		if minutes < 1 {
			minutes = 1
		}
		timedOut <- errors.New(i18n.T("subagent.teamMemberTimeout", map[string]any{"name": agentType, "minutes": minutes}))
	})
	defer timer.Stop()
	done := make(chan error, 1)
	go func() { done <- runTurn() }()
	select {
	case err := <-done:
		return err
	case err := <-timedOut:
		return err
	}
}

type memberBookkeeping struct {
	memberFinished bool
}

func throwIfCancelled(ctx context.Context) error {
	if ctx == nil || ctx.Err() == nil {
		return nil
	}
	return &abortError{message: CANCELLED_NOTICE}
}

type abortError struct{ message string }

func (e *abortError) Error() string { return e.message }
func (e *abortError) Name() string  { return "AbortError" }

func usageReportOf(child *SessionSnapshot) *SubagentUsageReport {
	if child == nil || child.Usage == nil {
		return nil
	}
	return &SubagentUsageReport{
		PromptTokens:     float64(child.Usage.PromptTokens),
		CompletionTokens: float64(child.Usage.CompletionTokens),
		CostUsd:          child.Usage.TotalCost,
		SessionID:        child.SessionID,
	}
}

func narrowerRestriction(definition, caller *SubagentRestriction) *SubagentRestriction {
	if definition != nil && *definition == RestrictionReadonly {
		return definition
	}
	if caller != nil && *caller == RestrictionReadonly {
		return caller
	}
	if definition != nil {
		return definition
	}
	return caller
}

func mergeDeniedTools(definition, caller []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(definition)+len(caller))
	for _, name := range append(append([]string{}, definition...), caller...) {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	return out
}

func isCancelledFailure(ctx context.Context, err error) bool {
	if ctx != nil && ctx.Err() != nil {
		return true
	}
	if err == nil {
		return false
	}
	lower := strings.ToLower(err.Error())
	return strings.Contains(lower, "cancelled by the user")
}

func failureMessage(cancelled bool, err error) string {
	if cancelled {
		return CANCELLED_NOTICE
	}
	if err == nil {
		return ""
	}
	return err.Error()
}

// ExecuteSubAgent 在子会话中执行一个子 agent。
func ExecuteSubAgent(ctx context.Context, options SubAgentExecutionOptions) *SubAgentResult {
	agent := options.Agent
	agentType := "agent"
	if agent != nil && agent.Model != nil && agent.Model.Name != "" {
		agentType = agent.Model.Name
	}
	emit := func(event map[string]any) {
		PublishAgentEvent(event)
	}
	ambient := (*DispatchScope)(nil)
	if options.ParentContext == nil {
		ambient = CurrentDispatchScope(ctx)
	}
	var teamMember *TeamRunMember
	if GetCurrentTeamRunMemberHook != nil {
		teamMember = GetCurrentTeamRunMemberHook(ctx, agentType)
	}
	memberSlotHeld := false
	globalSlotHeld := false
	bookkeeping := memberBookkeeping{}
	var detachAbort func()
	var escapeHandler func()
	chatHistory := []core.ChatHistoryItem{}
	var childSessionID *string
	if options.ChildSessionID != nil {
		value := *options.ChildSessionID
		childSessionID = &value
	}
	var createdWorktree string
	var childHistory *ChildChatHistory
	liveRunID := NoteSubagentRunStarted(agentType)
	if childSessionID != nil {
		NoteSubagentRunSession(liveRunID, *childSessionID)
	}
	bookUsage := func(usage *SubagentUsageReport) {
		if usage != nil {
			RecordSessionSubagentUsage(options.ParentSessionID, *usage)
		}
	}
	abortCtx := options.AbortContext
	if abortCtx == nil {
		abortCtx = context.Background()
	}

	defer func() {
		NoteSubagentRunFinished(liveRunID)
		if escapeHandler != nil {
			_ = escapeHandler
		}
		if memberSlotHeld {
			ReleaseTeamMemberSlot()
		}
		if globalSlotHeld {
			ReleaseSubagentSlot()
		}
		if detachAbort != nil {
			detachAbort()
		}
	}()

	fail := func(err error, nextSeq int, emitFn func(map[string]any)) *SubAgentResult {
		if childHistory != nil {
			// 轮次里的历史更新落在 childHistory 上，失败路径也要带上最后一次。
			chatHistory = childHistory.GetHistory()
		}
		if options.Runtime != nil && runStatus(options.Runtime) == RunStatusWaitingInput {
			sessionID := ""
			if options.ChildSessionID != nil {
				sessionID = *options.ChildSessionID
			} else if childSessionID != nil {
				sessionID = *childSessionID
			} else {
				sessionID = options.Runtime.SessionID
			}
			updated := UpdateSubagentSession(sessionID, SubagentSessionPatch{History: chatHistory, ModelName: resolvedModelLabel(agent)})
			usage := usageReportOf(updated)
			bookUsage(usage)
			return &SubAgentResult{Success: false, Response: "", Error: "Subagent is waiting for parent input.", Usage: usage}
		}
		cancelled := isCancelledFailure(abortCtx, err)
		usage := recordChildFailure(recordChildFailureOptions{
			error:            err,
			agentName:        agentType,
			pricingModelName: resolvedModelLabel(agent),
			nextSeq:          nextSeq,
			cancelled:        cancelled,
			childSessionID:   childSessionID,
			chatHistory:      chatHistory,
			teamMember:       teamMember,
			bookkeeping:      &bookkeeping,
			emit:             emitFn,
		})
		bookUsage(usage)
		return &SubAgentResult{
			Success:        false,
			Response:       "",
			ChildSessionID: stringValue(childSessionID),
			Error:          failureMessage(cancelled, err),
			Usage:          usage,
		}
	}

	nextSeq := 0
	emitWrapped := func(event map[string]any) {
		nextSeq++
		event["sessionId"] = options.ParentSessionID
		event["seq"] = nextSeq
		event["timestamp"] = nowMillis()
		emit(event)
	}

	if agent == nil || agent.Model == nil {
		return fail(errors.New(i18n.T("subagent.modelUnavailable", nil)), nextSeq, emitWrapped)
	}

	resolvedParent, maxDelegationDepth := resolveParentAndDepth(ctx, options, ambient)
	childDepth, err := ResolveChildDepth(DelegationContext{
		DelegationDepth:    resolvedParent.DelegationDepth,
		MaxDelegationDepth: maxDelegationDepth,
	}, &DelegationDepthHeader{DelegationDepth: &resolvedParent.DelegationDepth})
	if err != nil {
		return fail(err, nextSeq, emitWrapped)
	}

	chatHistory = initialChatHistory(options.Prompt, options.InitialHistory)
	forkSystemParent := ""
	if options.Fork != nil {
		forkSystemParent = options.Fork.ParentSystemMessage
		if strings.TrimSpace(forkSystemParent) == "" {
			forkSystemParent = resolvedParent.SystemMessage
		}
		forked := BuildForkContext(options.Fork.ParentHistory, options.Prompt, ForkContextOptions{
			ParentSystemMessage: forkSystemParent,
			MaxContextTokens:    options.Fork.MaxContextTokens,
			RecentTurns:         options.Fork.RecentTurns,
			Model:               options.Fork.Model,
			Summary:             options.Fork.Summary,
		})
		chatHistory = forked.History
	}
	escapeHandler = func() {
		if options.AbortCancel != nil {
			options.AbortCancel()
		}
		alreadyNoted := false
		for _, item := range chatHistory {
			if item.Message.Role == "user" {
				if text, ok := item.Message.Content.(string); ok && text == CANCELLED_NOTICE {
					alreadyNoted = true
					break
				}
			}
		}
		if !alreadyNoted {
			chatHistory = append(chatHistory, userMessage(CANCELLED_NOTICE))
		}
	}
	detachEscape := RegisterUserEscapeHandler(escapeHandler)
	defer detachEscape()

	// 每个缓存窗口为最外层派发采样一次电池状态。
	ApplyPowerPolicyBeforeDispatch(ctx, options.ParentContext)
	globalSlotHeld, err = AcquireGlobalSlotForDispatch(ctx, options.ParentContext, abortCtx)
	if err != nil {
		return fail(err, nextSeq, emitWrapped)
	}

	activeTeamName := ""
	if !engine.HasEngineServices(ctx) && GetSessionActiveTeamHook != nil {
		activeTeamName = GetSessionActiveTeamHook(ctx)
	}
	var activeTeam *TeamDefinition
	if activeTeamName != "" && LoadTeamsHook != nil {
		for _, team := range LoadTeamsHook(util.WorkspaceRoot(ctx)) {
			if team != nil && team.Name == activeTeamName {
				activeTeam = team
				break
			}
		}
	}
	dispatchable := ResolveDispatchableAgent(agentType, agent, activeTeam)

	workspaceRoot := options.WorkspaceRoot
	if workspaceRoot == nil {
		workspaceRoot = resolvedParent.WorkspaceRoot
	}
	if options.Isolation != nil && *options.Isolation == "worktree" && workspaceRoot == nil {
		if created, err := CreateSubagentWorktree(ctx); err == nil && created != "" {
			createdWorktree = created
			workspaceRoot = &created
		}
	}
	if createdWorktree != "" {
		defer func() {
			func() {
				defer func() {
					if recovered := recover(); recovered != nil {
						util.GetLogger().Debug("Subagent worktree cleanup failed", map[string]any{"error": fmt.Sprint(recovered)})
					}
				}()
				CleanupSubagentWorktree(context.Background(), createdWorktree)
			}()
		}()
	}

	dispatchablePrompt := ""
	var definitionRestriction *SubagentRestriction
	var definitionDenied []string
	if dispatchable != nil {
		dispatchablePrompt = dispatchable.SystemMessage
		definitionRestriction = dispatchable.Restriction
		definitionDenied = dispatchable.DeniedTools
	}
	mode := options.PermissionMode
	if mode == nil {
		mode = &resolvedParent.Mode
	}
	var baseSystemMessage string
	if workspaceRoot != nil {
		baseSystemMessage = util.RunInWorkspaceScope(ctx, *workspaceRoot, func(scoped context.Context) string {
			return buildAgentSystemMessage(scoped, agent, string(*mode), dispatchablePrompt, options.Skills)
		})
	} else {
		baseSystemMessage = buildAgentSystemMessage(ctx, agent, string(*mode), dispatchablePrompt, options.Skills)
	}
	systemMessage := baseSystemMessage
	if options.Fork != nil {
		prefix := forkSystemParent
		persona := dispatchablePrompt
		if strings.TrimSpace(prefix) == "" {
			prefix = baseSystemMessage
			persona = ""
		}
		systemMessage = ForkSystemMessage(prefix, persona)
	}

	runAbortCtx, runCancel := createRunAbortContext(abortCtx, teamMember != nil)
	defer runCancel()
	detachAbort = func() {}

	callerRestriction := options.Restriction
	if options.Fork != nil {
		callerRestriction = ForkRestriction(callerRestriction, options.Fork.AllowWrites)
	}
	childContext := CreateChildContext(resolvedParent, ChildContextOverrides{
		ID:              fmt.Sprintf("%s:%d:%s", resolvedParent.ID, childDepth, agentType),
		DelegationDepth: childDepth,
		SystemMessage:   systemMessage,
		AbortSignal:     runAbortCtx,
		Restriction:     narrowerRestriction(definitionRestriction, callerRestriction),
		DeniedTools:     mergeDeniedTools(definitionDenied, options.DeniedTools),
		AllowedTools:    options.AllowedTools,
		PermissionMode:  options.PermissionMode,
		RealmID:         options.RealmID,
		WorkspaceRoot:   workspaceRoot,
	})
	agentID := childContext.ID

	if teamMember != nil {
		if err := AcquireTeamMemberSlot(abortCtx); err != nil {
			return fail(err, nextSeq, emitWrapped)
		}
		memberSlotHeld = true
		if StartTeamMemberRunHook != nil {
			label := ""
			if resolved := resolvedModelLabel(agent); resolved != nil {
				label = *resolved
			}
			StartTeamMemberRunHook(teamMember.RunID, agentType, label)
		}
	}

	// 子会话在派发开始时创建：运行中的派发有真实转录与 id 可查，完成路径更新同一会话。
	if options.ChildSessionID != nil {
		childSessionID = options.ChildSessionID
	} else {
		child := SaveSubagentSession(options.ParentSessionID, agentType, chatHistory, childDepth)
		if child != nil {
			value := child.SessionID
			childSessionID = &value
		}
	}
	emitWrapped(map[string]any{
		"type":           "subagent.started",
		"agentName":      agentType,
		"prompt":         options.Prompt,
		"childSessionId": stringValue(childSessionID),
	})
	if childSessionID != nil {
		NoteSubagentRunSession(liveRunID, *childSessionID)
	}
	_ = hooks.FireSubagentStart(ctx, agentID, agentType)

	accumulatedOutput := ""
	childHistory = NewChildChatHistory(chatHistory)
	callbacks := AgentTurnCallbacks{
		OnContent: func(content string) {
			accumulatedOutput += content
			if options.OnOutputUpdate != nil {
				options.OnOutputUpdate(accumulatedOutput)
			}
			if options.OnHistoryUpdate != nil {
				options.OnHistoryUpdate(childHistory.GetHistory())
			}
		},
		OnToolResult: func(result string) {
			accumulatedOutput += "\n\n" + result
			if options.OnOutputUpdate != nil {
				options.OnOutputUpdate(accumulatedOutput)
			}
			if options.OnHistoryUpdate != nil {
				options.OnHistoryUpdate(childHistory.GetHistory())
			}
		},
	}
	var maxSteps *int
	if options.MaxTurns != nil && *options.MaxTurns > 0 {
		value := *options.MaxTurns
		maxSteps = &value
	}
	runTurn := func(runCtx context.Context) error {
		if RunAgentTurnHook == nil {
			return errors.New("runAgentTurn is not wired")
		}
		// 合并派发作用域与中止信号：嵌套派发靠这个 context 识别作用域，
		// 用户中止仍能取消子轮次。
		turnCtx, turnCancel := context.WithCancel(runCtx)
		stopAbort := context.AfterFunc(runAbortCtx, turnCancel)
		defer func() {
			stopAbort()
			turnCancel()
		}()
		request := AgentTurnRequest{
			ChatHistory: childHistory,
			Model:       agent.Model,
			LLMAPI:      agent.LLMAPI,
			Context:     turnCtx,
			Overrides: AgentTurnOverrides{
				SystemMessage: childContext.SystemMessage,
				IsHeadless:    true,
				Permissions:   childContext.Permissions,
				Advertise:     childContext.Advertise,
				PrefixScope:   childContext.ID,
				AgentType:     agentType,
				SessionID:     stringValue(childSessionID),
				CanDelegate: CanDelegate(DelegationContext{
					DelegationDepth:    childDepth,
					MaxDelegationDepth: maxDelegationDepth,
				}),
				MaxSteps: maxSteps,
			},
			Callbacks: callbacks,
		}
		var turnErr error
		run := func(runCtx context.Context) error {
			turnErr = RunAgentTurnHook(runCtx, request)
			return turnErr
		}
		if engine.HasEngineServices(turnCtx) && RunWithChildEngineServicesHook != nil && childSessionID != nil {
			parentEngine := engine.GetEngineServices(turnCtx)
			child := ChildEngineContext{
				Agent:         agent,
				ChatHistory:   childHistory,
				SystemMessage: childContext.SystemMessage,
				ChildSession:  *childSessionID,
				Permissions:   childContext.Permissions,
				Mode:          childContext.Mode,
			}
			innerErr := RunWithChildEngineServicesHook(turnCtx, parentEngine, child, run)
			if turnErr != nil {
				return turnErr
			}
			return innerErr
		}
		return run(turnCtx)
	}
	runTurnWithOutputSchema := func(runCtx context.Context, turn func(context.Context) error) error {
		if err := turn(runCtx); err != nil {
			return err
		}
		if len(options.OutputSchema) == 0 || EffectiveSchemaMode(options.SchemaMode) == SchemaModePermissive {
			return nil
		}
		for attempt := 0; attempt < structuredOutputMaxRetries; attempt++ {
			last := lastAssistantContent(childHistory.GetHistory())
			parsed := ParseStructuredOutput(last, options.OutputSchema, options.SchemaMode)
			if parsed.Valid {
				return nil
			}
			childHistory.AddUserMessage(StructuredRetryPrompt(strings.TrimSpace(string(options.OutputSchema)), parsed.Error))
			if err := turn(runCtx); err != nil {
				return err
			}
		}
		return nil
	}
	runErr := func() error {
		var err error
		RunInDispatchScope(ctx, DispatchScope{Context: childContext, MaxDelegationDepth: maxDelegationDepth, Runtime: options.Runtime}, func(scoped context.Context) {
			if teamMember == nil {
				err = runTurnWithOutputSchema(scoped, runTurn)
				return
			}
			idleBlocks := 0
			for {
				timeoutMs := TeamMemberTimeoutMs()
				if options.MemberTimeoutMs != nil {
					timeoutMs = *options.MemberTimeoutMs
				}
				if err = runTurnWithTimeout(runAbortCtx, func() error { return runTurn(scoped) }, runCancel, agentType, timeoutMs); err != nil {
					return
				}
				lastMessage := ""
				for i := len(chatHistory) - 1; i >= 0; i-- {
					if chatHistory[i].Message.Role == "assistant" {
						lastMessage = messageContentText(chatHistory[i].Message.Content)
						break
					}
				}
				idle := hooks.FireTeammateIdle(scoped, agentType, lastMessage)
				if !idle.Blocked {
					return
				}
				idleBlocks++
				if idleBlocks > MAX_TEAMMATE_IDLE_BLOCKS {
					err = errors.New(i18n.T("subagent.teammateIdleBlocked", nil))
					return
				}
				parts := []string{"TeammateIdle blocked completion. Resume the assigned work and address the feedback."}
				if idle.BlockReason != "" {
					parts = append(parts, idle.BlockReason)
				}
				if idle.AdditionalContext != "" {
					parts = append(parts, idle.AdditionalContext)
				}
				chatHistory = append(chatHistory, userMessage(strings.Join(parts, "\n\n")))
			}
		})
		return err
	}()
	if runErr != nil {
		return fail(runErr, nextSeq, emitWrapped)
	}
	chatHistory = childHistory.GetHistory()
	if err := throwIfCancelled(abortCtx); err != nil {
		return fail(err, nextSeq, emitWrapped)
	}

	response := ""
	if len(chatHistory) > 0 {
		if text, ok := chatHistory[len(chatHistory)-1].Message.Content.(string); ok {
			response = text
		}
	}
	util.GetLogger().Debug("Subagent execution completed", map[string]any{"agent": agent.Model.Name, "responseLength": len(response)})

	var structured *StructuredOutput
	if len(options.OutputSchema) > 0 {
		parsed := ParseStructuredOutput(response, options.OutputSchema, options.SchemaMode)
		structured = &parsed
		if parsed.StrictFailure() {
			result := fail(errors.New("subagent output does not match the required schema: "+parsed.Error), nextSeq, emitWrapped)
			result.Structured = structured
			return result
		}
	}

	var child *SessionSnapshot
	if childSessionID != nil {
		child = UpdateSubagentSession(*childSessionID, SubagentSessionPatch{
			History:   chatHistory,
			ModelName: resolvedModelLabel(agent),
		})
	}
	if child == nil {
		created := SaveSubagentSession(options.ParentSessionID, agentType, chatHistory, childDepth)
		if created != nil {
			child = UpdateSubagentSession(created.SessionID, SubagentSessionPatch{
				History:   chatHistory,
				ModelName: resolvedModelLabel(agent),
			})
			if child == nil {
				child = created
			}
		}
	}
	if child != nil && childSessionID == nil {
		value := child.SessionID
		childSessionID = &value
	}
	if teamMember != nil && FinishTeamMemberRunHook != nil {
		FinishTeamMemberRunHook(teamMember.RunID, agentType, TeamMemberResult{
			Success:           true,
			SubagentSessionID: stringValue(childSessionID),
			Report:            response,
		})
		bookkeeping.memberFinished = true
	}
	_ = hooks.FireSubagentStop(ctx, agentID, agentType, response)
	var verdict *SubAgentVerdict
	adjudication := VerdictAdjudication{}
	claimedVerdict, hasClaim := SubAgentVerdict(""), false
	if structured != nil {
		claimedVerdict, hasClaim = StructuredVerdict(*structured)
	}
	if !hasClaim {
		claimedVerdict, hasClaim = ParseVerdict(response)
	}
	if hasClaim {
		adjudicated := AdjudicateClaimedVerdict(claimedVerdict, LedgerFromHistory(childHistory.GetHistory()))
		adjudication = adjudicated
		value := adjudicated.Verdict
		verdict = &value
		// 模型写下的结论只是声明：被宿主回执拒绝时记账并留在日志里。
		if adjudicated.FalseCompletion {
			util.SessionLog.Warn("Subagent completion claim refused by host evidence", map[string]any{
				"agentName":        agentType,
				"claimed":          string(adjudicated.Claimed),
				"verdict":          string(adjudicated.Verdict),
				"gaps":             len(adjudicated.Gaps),
				"false_completion": true,
			})
		}
	}
	emitWrapped(map[string]any{
		"type":           "subagent.reported",
		"agentName":      agentType,
		"childSessionId": stringValue(childSessionID),
		"content":        response,
	})
	finishedEvent := map[string]any{
		"type":           "subagent.finished",
		"agentName":      agentType,
		"childSessionId": stringValue(childSessionID),
		"content":        response,
		"success":        true,
	}
	if verdict != nil {
		finishedEvent["verdict"] = string(*verdict)
	}
	if adjudication.Overridden {
		finishedEvent["claimedVerdict"] = string(adjudication.Claimed)
		finishedEvent["falseCompletion"] = adjudication.FalseCompletion
	}
	emitWrapped(finishedEvent)
	usage := usageReportOf(child)
	bookUsage(usage)
	return &SubAgentResult{
		Success:         true,
		Response:        response,
		Verdict:         verdict,
		Structured:      structured,
		FalseCompletion: adjudication.FalseCompletion,
		ChildSessionID:  stringValue(childSessionID),
		Usage:           usage,
	}
}

func lastAssistantContent(history []core.ChatHistoryItem) string {
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Message.Role != "assistant" {
			continue
		}
		if text, ok := history[i].Message.Content.(string); ok {
			return text
		}
	}
	return ""
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

type recordChildFailureOptions struct {
	error            error
	agentName        string
	pricingModelName *string
	nextSeq          int
	cancelled        bool
	childSessionID   *string
	chatHistory      []core.ChatHistoryItem
	teamMember       *TeamRunMember
	bookkeeping      *memberBookkeeping
	emit             func(map[string]any)
}

func recordChildFailure(options recordChildFailureOptions) *SubagentUsageReport {
	message := ""
	if options.cancelled {
		message = CANCELLED_NOTICE
	} else if options.error != nil {
		message = options.error.Error()
	} else {
		message = "unknown error"
	}
	util.GetLogger().Error("Subagent execution failed", map[string]any{
		"agent":     options.agentName,
		"cancelled": options.cancelled,
		"error":     message,
	})
	var usage *SubagentUsageReport
	if options.childSessionID != nil && options.chatHistory != nil {
		notice := "Subagent execution failed: " + message
		if options.cancelled {
			notice = CANCELLED_NOTICE
		}
		updated := UpdateSubagentSession(*options.childSessionID, SubagentSessionPatch{
			History:   options.chatHistory,
			ModelName: options.pricingModelName,
			Notice:    notice,
		})
		usage = usageReportOf(updated)
	}
	if options.teamMember != nil && !options.bookkeeping.memberFinished {
		if FinishTeamMemberRunHook != nil {
			FinishTeamMemberRunHook(options.teamMember.RunID, options.agentName, TeamMemberResult{
				Success:           false,
				Cancelled:         options.cancelled,
				SubagentSessionID: stringValue(options.childSessionID),
				Error:             message,
			})
		}
		options.bookkeeping.memberFinished = true
		_ = hooks.FireTeammateIdle(context.Background(), options.agentName, message)
	}
	if options.nextSeq > 0 {
		event := map[string]any{
			"type":      "subagent.finished",
			"agentName": options.agentName,
			"content":   message,
			"success":   false,
		}
		if options.childSessionID != nil {
			event["childSessionId"] = *options.childSessionID
		}
		if options.cancelled {
			event["cancelled"] = true
		}
		options.emit(event)
	}
	return usage
}

func initialChatHistory(prompt string, initial []core.ChatHistoryItem) []core.ChatHistoryItem {
	if initial != nil {
		return cloneHistory(initial)
	}
	return []core.ChatHistoryItem{userMessage(prompt)}
}
