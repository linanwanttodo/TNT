// 流式工具调用执行：预处理（找工具、修复参数、校验、预运行）、
// 逐个请求权限并在批准后异步派发，最后按计划等待所有调用落盘。
//
// 来源：core/stream/toolExecution.ts
package stream

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
	"github.com/linanwanttodo/TNT/internal/core/tools/specs"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// RepairToolInputHook 修复模型写错形状的参数（core/tools/inputRepair.ts）。
// 返回修好的参数对象与修复项描述。
var RepairToolInputHook = func(input map[string]any, parameters tools.ToolParametersSchema) (map[string]any, []string) {
	repaired := tools.RepairToolInput(input, parameters)
	notes := make([]string, 0, len(repaired.Repairs))
	for _, note := range repaired.Repairs {
		notes = append(notes, note.Key+": "+note.Rule+" -> "+note.Fix)
	}
	return repaired.Input, notes
}

func repairAndValidateCall(call *tools.ToolCall, tool tools.Tool) error {
	argumentsObject, ok := call.Arguments.(map[string]any)
	if ok {
		repairedInput, repairs := RepairToolInputHook(argumentsObject, tool.Parameters)
		if len(repairs) > 0 {
			util.SessionLog.Debug("Repaired tool argument shapes", map[string]any{
				"name":    call.Name,
				"repairs": repairs,
			})
			call.Arguments = repairedInput
			call.ArgumentsStr = mustJSON(repairedInput)
		}
	}
	return tools.ValidateToolCallArgs(*call, tool)
}

// PreprocessStreamedToolCallsResult 是一次批量预处理的结果。
type PreprocessStreamedToolCallsResult struct {
	PreprocessedCalls []tools.PreprocessedToolCall
	ErrorChatEntries  []apis.ChatCompletionMessageParam
}

// PreprocessStreamedToolCalls 校验并预处理一批流式工具调用。
func PreprocessStreamedToolCalls(
	ctx context.Context,
	isHeadless bool,
	toolCalls []tools.ToolCall,
	callbacks *StreamCallbacks,
	canDelegate bool,
) PreprocessStreamedToolCallsResult {
	preprocessedCalls := make([]tools.PreprocessedToolCall, 0, len(toolCalls))
	errorChatEntries := []apis.ChatCompletionMessageParam{}

	// 整批只组装一次工具清单：每个调用都在同一列表上校验，避免重复探测能力与 MCP 快照。
	var availableTools []tools.Tool
	if len(toolCalls) > 0 {
		items := GetAllAvailableToolsHook(ctx, isHeadless, canDelegate)
		availableTools = selection.WithoutDelegationTools(items, canDelegate)
	}

	for _, toolCall := range toolCalls {
		startTime := time.Now().UnixMilli()
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					handleInvalidToolCall(toolCall, fmt.Errorf("%v", recovered), startTime, callbacks, &errorChatEntries)
				}
			}()
			var tool *tools.Tool
			for i := range availableTools {
				if availableTools[i].Name == toolCall.Name {
					tool = &availableTools[i]
					break
				}
			}
			if tool == nil {
				handleInvalidToolCall(toolCall, util.NewTntError(
					util.TntErrorReasonToolNotFound,
					fmt.Sprintf("Tool %s not found. It is either not installed or withheld from this mode; the tools you can call are the ones in this run's tool list.", toolCall.Name),
				), startTime, callbacks, &errorChatEntries)
				return
			}

			// 在参数校验失败变成丢轮之前修复已知别名与类型形状；未知近似键留给校验器报出。
			if err := repairAndValidateCall(&toolCall, *tool); err != nil {
				handleInvalidToolCall(toolCall, err, startTime, callbacks, &errorChatEntries)
				return
			}
			preprocessedCall := tools.PreprocessedToolCall{ToolCall: toolCall, Tool: *tool}

			if tool.Preprocess != nil {
				util.SessionLog.Debug("Preprocessing tool call args", map[string]any{
					"name":      toolCall.Name,
					"arguments": toolCall.Arguments,
				})
				args, _ := toolCall.Arguments.(map[string]any)
				if args == nil {
					args = map[string]any{}
				}
				preprocessed, err := tool.Preprocess(args)
				if err != nil {
					handleInvalidToolCall(toolCall, err, startTime, callbacks, &errorChatEntries)
					return
				}
				preprocessedCopy := preprocessed
				preprocessedCall.PreprocessResult = &preprocessedCopy
			}

			preprocessedCalls = append(preprocessedCalls, preprocessedCall)
		}()
	}

	return PreprocessStreamedToolCallsResult{PreprocessedCalls: preprocessedCalls, ErrorChatEntries: errorChatEntries}
}

func handleInvalidToolCall(
	toolCall tools.ToolCall,
	err error,
	startTime int64,
	callbacks *StreamCallbacks,
	errorChatEntries *[]apis.ChatCompletionMessageParam,
) {
	// 即使失败也通知界面工具已开始。
	if callbacks != nil && callbacks.OnToolStart != nil {
		callbacks.OnToolStart(toolCall.Name, toolCall.Arguments, toolCall.ID)
	}
	NoteToolUpdate(callbacks, toolCall.Name, "calling", ToolUpdateOptions{ToolCallID: toolCall.ID})

	errorReason := util.TntErrorReasonUnknown
	var tntErr *util.TntError
	if errors.As(err, &tntErr) {
		errorReason = tntErr.Reason
	}
	errorMessage := util.RedactToolResultForModel(err.Error(), toolCall.Name)
	util.SessionLog.Error("Invalid tool call", errorMessage, map[string]any{"name": toolCall.Name})

	duration := time.Now().UnixMilli() - startTime
	StreamLogToolResult(map[string]any{
		"toolName":    toolCall.Name,
		"success":     false,
		"durationMs":  duration,
		"error":       errorMessage,
		"errorReason": errorReason,
	})
	*errorChatEntries = append(*errorChatEntries, apis.ChatCompletionMessageParam{
		Role:       "tool",
		ToolCallID: toolCall.ID,
		Content:    errorMessage,
	})
	if callbacks != nil && callbacks.OnToolError != nil {
		callbacks.OnToolError(errorMessage, toolCall.Name)
	}
	NoteToolUpdate(callbacks, toolCall.Name, "errored", ToolUpdateOptions{ToolCallID: toolCall.ID, Result: &errorMessage})
}

// applyUpdatedArguments 应用 PreToolUse 或 PermissionRequest hook 改写的输入，
// 重写后的调用重新校验与预处理，确保实际执行的就是规则层判定过的输入。
func applyUpdatedArguments(
	effectiveCall tools.PreprocessedToolCall,
	updatedArguments any,
	tool tools.Tool,
) (tools.PreprocessedToolCall, error) {
	if updatedArguments == nil {
		return effectiveCall, nil
	}
	if rewrittenArgs, ok := updatedArguments.(map[string]any); ok && len(rewrittenArgs) == 0 {
		return effectiveCall, nil
	}
	rewritten := effectiveCall
	rewritten.Arguments = updatedArguments
	rewritten.ArgumentsStr = mustJSON(updatedArguments)
	rewritten.PreprocessResult = nil
	if err := repairAndValidateCall(&rewritten.ToolCall, tool); err != nil {
		return effectiveCall, err
	}
	if tool.Preprocess != nil {
		args, _ := rewritten.Arguments.(map[string]any)
		if args == nil {
			args = map[string]any{}
		}
		preprocessed, err := tool.Preprocess(args)
		if err != nil {
			return effectiveCall, err
		}
		preprocessedCopy := preprocessed
		rewritten.PreprocessResult = &preprocessedCopy
	}
	return rewritten, nil
}

type recordCanceledCallOptions struct {
	Index          int
	Call           tools.PreprocessedToolCall
	Callbacks      *StreamCallbacks
	EntriesByIndex map[int]ToolResultWithStatus
	Message        string
}

func recordCanceledCall(ctx context.Context, options recordCanceledCallOptions) {
	safeMessage := util.RedactToolResultForModel(options.Message, options.Call.Name)
	options.EntriesByIndex[options.Index] = ToolResultWithStatus{
		ChatCompletionMessageParam: apis.ChatCompletionMessageParam{
			Role:       "tool",
			ToolCallID: options.Call.ID,
			Content:    safeMessage,
		},
		Status: "canceled",
	}
	if options.Callbacks != nil && options.Callbacks.OnToolResult != nil {
		options.Callbacks.OnToolResult(safeMessage, options.Call.Name, "canceled", options.Call.ID, nil)
	}
	NoteToolUpdate(options.Callbacks, options.Call.Name, "canceled", ToolUpdateOptions{
		ToolCallID: options.Call.ID,
		Result:     &safeMessage,
	})
	addSessionToolResult(ctx, options.Call.ID, safeMessage, "canceled")
}

// ToolExecutionOptions 是一次批量执行的上下文覆盖。
type ToolExecutionOptions struct {
	Permissions *permissions.ToolPermissions
	AutoContext *AutoContext
	// Signal 是本次运行的取消信号。
	Signal        context.Context
	ContextWindow *int
}

func permissionEngineFor(ctx context.Context) *permissions.PermissionEngine {
	if services := streamEngineServices(ctx); services != nil {
		return services.PermissionEngine
	}
	return nil
}

func permissionStateOf(ctx context.Context, execution *ToolExecutionOptions) permissions.ToolPermissions {
	if execution != nil && execution.Permissions != nil {
		return *execution.Permissions
	}
	if services := streamEngineServices(ctx); services != nil && services.ToolPermissions != nil {
		if converted, ok := services.ToolPermissions.GetState().Permissions.(permissions.ToolPermissions); ok {
			return converted
		}
		if typed, ok := services.ToolPermissions.GetState().Permissions.(*permissions.ToolPermissions); ok && typed != nil {
			return *typed
		}
	}
	return permissions.ToolPermissions{}
}

// orderedResultGate 让并发执行的结果按工具调用顺序回填。
type orderedResultGate struct {
	mu   sync.Mutex
	cond *sync.Cond
	next int
	done []bool
}

func newOrderedResultGate(total int) *orderedResultGate {
	gate := &orderedResultGate{done: make([]bool, total)}
	gate.cond = sync.NewCond(&gate.mu)
	return gate
}

// waitTurn 阻塞到轮到自己这个下标回填。
func (g *orderedResultGate) waitTurn(index int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	for g.next != index {
		g.cond.Wait()
	}
}

// markDone 标记一个下标的结果已回填并推进可回填的下标。
func (g *orderedResultGate) markDone(index int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if index < 0 || index >= len(g.done) {
		return
	}
	g.done[index] = true
	for g.next < len(g.done) && g.done[g.next] {
		g.next++
	}
	g.cond.Broadcast()
}

type approveAndDispatchCallOptions struct {
	Ctx            context.Context
	Index          int
	Call           tools.PreprocessedToolCall
	PlannedKeys    []string
	ParallelCount  int
	Execution      *ToolExecutionOptions
	Callbacks      *StreamCallbacks
	IsHeadless     bool
	EntriesByIndex map[int]ToolResultWithStatus
	// EntriesMu 保护并行执行时对结果表的并发写入（Go map 并发写会致命崩溃）。
	EntriesMu      *sync.Mutex
	ExecDones      []chan struct{}
	OnToolOutcome  ToolOutcomeHandler
	PublishGate    *orderedResultGate
	StartGate      <-chan struct{}
	CancelSiblings func()
}

type approvalOutcome struct {
	rejected   bool
	stopStream bool
}

// approveAndDispatchCall 解析一次调用的权限阶段，批准后派发执行。
func approveAndDispatchCall(options approveAndDispatchCallOptions) (result approvalOutcome) {
	ctx := options.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	index := options.Index
	call := options.Call
	callbacks := options.Callbacks
	entriesByIndex := options.EntriesByIndex
	execution := options.Execution

	defer func() {
		if recovered := recover(); recovered != nil {
			handlePermissionCheckFailure(ctx, call, fmt.Errorf("%v", recovered), callbacks, entriesByIndex, index)
			result = approvalOutcome{rejected: false}
		}
	}()

	util.SessionLog.Debug("Checking tool permissions", map[string]any{
		"name":      call.Name,
		"arguments": call.Arguments,
	})

	// 在权限检查前通知工具开始，供界面兜底展示。
	if callbacks != nil && callbacks.OnToolStart != nil {
		callbacks.OnToolStart(call.Name, call.Arguments, call.ID)
	}
	NoteToolUpdate(callbacks, call.Name, "calling", ToolUpdateOptions{ToolCallID: call.ID})

	var signal context.Context
	if execution != nil {
		signal = execution.Signal
	}
	preHook := FirePreToolUseHook(ctx, call.Name, call.Arguments, call.ID, signal)
	if preHook.Blocked {
		message := preHook.BlockReason
		if message == "" {
			message = "Hook blocked " + call.Name
		}
		recordCanceledCall(ctx, recordCanceledCallOptions{
			Index:          index,
			Call:           call,
			Callbacks:      callbacks,
			EntriesByIndex: entriesByIndex,
			Message:        message,
		})
		return approvalOutcome{rejected: false}
	}

	effectiveCall, err := applyUpdatedArguments(call, preHook.UpdatedInput, call.Tool)
	if err != nil {
		handlePermissionCheckFailure(ctx, call, err, callbacks, entriesByIndex, index)
		return approvalOutcome{rejected: false}
	}

	permissionState := permissionStateOf(ctx, execution)
	var hookAskReason *string
	if preHook.PermissionDecision == "ask" {
		reason := preHook.PermissionDecisionReason
		if reason == "" {
			reason = "A PreToolUse hook asked you to confirm this call."
		}
		hookAskReason = &reason
	}
	var autoContext *AutoContext
	var execSignal context.Context
	if execution != nil {
		autoContext = execution.AutoContext
		execSignal = execution.Signal
	}
	// hook 的 allow 不替代规则层：策略仍先判定，hook 只是免去弹窗层。
	permissionResult := CheckToolPermissionApproval(ctx, permissionState, effectiveCall, callbacks, options.IsHeadless, &CheckToolPermissionOptions{
		HookAllowSkipPrompt: preHook.PermissionDecision == "allow",
		HookAskReason:       hookAskReason,
		AutoContext:         autoContext,
		Signal:              execSignal,
	})

	if !permissionResult.Approved {
		code := permissionResult.Code
		if code == "" {
			if permissionResult.DenialReason == "user" {
				code = permissions.RefusalDeclined
			} else {
				code = permissions.RefusalDenyRule
			}
		}
		if callbacks != nil && callbacks.OnToolPermissionDenied != nil {
			callbacks.OnToolPermissionDenied(call.Name, call.ID, code)
		}
		denialReason := permissionResult.DenialReason
		if denialReason == "" {
			denialReason = "user"
		}
		deniedMessage := tools.MARKER_PERMISSION_DENIED
		if denialReason == "policy" {
			deniedMessage = "Command blocked by security policy"
		}
		if permissionResult.Message != nil {
			deniedMessage = *permissionResult.Message
		}
		recordCanceledCall(ctx, recordCanceledCallOptions{
			Index:          index,
			Call:           call,
			Callbacks:      callbacks,
			EntriesByIndex: entriesByIndex,
			Message:        deniedMessage,
		})
		return approvalOutcome{rejected: true, stopStream: permissionResult.StopStream}
	}

	// PermissionRequest hook 的改写只在规则层批准后应用，并成为实际执行的调用。
	effectiveCall, err = applyUpdatedArguments(effectiveCall, permissionResult.UpdatedArguments, call.Tool)
	if err != nil {
		handlePermissionCheckFailure(ctx, call, err, callbacks, entriesByIndex, index)
		return approvalOutcome{rejected: false}
	}

	// 派发前最后复核：提示/hook 等待期间的模式切换或规则重载不能让被排除的调用执行。
	activeEngine := permissionEngineFor(ctx)
	if activeEngine != nil && activeEngine.OwnsPolicyTable(permissionState.Policies) {
		latest := activeEngine.Check(permissions.ToolCallRequest{
			Name:      effectiveCall.Name,
			Arguments: toolCallArguments(effectiveCall),
		})
		if latest.Permission == permissions.PermissionExclude {
			message := "Command blocked by security policy"
			if latest.Reason != "" {
				message = latest.Reason
			}
			recordCanceledCall(ctx, recordCanceledCallOptions{
				Index:          index,
				Call:           call,
				Callbacks:      callbacks,
				EntriesByIndex: entriesByIndex,
				Message:        message,
			})
			return approvalOutcome{rejected: true}
		}
	}

	// 立即标记 calling，给界面即时反馈。
	if services := streamEngineServices(ctx); services != nil && services.ChatHistory != nil {
		services.ChatHistory.UpdateToolStatus(call.ID, "calling")
	}

	// 已批准的调用立刻开始执行：派发自行完成执行、落盘、post hook 与发布，
	// 单个失败不会丢弃已经完成的其它调用。
	done := make(chan struct{})
	options.ExecDones[index] = done
	contextWindow := (*int)(nil)
	if execution != nil {
		contextWindow = execution.ContextWindow
	}
	go func() {
		defer close(done)
		DispatchApprovedCall(DispatchApprovedCallOptions{
			Ctx:            ctx,
			Index:          index,
			Call:           call,
			EffectiveCall:  effectiveCall,
			PlannedKeys:    options.PlannedKeys,
			ParallelCount:  options.ParallelCount,
			PreHook:        preHook,
			EntriesByIndex: entriesByIndex,
			EntriesMu:      options.EntriesMu,
			Callbacks:      callbacks,
			OnToolOutcome:  options.OnToolOutcome,
			Signal:         execSignal,
			ContextWindow:  contextWindow,
			PublishGate:    options.PublishGate,
			StartGate:      options.StartGate,
			CancelSiblings: options.CancelSiblings,
		})
	}()
	return approvalOutcome{rejected: false}
}

func handlePermissionCheckFailure(
	ctx context.Context,
	call tools.PreprocessedToolCall,
	err error,
	callbacks *StreamCallbacks,
	entriesByIndex map[int]ToolResultWithStatus,
	index int,
) {
	errorMessage := util.RedactToolResultForModel(
		"Error checking permissions for "+call.Name+": "+err.Error(),
		call.Name,
	)
	util.SessionLog.Error("Permission check failed", errorMessage, map[string]any{"name": call.Name})
	entriesByIndex[index] = ToolResultWithStatus{
		ChatCompletionMessageParam: apis.ChatCompletionMessageParam{
			Role:       "tool",
			ToolCallID: call.ID,
			Content:    errorMessage,
		},
		Status: "errored",
	}
	if callbacks != nil && callbacks.OnToolError != nil {
		callbacks.OnToolError(errorMessage, call.Name)
	}
	NoteToolUpdate(callbacks, call.Name, "errored", ToolUpdateOptions{ToolCallID: call.ID, Result: &errorMessage})
	// 权限错误按执行错误处理，但不中止批次。
	addSessionToolResult(ctx, call.ID, errorMessage, "errored")
}

// ExecuteStreamedToolCallsResult 是一批工具调用的执行结果。
type ExecuteStreamedToolCallsResult struct {
	HasRejection       bool
	StopStream         bool
	ChatHistoryEntries []ToolResultWithStatus
}

// ExecuteStreamedToolCalls 执行预处理过的工具调用批次：权限阶段顺序执行，
// 执行阶段按并发计划分组等待。
func ExecuteStreamedToolCalls(
	ctx context.Context,
	preprocessedCalls []tools.PreprocessedToolCall,
	callbacks *StreamCallbacks,
	isHeadless bool,
	onToolOutcome ToolOutcomeHandler,
	execution *ToolExecutionOptions,
) ExecuteStreamedToolCallsResult {
	if ctx == nil {
		ctx = context.Background()
	}
	// 权限按顺序逐个检查：拒绝必须在其相邻调用开始之前可见。
	plan := specs.PlanToolCallsUsing(preprocessedCalls, concurrencyClaimForCall)
	plannedByIndex := make(map[int]specs.PlannedToolCall[tools.PreprocessedToolCall], len(plan.All))
	for _, planned := range plan.All {
		plannedByIndex[planned.Index] = planned
	}

	// 同批兄弟取消：任一调用失败时取消其它仍在进行的调用。
	baseSignal := ctx
	if execution != nil && execution.Signal != nil {
		baseSignal = execution.Signal
	}
	batchSignal, cancelSiblings := context.WithCancel(baseSignal)
	defer cancelSiblings()
	batchExecution := &ToolExecutionOptions{Permissions: nil, Signal: batchSignal}
	if execution != nil {
		copied := *execution
		copied.Signal = batchSignal
		batchExecution = &copied
	}

	// 步骤启动闸门：独占调用单独成步，必须等前一步全部结束才开始，
	// 因此写工具与任何其它调用都不重叠，只读工具同一步内并行。
	stepStart := make([]chan struct{}, len(plan.Steps))
	for i := range stepStart {
		stepStart[i] = make(chan struct{})
	}
	if len(stepStart) > 0 {
		close(stepStart[0])
	}
	indexStep := make(map[int]int, len(plan.All))
	for stepIndex, step := range plan.Steps {
		for _, planned := range step.Calls {
			indexStep[planned.Index] = stepIndex
		}
	}

	entriesByIndex := map[int]ToolResultWithStatus{}
	entriesMu := &sync.Mutex{}
	execDones := make([]chan struct{}, len(preprocessedCalls))
	publishGate := newOrderedResultGate(len(preprocessedCalls))
	hasRejection := false
	stopStream := false

	for index, call := range preprocessedCalls {
		if stopStream {
			// "拒绝并停止"：批次里剩余的调用不再开始。
			message := "Cancelled: the user denied a tool call and stopped the turn."
			entriesByIndex[index] = ToolResultWithStatus{
				ChatCompletionMessageParam: apis.ChatCompletionMessageParam{
					Role:       "tool",
					ToolCallID: call.ID,
					Content:    message,
				},
				Status: "canceled",
			}
			publishGate.markDone(index)
			if callbacks != nil && callbacks.OnToolResult != nil {
				callbacks.OnToolResult(message, call.Name, "canceled", call.ID, nil)
			}
			continue
		}
		planned, ok := plannedByIndex[index]
		keys := []string{}
		parallelCount := 1
		if ok {
			keys = planned.Keys
			if planned.ParallelCount > 0 {
				parallelCount = planned.ParallelCount
			}
		}
		// 拒绝后不取消后续工具，各自独立处理。
		outcome := approveAndDispatchCall(approveAndDispatchCallOptions{
			Ctx:            ctx,
			Index:          index,
			Call:           call,
			PlannedKeys:    keys,
			ParallelCount:  parallelCount,
			Execution:      batchExecution,
			Callbacks:      callbacks,
			IsHeadless:     isHeadless,
			EntriesByIndex: entriesByIndex,
			EntriesMu:      entriesMu,
			ExecDones:      execDones,
			OnToolOutcome:  onToolOutcome,
			PublishGate:    publishGate,
			StartGate:      stepStart[indexStep[index]],
			CancelSiblings: cancelSiblings,
		})
		if execDones[index] == nil {
			publishGate.markDone(index)
		}
		if outcome.rejected {
			hasRejection = true
		}
		if outcome.stopStream {
			stopStream = true
		}
	}

	// 每步的全部调用结束后才放行下一步，执行闸门只负责同一槽位内的先后顺序。
	stepsDone := make(chan struct{})
	go func() {
		defer close(stepsDone)
		for stepIndex := range plan.Steps {
			for _, planned := range plan.Steps[stepIndex].Calls {
				if planned.Index >= 0 && planned.Index < len(execDones) && execDones[planned.Index] != nil {
					<-execDones[planned.Index]
				}
			}
			if stepIndex+1 < len(stepStart) {
				close(stepStart[stepIndex+1])
			}
		}
	}()
	<-stepsDone

	// 按原始顺序组装最终条目。
	chatHistoryEntries := make([]ToolResultWithStatus, 0, len(preprocessedCalls))
	for index := range preprocessedCalls {
		if entry, ok := entriesByIndex[index]; ok {
			chatHistoryEntries = append(chatHistoryEntries, entry)
		}
	}

	// 单条消息总预算：超出时按最旧优先落盘替换，并把新内容同步回会话历史。
	toolNamesByCallID := make(map[string]string, len(preprocessedCalls))
	for _, call := range preprocessedCalls {
		toolNamesByCallID[call.ID] = call.Name
	}
	contextWindow := (*int)(nil)
	if execution != nil {
		contextWindow = execution.ContextWindow
	}
	budgeted, replacements := ApplyToolResultBudget(chatHistoryEntries, toolNamesByCallID, contextWindow)
	if len(replacements) > 0 {
		replacedByID := make(map[string]ToolResultWithStatus, len(replacements))
		for _, entry := range budgeted {
			replacedByID[entry.ToolCallID] = entry
		}
		for _, record := range replacements {
			if entry, ok := replacedByID[record.ToolCallID]; ok {
				addSessionToolResult(ctx, record.ToolCallID, resultContentText(entry), string(entry.Status))
			}
		}
		chatHistoryEntries = budgeted
	}

	return ExecuteStreamedToolCallsResult{
		HasRejection:       hasRejection,
		StopStream:         stopStream,
		ChatHistoryEntries: chatHistoryEntries,
	}
}

// concurrencyClaimForCall 按工具自身的并发安全标记给出并发声明：
// 只读工具并行（仍可带路径键串行同一文件），写工具独占全局槽。
func concurrencyClaimForCall(call tools.PreprocessedToolCall) specs.ConcurrencyClaim {
	args := toolCallArguments(call)
	if !call.Tool.IsConcurrencySafe(args) {
		return specs.ConcurrencyClaim{Exclusive: true, Keys: []string{specs.GlobalSlot}}
	}
	claim := specs.ClaimForToolCall(call.Name, args)
	if claim.Exclusive {
		return specs.ConcurrencyClaim{Keys: nil}
	}
	return claim
}
