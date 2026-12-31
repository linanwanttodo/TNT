// 权限流程：决定一次工具调用是否可以执行（策略、hook、自动模式、用户提示）。
//
// 来源：core/stream/permissionFlow.ts
package stream

import (
	"context"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ToolCall 是流式累积中的一次工具调用（与 core/tools/types.ts 的 ToolCall 一致）。
type ToolCall = tools.ToolCall

// PreprocessToolCallResult 是工具预处理结果（core/tools/types.ts）。
type PreprocessToolCallResult = tools.PreprocessToolCallResult

// PreprocessedToolCall 是预处理后的工具调用（core/tools/types.ts）。
type PreprocessedToolCall = tools.PreprocessedToolCall

// toolCallArguments 返回调用参数的规范化视图。
func toolCallArguments(toolCall PreprocessedToolCall) map[string]any {
	if toolCall.PreprocessResult != nil && toolCall.PreprocessResult.Args != nil {
		return toolCall.PreprocessResult.Args
	}
	if args, ok := toolCall.Arguments.(map[string]any); ok {
		return args
	}
	return map[string]any{}
}

// rawArgumentsMap 返回调用原始参数对象（对应 TS 的 toolCall.arguments）；不是对象时退回规范视图。
func rawArgumentsMap(toolCall PreprocessedToolCall) map[string]any {
	if args, ok := toolCall.Arguments.(map[string]any); ok && args != nil {
		return args
	}
	return toolCallArguments(toolCall)
}

// ToolPermissions 是本轮求值使用的权限表。
type ToolPermissions = permissions.ToolPermissions

// ToolPermissionPolicy 是一条权限规则。
type ToolPermissionPolicy = permissions.ToolPermissionPolicy

// PermissionCheckResult 是一次权限检查结果（Reason 用指针以对齐 TS 的可选字段）。
type PermissionCheckResult struct {
	Permission    permissions.PermissionPolicy
	MatchedPolicy *permissions.ToolPermissionPolicy
	Reason        *string
}

// PermissionApprovals 是会话内批准与完全访问存储。
type PermissionApprovals interface {
	Has(name string, args map[string]any) bool
	Remember(name string, args map[string]any)
	HasFullAccess() bool
}

// PermissionDenialTracker 是自动模式拒绝熔断计数。
type PermissionDenialTracker interface {
	ShouldPrompt() bool
	NoteSuccess()
	NoteDenial()
}

// PermissionEngine 是会话级权限引擎在流式引擎里的接口面。
type PermissionEngine interface {
	Check(toolCall PreprocessedToolCall) PermissionCheckResult
	CurrentMode() string
	OwnsPolicyTable(policies []ToolPermissionPolicy) bool
	PersistAllowRule(ctx context.Context, name string, args map[string]any) error
	Approvals() PermissionApprovals
	DenialTracker() PermissionDenialTracker
	Manager() *permissions.ToolPermissionManager
	Boundary() *permissions.WorkspaceBoundary
}

// permissionEngineAdapter 把权限包的真实引擎接到流式引擎的接口面。
type permissionEngineAdapter struct {
	engine *permissions.PermissionEngine
}

type approvalsAdapter struct {
	store *permissions.SessionApprovalStore
}

func (a approvalsAdapter) Has(name string, args map[string]any) bool {
	return a.store != nil && a.store.Has(name, args, "")
}

func (a approvalsAdapter) Remember(name string, args map[string]any) {
	if a.store != nil {
		a.store.Remember(name, args, "")
	}
}

func (a approvalsAdapter) HasFullAccess() bool {
	return a.store != nil && a.store.HasFullAccess("")
}

type denialTrackerAdapter struct {
	tracker *permissions.AutoDenialTracker
}

func (d denialTrackerAdapter) ShouldPrompt() bool {
	return d.tracker != nil && d.tracker.ShouldPrompt()
}

func (d denialTrackerAdapter) NoteSuccess() {
	if d.tracker != nil {
		d.tracker.NoteSuccess()
	}
}

func (d denialTrackerAdapter) NoteDenial() {
	if d.tracker != nil {
		d.tracker.NoteDenial()
	}
}

func (a *permissionEngineAdapter) Check(toolCall PreprocessedToolCall) PermissionCheckResult {
	result := a.engine.Check(permissions.ToolCallRequest{
		Name:      toolCall.Name,
		Arguments: toolCallArguments(toolCall),
	})
	var reason *string
	if result.Reason != "" {
		value := result.Reason
		reason = &value
	}
	return PermissionCheckResult{
		Permission:    result.Permission,
		MatchedPolicy: result.MatchedPolicy,
		Reason:        reason,
	}
}

func (a *permissionEngineAdapter) CurrentMode() string {
	return string(a.engine.CurrentMode())
}

func (a *permissionEngineAdapter) OwnsPolicyTable(policies []ToolPermissionPolicy) bool {
	return a.engine.OwnsPolicyTable(policies)
}

func (a *permissionEngineAdapter) PersistAllowRule(ctx context.Context, name string, args map[string]any) error {
	return a.engine.PersistAllowRule(name, args)
}

func (a *permissionEngineAdapter) Approvals() PermissionApprovals {
	return approvalsAdapter{store: a.engine.Approvals}
}

func (a *permissionEngineAdapter) DenialTracker() PermissionDenialTracker {
	return denialTrackerAdapter{tracker: a.engine.DenialTracker}
}

func (a *permissionEngineAdapter) Manager() *permissions.ToolPermissionManager {
	return a.engine.Manager
}

func (a *permissionEngineAdapter) Boundary() *permissions.WorkspaceBoundary {
	return a.engine.Boundary
}

// PermissionEngineOf 返回本次运行使用的权限引擎：宿主按会话注入的实例优先。
func PermissionEngineOf(services *engine.EngineServices) PermissionEngine {
	if services == nil || services.PermissionEngine == nil {
		return nil
	}
	return &permissionEngineAdapter{engine: services.PermissionEngine}
}

// CheckToolPermission 是 CLI 权限检查的入口（core/permissions/toolPermissionChecker.ts）。
func CheckToolPermission(toolCall permissions.ToolCallRequest, perms ToolPermissions) PermissionCheckResult {
	result := permissions.CheckToolPermissionCLI(toolCall, perms)
	var reason *string
	if result.Reason != "" {
		value := result.Reason
		reason = &value
	}
	return PermissionCheckResult{
		Permission:    result.Permission,
		MatchedPolicy: result.MatchedPolicy,
		Reason:        reason,
	}
}

// AutoContext 是自动模式分类器的运行上下文。
type AutoContext struct {
	LlmAPI  any
	Model   any
	History []core.ChatHistoryItem
}

// ToolResultWithStatus 是带状态的工具结果消息。
type ToolResultWithStatus struct {
	apis.ChatCompletionMessageParam
	Status core.ToolStatus
}

const markerPermissionDenied = "Permission denied by user"

// 跨批次 hook 入口（core/hooks/fireHook.ts，batch 09）。
var (
	// FirePermissionRequestHook 触发 PermissionRequest hook 事件。
	FirePermissionRequestHook = func(ctx context.Context, toolName string, args map[string]any) engine.HookEventResult {
		result := hooks.FirePermissionRequest(ctx, toolName, args)
		converted := engine.HookEventResult{
			Blocked:           result.Blocked,
			BlockReason:       result.BlockReason,
			AdditionalContext: result.AdditionalContext,
			UpdatedInput:      result.UpdatedInput,
		}
		if result.PermissionRequestDecision != nil {
			converted.PermissionRequestDecision = &engine.HookPermissionDecision{
				Behavior:     result.PermissionRequestDecision.Behavior,
				UpdatedInput: result.PermissionRequestDecision.UpdatedInput,
				Message:      result.PermissionRequestDecision.Message,
			}
			converted.HasPermissionRequestResult = true
		}
		return converted
	}
	// FireNotificationHook 触发通知 hook（如 permission_prompt）。
	FireNotificationHook = func(ctx context.Context, message string, notificationType string, toolName string) {
		hooks.FireNotification(ctx, message, notificationType, toolName)
	}
)

// HandlePermissionDenied 把拒绝结果写入工具消息并通知回调。
func HandlePermissionDenied(
	toolCall PreprocessedToolCall,
	chatHistoryEntries *[]apis.ChatCompletionMessageParam,
	callbacks *StreamCallbacks,
	reason string,
) {
	deniedMessage := markerPermissionDenied
	if reason == "policy" {
		deniedMessage = "Command blocked by security policy"
	}
	if reason == "" {
		reason = "user"
	}
	coreutil.SessionLog.Info("Tool call denied", map[string]any{
		"name":      toolCall.Name,
		"arguments": toolCall.Arguments,
		"reason":    reason,
	})
	if chatHistoryEntries != nil {
		*chatHistoryEntries = append(*chatHistoryEntries, apis.ChatCompletionMessageParam{
			Role:       "tool",
			ToolCallID: toolCall.ID,
			Content:    deniedMessage,
		})
	}
	if callbacks != nil && callbacks.OnToolResult != nil {
		callbacks.OnToolResult(deniedMessage, toolCall.Name, "canceled", toolCall.ID, nil)
	}
	coreutil.SessionLog.Debug("Tool call rejected (" + reason + ") - stopping stream")
}

// RequestUserPermissionOptions 是请求用户权限的选项。
type RequestUserPermissionOptions struct {
	PermissionManager *permissions.ToolPermissionManager
	TimeoutMs         *int
	Signal            context.Context
}

// RequestUserPermission 请求用户批准，只返回是否批准。
func RequestUserPermission(
	ctx context.Context,
	toolCall PreprocessedToolCall,
	callbacks *StreamCallbacks,
	note *string,
	options RequestUserPermissionOptions,
) bool {
	return RequestUserPermissionResult(ctx, toolCall, callbacks, note, options).Approved
}

func defaultPermissionManagerFor(ctx context.Context) *permissions.ToolPermissionManager {
	if services, ok := engine.TryEngineServices(ctx); ok {
		if services.PermissionManager != nil {
			return services.PermissionManager
		}
		if services.PermissionEngine != nil && services.PermissionEngine.Manager != nil {
			return services.PermissionEngine.Manager
		}
	}
	return nil
}

// permissionRequestDispatcher 在权限管理器上只装一个监听器，再按请求临时登记/注销处理器，
// 等价于 TS 里 on/off 的成对使用（Go 端管理器没有 off）。
type permissionRequestDispatcher struct {
	mu       sync.Mutex
	handlers map[uint64]func(requestID string, toolCall permissions.ToolCallRequest)
	nextID   uint64
}

var (
	dispatchersMu sync.Mutex
	dispatchers   = map[*permissions.ToolPermissionManager]*permissionRequestDispatcher{}
)

func dispatcherFor(manager *permissions.ToolPermissionManager) *permissionRequestDispatcher {
	dispatchersMu.Lock()
	defer dispatchersMu.Unlock()
	if dispatcher, ok := dispatchers[manager]; ok {
		return dispatcher
	}
	dispatcher := &permissionRequestDispatcher{handlers: map[uint64]func(string, permissions.ToolCallRequest){}}
	dispatchers[manager] = dispatcher
	manager.On("permissionRequested", func(payload map[string]any) {
		requestID, _ := payload["requestId"].(string)
		call, _ := payload["toolCall"].(permissions.ToolCallRequest)
		dispatcher.mu.Lock()
		handlers := make([]func(string, permissions.ToolCallRequest), 0, len(dispatcher.handlers))
		for _, handler := range dispatcher.handlers {
			handlers = append(handlers, handler)
		}
		dispatcher.mu.Unlock()
		for _, handler := range handlers {
			handler(requestID, call)
		}
	})
	return dispatcher
}

func (d *permissionRequestDispatcher) register(handler func(string, permissions.ToolCallRequest)) func() {
	d.mu.Lock()
	d.nextID++
	id := d.nextID
	d.handlers[id] = handler
	d.mu.Unlock()
	return func() {
		d.mu.Lock()
		delete(d.handlers, id)
		d.mu.Unlock()
	}
}

// RequestUserPermissionResult 请求用户批准并返回完整结果。
func RequestUserPermissionResult(
	ctx context.Context,
	toolCall PreprocessedToolCall,
	callbacks *StreamCallbacks,
	note *string,
	options RequestUserPermissionOptions,
) permissions.PermissionRequestResult {
	manager := options.PermissionManager
	if manager == nil {
		manager = defaultPermissionManagerFor(ctx)
	}
	timeoutMs := permissions.DefaultPermissionTimeoutMs
	if options.TimeoutMs != nil {
		timeoutMs = *options.TimeoutMs
	}
	if callbacks == nil || callbacks.OnToolPermissionRequest == nil || manager == nil {
		return permissions.PermissionRequestResult{Approved: false}
	}
	var basePreview []permissions.ToolCallPreview
	if toolCall.PreprocessResult != nil && len(toolCall.PreprocessResult.Preview) > 0 {
		basePreview = make([]permissions.ToolCallPreview, 0, len(toolCall.PreprocessResult.Preview))
		for _, entry := range toolCall.PreprocessResult.Preview {
			preview := permissions.ToolCallPreview{Type: entry.Type, Content: entry.Content}
			if entry.Color != "" {
				color := entry.Color
				preview.Color = &color
			}
			if entry.PaddingLeft != nil {
				padding := *entry.PaddingLeft
				preview.PaddingLeft = &padding
			}
			basePreview = append(basePreview, preview)
		}
	}
	args := toolCallArguments(toolCall)
	preview := basePreview
	if note != nil {
		preview = append([]permissions.ToolCallPreview{{Type: "text", Content: *note}}, basePreview...)
	}
	escalation := ""
	if note != nil {
		escalation = *note
	}
	request := permissions.ToolCallRequest{
		Name:             toolCall.Name,
		Arguments:        args,
		Preview:          preview,
		EscalationReason: escalation,
		ToolCallID:       toolCall.ID,
	}

	// 请求权限会同步发出事件，所以监听器看到的第一个事件一定是自己的请求；
	// 之后的事件属于并发的其它请求，不能用来重开本次提示。
	requestID := ""
	var mu sync.Mutex
	detach := dispatcherFor(manager).register(func(eventRequestID string, eventToolCall permissions.ToolCallRequest) {
		mu.Lock()
		if requestID != "" {
			mu.Unlock()
			return
		}
		requestID = eventRequestID
		mu.Unlock()
		details := &ToolPermissionRequestDetails{ToolCallID: eventToolCall.ToolCallID}
		if details.ToolCallID == "" {
			details.ToolCallID = toolCall.ID
		}
		details.EscalationReason = eventToolCall.EscalationReason
		callbacks.OnToolPermissionRequest(
			eventToolCall.Name,
			eventToolCall.Arguments,
			eventRequestID,
			toCorePreviews(eventToolCall.Preview),
			details,
		)
	})

	signalCtx := ctx
	if options.Signal != nil {
		signalCtx = options.Signal
	}
	permissionResult := manager.RequestPermission(request, timeoutMs, permissions.PermissionRequestOptions{Context: signalCtx})
	detach()

	if permissionResult.TimedOut || permissionResult.Aborted {
		coreutil.SessionLog.Warn("Permission request settled unanswered", map[string]any{
			"name":      toolCall.Name,
			"requestId": requestID,
			"timedOut":  permissionResult.TimedOut,
			"aborted":   permissionResult.Aborted,
		})
	}
	mu.Lock()
	resolvedID := requestID
	mu.Unlock()
	if resolvedID != "" && callbacks.OnToolPermissionResolved != nil {
		var decision *string
		if permissionResult.Decision != "" {
			value := string(permissionResult.Decision)
			decision = &value
		}
		callbacks.OnToolPermissionResolved(resolvedID, ToolPermissionResolution{
			Approved: permissionResult.Approved,
			TimedOut: permissionResult.TimedOut,
			Aborted:  permissionResult.Aborted,
			Decision: decision,
		})
	}

	// 会话/永久范围在提示时决定，由引擎持有：会话授权进它的存储，永久授权另写持久化规则。
	var active PermissionEngine
	if services, ok := engine.TryEngineServices(ctx); ok {
		active = PermissionEngineOf(services)
	}
	decision := permissions.PermissionDecisionOnce
	if permissionResult.Decision != "" {
		decision = permissionResult.Decision
	} else if permissionResult.Remember {
		decision = permissions.PermissionDecisionSession
	}
	if permissionResult.Approved {
		if decision == permissions.PermissionDecisionSession || decision == permissions.PermissionDecisionAlways {
			if active != nil {
				active.Approvals().Remember(toolCall.Name, args)
			} else {
				permissions.CLIRememberSessionApproval(toolCall.Name, args)
			}
		}
		if decision == permissions.PermissionDecisionAlways && active != nil {
			if err := active.PersistAllowRule(ctx, toolCall.Name, args); err != nil {
				coreutil.SessionLog.Warn("Failed to persist permission rule", map[string]any{"error": err})
			} else if services, ok := engine.TryEngineServices(ctx); ok && services.ToolPermissions != nil {
				// 授权重解析了引擎策略表，镜像回宿主状态，下一次调用不再重复询问。
				services.ToolPermissions.RefreshFromEngine()
			}
		}
	}

	result := permissionResult
	result.Decision = decision
	return result
}

type askPermissionContext struct {
	permissions   ToolPermissions
	toolCall      PreprocessedToolCall
	callbacks     *StreamCallbacks
	isHeadless    bool
	permEngine    PermissionEngine
	callerTable   bool
	hookAskReason *string
	autoContext   *AutoContext
	signal        context.Context
}

func currentPermissionMode(ctx context.Context, permEngine PermissionEngine) string {
	if permEngine != nil {
		return permEngine.CurrentMode()
	}
	if services, ok := engine.TryEngineServices(ctx); ok && services.ToolPermissions != nil {
		return string(services.ToolPermissions.GetCurrentMode())
	}
	return "unknown"
}

func recordAutomaticDecision(
	ctx context.Context,
	toolCall PreprocessedToolCall,
	decision permissions.PermissionAuditDecision,
	source permissions.PermissionAuditSource,
	permEngine PermissionEngine,
	reason *string,
) {
	reasonText := ""
	if reason != nil {
		reasonText = *reason
	}
	permissions.RecordAutomaticPermissionDecision(permissions.AutomaticPermissionDecisionInput{
		ToolName: toolCall.Name,
		ToolArgs: toolCallArguments(toolCall),
		Decision: decision,
		Source:   source,
		Mode:     currentPermissionMode(ctx, permEngine),
		Reason:   reasonText,
	})
}

func resolveAskPermission(ctx context.Context, c askPermissionContext, permissionCheck PermissionCheckResult) PermissionApprovalResult {
	// 完全访问授权是已有人类决定，headless 进程里也能回答普通 ask（web shell 仍有人）；
	// 授权仅会话内存态，真正 headless 不可能有，且破坏性调用永不适用。
	fullAccessApplies := false
	if c.permEngine != nil {
		fullAccessApplies = c.permEngine.Approvals().HasFullAccess()
	} else {
		fullAccessApplies = permissions.CLIHasSessionFullAccess("")
	}
	if fullAccessApplies && permissions.IsDestructiveCallCLI(c.toolCall.Name, c.toolCall.Arguments) {
		fullAccessApplies = false
	}

	// 显式引擎（委派运行、ACP 轮次）带着自己冻结的模式，不读进程级模式。
	autoActive := false
	if c.permEngine != nil {
		autoActive = c.permEngine.CurrentMode() == "auto"
	} else if services, ok := engine.TryEngineServices(ctx); ok && services.ToolPermissions != nil {
		autoActive = services.ToolPermissions.GetCurrentMode() == permissions.PermissionModeAuto
	}
	modeAtStart := ""
	if c.permEngine != nil {
		modeAtStart = c.permEngine.CurrentMode()
	}

	// hook/分类器/提示进行中若发生模式切换或规则重载，引擎表会重解析：
	// 绝不能凭借先前的判定派发当前表已排除的调用。
	stalePolicyRefusal := func(requireUnchangedAuto bool) *PermissionApprovalResult {
		if c.permEngine == nil || c.callerTable {
			return nil
		}
		latest := c.permEngine.Check(c.toolCall)
		if latest.Permission == permissions.PermissionExclude {
			recordAutomaticDecision(ctx, c.toolCall, permissions.AuditDenied, permissions.AuditSourcePolicy, c.permEngine, latest.Reason)
			return &PermissionApprovalResult{
				Approved:     false,
				DenialReason: "policy",
				Message:      latest.Reason,
				Code:         permissions.RefusalDenyRule,
			}
		}
		if requireUnchangedAuto && modeAtStart == "auto" && c.permEngine.CurrentMode() != "auto" {
			message := "Permission mode changed while the call was being approved."
			recordAutomaticDecision(ctx, c.toolCall, permissions.AuditDenied, permissions.AuditSourcePolicy, c.permEngine, &message)
			return &PermissionApprovalResult{
				Approved:     false,
				DenialReason: "policy",
				Message:      &message,
				Code:         permissions.RefusalDenyRule,
			}
		}
		return nil
	}

	headlessRefusal := HeadlessAskRefusal(c.isHeadless, autoActive, fullAccessApplies, permissionCheck)
	if headlessRefusal != nil {
		recordAutomaticDecision(ctx, c.toolCall, permissions.AuditDenied, permissions.AuditSourcePolicy, c.permEngine, headlessRefusal.Message)
		return *headlessRefusal
	}

	hookResult := FirePermissionRequestHook(ctx, c.toolCall.Name, rawArgumentsMap(c.toolCall))
	if decision := hookResult.PermissionRequestDecision; decision != nil && decision.Behavior == "allow" {
		verdict := HookAllowVerdict(decision.UpdatedInput, c.toolCall, c.permissions, c.permEngine, c.callerTable)
		if verdict.Approved {
			if refusal := stalePolicyRefusal(false); refusal != nil {
				return *refusal
			}
			return verdict
		}
		if verdict.DenialReason == "policy" {
			recordAutomaticDecision(ctx, c.toolCall, permissions.AuditDenied, permissions.AuditSourcePolicy, c.permEngine, verdict.Message)
		}
		return verdict
	}
	if decision := hookResult.PermissionRequestDecision; decision != nil && decision.Behavior == "deny" {
		message := decision.Message
		if message == "" {
			message = hookResult.BlockReason
		}
		recordAutomaticDecision(ctx, c.toolCall, permissions.AuditDenied, permissions.AuditSourceHook, c.permEngine, &message)
		result := PermissionApprovalResult{Approved: false, DenialReason: "policy", Code: permissions.RefusalDenyRule}
		if message != "" {
			result.Message = &message
		}
		return result
	}
	// hook 以退出码 2 失败时 fail closed：拒绝比把含义不明的阻塞当作许可更安全。
	if hookResult.Blocked {
		message := hookResult.BlockReason
		recordAutomaticDecision(ctx, c.toolCall, permissions.AuditDenied, permissions.AuditSourceHook, c.permEngine, &message)
		result := PermissionApprovalResult{Approved: false, DenialReason: "policy", Code: permissions.RefusalDenyRule}
		if message != "" {
			result.Message = &message
		}
		return result
	}

	// 本会话答过一次就够这一次精确调用；hook 的否决仍在上方生效，且不回写 permissions.yaml。
	args := toolCallArguments(c.toolCall)
	approvedOnce := false
	if c.permEngine != nil {
		approvedOnce = c.permEngine.Approvals().Has(c.toolCall.Name, args)
	} else {
		approvedOnce = permissions.CLIHasSessionApproval(c.toolCall.Name, args)
	}
	if approvedOnce {
		if refusal := stalePolicyRefusal(false); refusal != nil {
			return *refusal
		}
		return PermissionApprovalResult{Approved: true}
	}

	if fullAccessApplies {
		if refusal := stalePolicyRefusal(false); refusal != nil {
			return *refusal
		}
		return PermissionApprovalResult{Approved: true}
	}

	if autoActive {
		autoVerdict := AutoModeVerdict(ctx, c.toolCall, c.autoContext, c.permEngine, c.isHeadless, c.signal)
		if autoVerdict != nil {
			if autoVerdict.Approved {
				if refusal := stalePolicyRefusal(true); refusal != nil {
					return *refusal
				}
				recordAutomaticDecision(ctx, c.toolCall, permissions.AuditApproved, permissions.AuditSourceAuto, c.permEngine, nil)
				return *autoVerdict
			}
			recordAutomaticDecision(ctx, c.toolCall, permissions.AuditDenied, permissions.AuditSourceAuto, c.permEngine, autoVerdict.Message)
			return *autoVerdict
		}
	}

	// 即将打开提示框：通知 notifier hook（参考实现的 permission_prompt 通知类型）。
	FireNotificationHook(ctx, "TNT needs your permission to use "+c.toolCall.Name, "permission_prompt", c.toolCall.Name)

	note := c.hookAskReason
	if note == nil {
		note = permissionCheck.Reason
	}
	promptResult := RequestUserPermissionResult(ctx, c.toolCall, c.callbacks, note, RequestUserPermissionOptions{Signal: c.signal})
	verdict := PromptVerdict(promptResult)
	if verdict.Approved {
		if refusal := stalePolicyRefusal(false); refusal != nil {
			return *refusal
		}
	}
	return verdict
}

// CheckToolPermissionOptions 是 CheckToolPermissionApproval 的 ask 路径上下文。
type CheckToolPermissionOptions struct {
	HookAllowSkipPrompt bool
	HookAskReason       *string
	AutoContext         *AutoContext
	Signal              context.Context
}

// CheckToolPermissionApproval 判断工具调用是否需要及是否获得许可。
func CheckToolPermissionApproval(
	ctx context.Context,
	perms ToolPermissions,
	toolCall PreprocessedToolCall,
	callbacks *StreamCallbacks,
	isHeadless bool,
	options *CheckToolPermissionOptions,
) PermissionApprovalResult {
	var hookAskReason *string
	hookAllowSkipPrompt := false
	var autoContext *AutoContext
	var signal context.Context
	if options != nil {
		hookAskReason = options.HookAskReason
		hookAllowSkipPrompt = options.HookAllowSkipPrompt
		autoContext = options.AutoContext
		signal = options.Signal
	}
	var services *engine.EngineServices
	if scoped, ok := engine.TryEngineServices(ctx); ok {
		services = scoped
	}
	permEngine := PermissionEngineOf(services)
	callerTable := permEngine == nil || !permEngine.OwnsPolicyTable(perms.Policies)
	var permissionCheck PermissionCheckResult
	if permEngine != nil && !callerTable {
		permissionCheck = permEngine.Check(toolCall)
	} else {
		permissionCheck = CheckToolPermission(permissions.ToolCallRequest{
			Name:      toolCall.Name,
			Arguments: toolCallArguments(toolCall),
		}, perms)
	}

	if permissionCheck.Permission == permissions.PermissionAllow && (hookAllowSkipPrompt || hookAskReason == nil) {
		return PermissionApprovalResult{Approved: true}
	}
	if permissionCheck.Permission == permissions.PermissionAsk ||
		(permissionCheck.Permission == permissions.PermissionAllow && hookAskReason != nil) {
		return resolveAskPermission(ctx, askPermissionContext{
			permissions:   perms,
			toolCall:      toolCall,
			callbacks:     callbacks,
			isHeadless:    isHeadless,
			permEngine:    permEngine,
			callerTable:   callerTable,
			hookAskReason: hookAskReason,
			autoContext:   autoContext,
			signal:        signal,
		}, permissionCheck)
	}
	if permissionCheck.Permission == permissions.PermissionExclude {
		recordAutomaticDecision(ctx, toolCall, permissions.AuditDenied, permissions.AuditSourcePolicy, permEngine, permissionCheck.Reason)
		return PermissionApprovalResult{
			Approved:     false,
			DenialReason: "policy",
			Message:      permissionCheck.Reason,
			Code:         refusalCodeForCheck(permissionCheck),
		}
	}

	recordAutomaticDecision(ctx, toolCall, permissions.AuditDenied, permissions.AuditSourcePolicy, permEngine, nil)
	return PermissionApprovalResult{Approved: false, DenialReason: "policy", Code: permissions.RefusalDenyRule}
}

func toCorePreviews(entries []permissions.ToolCallPreview) []core.PermissionPreview {
	if entries == nil {
		return nil
	}
	out := make([]core.PermissionPreview, 0, len(entries))
	for _, entry := range entries {
		preview := core.PermissionPreview{Type: entry.Type, Content: entry.Content}
		if entry.Color != nil {
			preview.Color = *entry.Color
		}
		if entry.PaddingLeft != nil {
			preview.PaddingLeft = *entry.PaddingLeft
		}
		out = append(out, preview)
	}
	return out
}

// refusalCodeForCheck 把策略层的排除结果归到稳定拒绝码：只读/文档模式约束不是 deny 规则。
func refusalCodeForCheck(check PermissionCheckResult) string {
	if check.MatchedPolicy != nil && check.MatchedPolicy.ReadOnlyOnly {
		return permissions.RefusalReadOnly
	}
	if check.Reason != nil && *check.Reason == permissions.ReadOnlyModeDenial {
		return permissions.RefusalReadOnly
	}
	return permissions.RefusalDenyRule
}
