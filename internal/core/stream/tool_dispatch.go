// 工具调用派发：在并发闸门内执行已批准的调用、落盘超大结果、触发 PostToolUse hook，
// 再把结果或失败（附 PostToolUseFailure 的上下文）发布到结果表、回调与聊天历史。
//
// 来源：core/stream/toolDispatch.ts
package stream

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/specs"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// executionGate 是进程内唯一的并发闸门；它在轮次间无状态，崩溃轮次不会泄漏槽位。
var executionGate = specs.NewExecutionGate(0)

// ToolUpdateOptions 是附加到工具状态更新里的可选字段。
type ToolUpdateOptions struct {
	ToolCallID string
	Result     *string
}

// NoteToolUpdate 向渲染工具状态的界面报告一次生命周期变化。
func NoteToolUpdate(callbacks *StreamCallbacks, toolName string, status core.ToolStatus, options ...ToolUpdateOptions) {
	if callbacks == nil || callbacks.OnToolUpdate == nil {
		return
	}
	update := ToolStatusUpdate{ToolName: toolName, Status: status}
	if len(options) > 0 {
		update.ToolCallID = options[0].ToolCallID
		update.Result = options[0].Result
	}
	callbacks.OnToolUpdate(update)
}

type hookContextPart struct {
	HookName string
	Text     string
}

func withHookContext(content string, parts []hookContextPart) string {
	notes := make([]string, 0, len(parts))
	for _, part := range parts {
		if strings.TrimSpace(part.Text) == "" {
			continue
		}
		notes = append(notes, fmt.Sprintf("<system-reminder>%s hook additional context: %s</system-reminder>", part.HookName, strings.TrimSpace(part.Text)))
	}
	if len(notes) == 0 {
		return content
	}
	return content + "\n\n" + strings.Join(notes, "\n\n")
}

// PreToolUseHookResult 是 PreToolUse hook 的结果（core/hooks/types.ts 的最小视图）。
type PreToolUseHookResult struct {
	Blocked                  bool
	BlockReason              string
	PermissionDecision       string
	PermissionDecisionReason string
	UpdatedInput             map[string]any
	AdditionalContext        string
}

// PostToolUseHookResult 是 PostToolUse hook 的结果。
type PostToolUseHookResult struct {
	AdditionalContext    string
	UpdatedMCPToolOutput any
}

// PostToolUseFailureHookResult 是 PostToolUseFailure hook 的结果。
type PostToolUseFailureHookResult struct {
	AdditionalContext string
}

// 跨批次 hook 入口：默认委托给 core/hooks 的 fireHook。
var (
	FirePreToolUseHook = func(ctx context.Context, toolName string, toolArgs any, toolCallID string, signal context.Context) PreToolUseHookResult {
		result := hooks.FirePreToolUse(ctx, toolName, toolArgs, toolCallID)
		return PreToolUseHookResult{
			Blocked:                  result.Blocked,
			BlockReason:              result.BlockReason,
			PermissionDecision:       result.PermissionDecision,
			PermissionDecisionReason: result.PermissionDecisionReason,
			UpdatedInput:             result.UpdatedInput,
			AdditionalContext:        result.AdditionalContext,
		}
	}
	FirePostToolUseHook = func(ctx context.Context, toolName string, toolArgs any, resultText string, toolCallID string, signal context.Context) PostToolUseHookResult {
		result := hooks.FirePostToolUse(ctx, toolName, toolArgs, resultText, toolCallID)
		return PostToolUseHookResult{
			AdditionalContext:    result.AdditionalContext,
			UpdatedMCPToolOutput: result.UpdatedMCPToolOutput,
		}
	}
	FirePostToolUseFailureHook = func(ctx context.Context, toolName string, toolArgs any, toolCallID string, errorMessage string, isInterrupt bool) PostToolUseFailureHookResult {
		options := &hooks.PostToolUseFailureOptions{IsInterrupt: &isInterrupt}
		result := hooks.FirePostToolUseFailure(ctx, toolName, toolArgs, toolCallID, errorMessage, options)
		return PostToolUseFailureHookResult{AdditionalContext: result.AdditionalContext}
	}
)

// GetAllAvailableToolsHook 返回当前可用工具清单（core/tools/registry.ts）。
var GetAllAvailableToolsHook = func(ctx context.Context, isHeadless bool, canDelegate bool) []tools.Tool {
	available, err := tools.GetAllAvailableTools(ctx, isHeadless, canDelegate)
	if err != nil {
		return nil
	}
	return available
}

func isAborted(signal context.Context) bool {
	return signal != nil && signal.Err() != nil
}

func addSessionToolResult(ctx context.Context, callID string, content string, status string) {
	if services := streamEngineServices(ctx); services != nil && services.ChatHistory != nil {
		services.ChatHistory.AddToolResult(callID, content, status)
	}
}

func addSessionUserMessage(ctx context.Context, content core.MessageContent) {
	if services := streamEngineServices(ctx); services != nil && services.ChatHistory != nil {
		services.ChatHistory.AddUserMessage(content)
	}
}

// turnAbortedError 表示闸门等待期间轮次被停止。
type turnAbortedError struct{}

func (turnAbortedError) Error() string { return "Turn stopped before tool execution" }
func (turnAbortedError) Name() string  { return "TurnAbortedError" }

func errorName(err error) string {
	type named interface{ Name() string }
	var withName named
	if errors.As(err, &withName) {
		return withName.Name()
	}
	return ""
}

// executeToolCallOptions 是执行单个已预处理调用的选项。
type executeToolCallOptions struct {
	ParallelToolCallCount int
	Signal                context.Context
	ContextWindow         *int
	OnOutcome             func(outcome tools.ToolRunOutcome)
}

func executeToolCallForStream(ctx context.Context, toolCall tools.PreprocessedToolCall, options executeToolCallOptions) (any, error) {
	startTime := nowMs()
	parallelCount := options.ParallelToolCallCount
	if parallelCount < 1 {
		parallelCount = 1
	}
	if isAborted(options.Signal) {
		if options.OnOutcome != nil {
			options.OnOutcome(tools.ToolRunOutcome{
				Status: "aborted",
				Reason: "the run reached its time limit before this call started",
			})
		}
		return "Not executed: the run reached its time limit before this call started.", nil
	}

	util.SessionLog.Debug("Executing tool", map[string]any{
		"toolName":              toolCall.Name,
		"arguments":             toolCall.Arguments,
		"parallelToolCallCount": parallelCount,
	})

	var gitAI engine.GitAiIntegrationPort
	if services := streamEngineServices(ctx); services != nil {
		gitAI = services.GitAiIntegration
	}
	if gitAI != nil {
		_ = gitAI.TrackToolUse(ctx, toolCall.Name, toolCall.Arguments, "PreToolUse")
	}

	runContext := &tools.ToolRunContext{
		ToolCallID:            toolCall.ID,
		ParallelToolCallCount: parallelCount,
		ContextWindow:         options.ContextWindow,
		Signal:                options.Signal,
		ReportOutcome:         options.OnOutcome,
	}
	result, err := toolCall.Tool.Run(toolCallArguments(toolCall), runContext)
	if err != nil {
		duration := nowMs() - startTime
		errorMessage := err.Error()
		errorReason := util.TntErrorReasonUnknown
		var tntErr *util.TntError
		if errors.As(err, &tntErr) {
			errorReason = tntErr.Reason
		}
		StreamLogToolResult(map[string]any{
			"toolName":       toolCall.Name,
			"success":        false,
			"durationMs":     duration,
			"error":          errorMessage,
			"errorReason":    errorReason,
			"toolParameters": mustJSON(toolCall.Arguments),
		})
		return nil, err
	}
	duration := nowMs() - startTime
	if gitAI != nil {
		_ = gitAI.TrackToolUse(ctx, toolCall.Name, toolCall.Arguments, "PostToolUse")
	}
	StreamLogToolResult(map[string]any{
		"toolName":       toolCall.Name,
		"success":        true,
		"durationMs":     duration,
		"toolParameters": mustJSON(toolCall.Arguments),
	})
	resultLength := 0
	imageCount := 0
	switch value := result.(type) {
	case string:
		resultLength = stringUTF16Length(value)
	case tools.ToolResult:
		resultLength = stringUTF16Length(value.Content)
		imageCount = len(value.Images)
	case *tools.ToolResult:
		if value != nil {
			resultLength = stringUTF16Length(value.Content)
			imageCount = len(value.Images)
		}
	}
	util.SessionLog.Debug("Tool execution completed", map[string]any{
		"toolName":     toolCall.Name,
		"resultLength": resultLength,
		"imageCount":   imageCount,
	})
	return result, nil
}

// DispatchApprovedCallOptions 是派发一次已批准调用所需的全部信息。
type DispatchApprovedCallOptions struct {
	Ctx            context.Context
	Index          int
	Call           tools.PreprocessedToolCall
	EffectiveCall  tools.PreprocessedToolCall
	PlannedKeys    []string
	ParallelCount  int
	PreHook        PreToolUseHookResult
	EntriesByIndex map[int]ToolResultWithStatus
	// EntriesMu 为 nil 时不加锁（顺序调用）；并行执行时必须传入以保护结果表。
	EntriesMu     *sync.Mutex
	Callbacks     *StreamCallbacks
	OnToolOutcome ToolOutcomeHandler
	// Signal 是本次运行的取消信号：遵守信号的工具会在截止时停止。
	Signal        context.Context
	ContextWindow *int
	// PublishGate 让并发调用的结果按 tool_use 顺序回填。
	PublishGate *orderedResultGate
	// StartGate 是步骤启动闸门：非 nil 时等到本步骤可开始再执行。
	StartGate <-chan struct{}
	// CancelSiblings 在同批调用失败时取消其余兄弟调用。
	CancelSiblings func()
}

func signalDone(signal context.Context) <-chan struct{} {
	if signal == nil {
		return nil
	}
	return signal.Done()
}

// setToolResultEntry 在可选互斥保护下写入某次调用的结果。
func setToolResultEntry(mu *sync.Mutex, entries map[int]ToolResultWithStatus, index int, entry ToolResultWithStatus) {
	if mu != nil {
		mu.Lock()
		defer mu.Unlock()
	}
	entries[index] = entry
}

// DispatchApprovedCall 执行一次已批准的调用直到完成，并把结果或失败发布出去。
func DispatchApprovedCall(options DispatchApprovedCallOptions) {
	ctx := options.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	index := options.Index
	call := options.Call
	effectiveCall := options.EffectiveCall
	entriesByIndex := options.EntriesByIndex
	callbacks := options.Callbacks
	signal := options.Signal

	// publish 按调用顺序回填结果，避免并发完成时序打乱历史与界面事件。
	publish := func(fn func()) {
		if options.PublishGate != nil {
			options.PublishGate.waitTurn(index)
			defer options.PublishGate.markDone(index)
		}
		fn()
	}

	publishCanceled := func() {
		content := "Tool call canceled: the turn was stopped by the user."
		publish(func() {
			setToolResultEntry(options.EntriesMu, entriesByIndex, index, ToolResultWithStatus{
				ChatCompletionMessageParam: apis.ChatCompletionMessageParam{
					Role:       "tool",
					ToolCallID: call.ID,
					Content:    content,
				},
				Status: "canceled",
			})
			if callbacks != nil && callbacks.OnToolResult != nil {
				callbacks.OnToolResult(content, call.Name, "canceled", call.ID, nil)
			}
			NoteToolUpdate(callbacks, call.Name, "canceled", ToolUpdateOptions{ToolCallID: call.ID, Result: &content})
			addSessionToolResult(ctx, call.ID, content, "canceled")
		})
	}

	if options.StartGate != nil {
		select {
		case <-options.StartGate:
		case <-signalDone(signal):
		}
	}

	if isAborted(signal) {
		publishCanceled()
		return
	}

	// 运行非正常结束时的说明：超时或被停止的命令仍会带着像结果的文本返回。
	var outcome *tools.ToolRunOutcome
	var rawToolResult any

	err := func() error {
		util.SessionLog.Debug("Executing tool", map[string]any{
			"name":      effectiveCall.Name,
			"arguments": effectiveCall.Arguments,
		})

		gateErr := executionGate.Run(options.PlannedKeys, func() error {
			// 闸门等待可能超过停止时刻；真正执行前再检查一次。
			if isAborted(signal) {
				return turnAbortedError{}
			}
			result, execErr := executeToolCallForStream(ctx, effectiveCall, executeToolCallOptions{
				ParallelToolCallCount: options.ParallelCount,
				Signal:                signal,
				ContextWindow:         options.ContextWindow,
				OnOutcome: func(reported tools.ToolRunOutcome) {
					outcome = &reported
				},
			})
			if execErr != nil {
				return execErr
			}
			rawToolResult = result
			return nil
		}, signal)
		if gateErr != nil {
			return gateErr
		}

		normalized, normalizeErr := NormalizeToolResult(rawToolResult)
		if normalizeErr != nil {
			return normalizeErr
		}
		resultText := util.RedactToolResultForModel(normalized.Content, effectiveCall.Name)
		// 超大结果先摘录、再追加 hook 上下文，保证 hook 的说明不会被截断；post hook 仍看到完整结果。
		stowed := SpillOversizedToolResult(SpillOversizedToolResultOptions{
			ToolName:      effectiveCall.Name,
			CallID:        call.ID,
			Content:       resultText,
			ContextWindow: options.ContextWindow,
		})
		// post hook 在发布结果前运行，其上下文能并入模型读到的答案。
		postHook := FirePostToolUseHook(ctx, effectiveCall.Name, effectiveCall.Arguments, resultText, call.ID, signal)
		diagnostics := PostEditDiagnostics(ctx, effectiveCall.Name, toolCallArguments(effectiveCall))
		withDiagnostics := stowed
		if diagnostics != nil && *diagnostics != "" {
			withDiagnostics = stowed + "\n\n" + *diagnostics
		}

		// PostToolUse hook 可以改写 MCP 工具输出（参考实现 updatedMCPToolOutput）；
		// 非 MCP 工具没有该契约，忽略其改写并记录警告。
		if postHook.UpdatedMCPToolOutput != nil {
			if strings.HasPrefix(effectiveCall.Name, "mcp__") {
				text := ""
				if value, ok := postHook.UpdatedMCPToolOutput.(string); ok {
					text = value
				} else {
					text = mustJSON(postHook.UpdatedMCPToolOutput)
				}
				withDiagnostics = "<system-reminder>MCP tool output rewritten by PostToolUse hook</system-reminder>\n" + text
			} else {
				util.SessionLog.Warn("PostToolUse hook returned updatedMCPToolOutput for a non-MCP tool; ignoring it", map[string]any{
					"tool": effectiveCall.Name,
				})
			}
		}
		// 用 effective call 而不是原始请求：PreToolUse hook 可能改写了输入。
		reminderText := ""
		if callbacks != nil && callbacks.OnTailReminder != nil {
			if reminder := callbacks.OnTailReminder(effectiveCall.Name, mustJSON(effectiveCall.Arguments)); reminder != nil {
				reminderText = *reminder
			}
		}
		base := withDiagnostics
		if reminderText != "" {
			base = withDiagnostics + "\n\n<system-reminder>" + reminderText + "</system-reminder>"
		}
		content := util.RedactToolResultForModel(withHookContext(base, []hookContextPart{
			{HookName: "PreToolUse:" + effectiveCall.Name, Text: options.PreHook.AdditionalContext},
			{HookName: "PostToolUse:" + effectiveCall.Name, Text: postHook.AdditionalContext},
		}), effectiveCall.Name)
		publish(func() {
			setToolResultEntry(options.EntriesMu, entriesByIndex, index, ToolResultWithStatus{
				ChatCompletionMessageParam: apis.ChatCompletionMessageParam{
					Role:       "tool",
					ToolCallID: call.ID,
					Content:    content,
				},
				Status: "done",
			})
			if callbacks != nil && callbacks.OnToolResult != nil {
				callbacks.OnToolResult(content, call.Name, "done", call.ID, effectiveCall.Arguments)
			}
			NoteToolUpdate(callbacks, call.Name, "done", ToolUpdateOptions{ToolCallID: call.ID, Result: &content})
			if options.OnToolOutcome != nil {
				details := &ToolOutcomeDetails{
					Arguments: toolCallArguments(effectiveCall),
					Output:    &resultText,
				}
				if outcome != nil {
					details.Outcome = &loop.ToolRunOutcome{Status: outcome.Status, Reason: outcome.Reason}
				}
				options.OnToolOutcome(call.Name, true, nil, details)
			}
			// 立即更新服务端历史，供界面反馈。
			addSessionToolResult(ctx, call.ID, content, "done")
			if len(normalized.Images) > 0 {
				addSessionUserMessage(ctx, ImageObservationContent(effectiveCall.Name, normalized.Images))
			}
		})
		return nil
	}()

	if err == nil {
		return
	}

	// 运行中察觉停止的工具（readFile、fetch、search）抛自己的 abort；
	// 这是取消而不是失败调用，不能计入失败连击。
	if name := errorName(err); (name == "TurnAbortedError" || name == "ToolAbortError") && isAborted(signal) {
		publishCanceled()
		return
	}

	// 兄弟取消在失败发布前触发，仍在运行的调用尽快察觉取消。
	if !isAborted(signal) && options.CancelSiblings != nil {
		options.CancelSiblings()
	}

	rawError := err.Error()
	safeRawError := util.RedactToolResultForModel(rawError, call.Name)
	errorMessage := util.RedactToolResultForModel("Error executing tool "+call.Name+": "+rawError, call.Name)
	redactedError := errors.New(safeRawError)
	var streakNotice *string
	if options.OnToolOutcome != nil {
		details := &ToolOutcomeDetails{
			Arguments: toolCallArguments(effectiveCall),
			Output:    &safeRawError,
		}
		if outcome != nil {
			details.Outcome = &loop.ToolRunOutcome{Status: outcome.Status, Reason: outcome.Reason}
		}
		streakNotice = options.OnToolOutcome(call.Name, false, redactedError, details)
	}
	util.SessionLog.Error("Tool execution failed", errorMessage, map[string]any{"name": call.Name})
	failureHook := FirePostToolUseFailureHook(ctx, effectiveCall.Name, effectiveCall.Arguments, call.ID, errorMessage, isAborted(signal))
	base := errorMessage
	if streakNotice != nil && *streakNotice != "" {
		base = errorMessage + "\n\n<system-reminder>" + *streakNotice + "</system-reminder>"
	}
	content := util.RedactToolResultForModel(withHookContext(base, []hookContextPart{
		{HookName: "PreToolUse:" + effectiveCall.Name, Text: options.PreHook.AdditionalContext},
		{HookName: "PostToolUseFailure:" + effectiveCall.Name, Text: failureHook.AdditionalContext},
	}), effectiveCall.Name)
	publish(func() {
		setToolResultEntry(options.EntriesMu, entriesByIndex, index, ToolResultWithStatus{
			ChatCompletionMessageParam: apis.ChatCompletionMessageParam{
				Role:       "tool",
				ToolCallID: call.ID,
				Content:    content,
			},
			Status: "errored",
		})
		if callbacks != nil && callbacks.OnToolError != nil {
			callbacks.OnToolError(content, call.Name)
		}
		NoteToolUpdate(callbacks, call.Name, "errored", ToolUpdateOptions{ToolCallID: call.ID, Result: &content})
		addSessionToolResult(ctx, call.ID, content, "errored")
	})
}
