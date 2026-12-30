// 在事件契约后面启动一轮引擎对话：事件流、中止控制、终止原因句柄。
// 这是会话包里唯一导入 stream 的模块；界面要么等待 RunAgentTurn，要么持有句柄监听/中止。
// 来源：core/session/controller.ts
package session

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// AgentTurnOptions 是启动一轮的参数。
type AgentTurnOptions struct {
	ChatHistory      []core.ChatHistoryItem
	Model            schemas.ModelConfig
	LLMAPI           apis.BaseLlmApi
	Context          context.Context
	Callbacks        *stream.StreamCallbacks
	IsCompacting     bool
	TurnBudgetLimits *loop.TurnBudgetLimits
	RunOverrides     *stream.StreamRunOverrides
	SessionID        string
	TurnID           string
	OnEvent          func(event map[string]any)
}

// AgentTurnController 是一轮对话的句柄。
type AgentTurnController struct {
	SessionID string
	TurnID    string
	Cancel    context.CancelFunc
	done      chan turnResult
	once      sync.Mutex
	result    *turnResult
}

type turnResult struct {
	content string
	err     error
}

var turnCounter int64

func nextTurnID() string {
	counter := atomic.AddInt64(&turnCounter, 1)
	return fmt.Sprintf("turn-%d-%d", time.Now().UnixMilli(), counter)
}

func lastUserInput(history []core.ChatHistoryItem) string {
	for index := len(history) - 1; index >= 0; index-- {
		item := history[index]
		if item.Hidden || item.Message.Role != "user" {
			continue
		}
		text := MessageContentText(item.Message.Content)
		if text != "" {
			return text
		}
	}
	return ""
}

// StartAgentTurn 在事件契约后面启动一轮引擎对话。
func StartAgentTurn(options AgentTurnOptions) *AgentTurnController {
	ctx := options.Context
	if ctx == nil {
		ctx = context.Background()
	}
	sessionID := options.SessionID
	if sessionID == "" {
		if key := cache.CurrentPromptCacheKey(); key != nil && *key != "" {
			sessionID = *key
		} else {
			sessionID = "session"
		}
	}
	var modeOverride *config.PermissionMode
	var headlessOverride *bool
	if options.RunOverrides != nil {
		if options.RunOverrides.Mode != nil {
			mode := config.PermissionMode(*options.RunOverrides.Mode)
			modeOverride = &mode
		}
		headlessOverride = options.RunOverrides.IsHeadless
	}
	snapshotID := sessionID
	snapshot := config.CaptureRunSnapshot(config.RunSnapshotOverrides{SessionID: &snapshotID, Mode: modeOverride, IsHeadless: headlessOverride})
	runOverrides := &stream.StreamRunOverrides{}
	if options.RunOverrides != nil {
		*runOverrides = *options.RunOverrides
	}
	if runOverrides.Mode == nil {
		mode := string(snapshot.Mode)
		runOverrides.Mode = &mode
	}
	if runOverrides.IsHeadless == nil {
		isHeadless := snapshot.IsHeadless
		runOverrides.IsHeadless = &isHeadless
	}
	if runOverrides.SessionID == "" {
		runOverrides.SessionID = sessionID
	}
	turnID := options.TurnID
	if turnID == "" {
		turnID = nextTurnID()
	}
	turnCtx, cancel := context.WithCancel(ctx)

	emit := func(event map[string]any) {
		if services, ok := engine.TryEngineServices(ctx); ok && services.Emit != nil {
			services.Emit(event)
		}
		if options.OnEvent != nil {
			options.OnEvent(event)
		}
	}
	events := stream.CreateAgentEventStream(stream.AgentEventStreamOptions{SessionID: sessionID, TurnID: turnID, Emit: emit})
	userInput := lastUserInput(options.ChatHistory)
	started := map[string]any{
		"type":          "turn.started",
		"model":         options.Model.Model,
		"historyLength": len(options.ChatHistory),
	}
	if userInput != "" {
		started["userInput"] = userInput
	}
	events.Publish(started)

	var terminationMu sync.Mutex
	var termination *struct {
		reason loop.TerminationReason
		notice string
	}
	inner := options.Callbacks
	wrappedInner := &stream.StreamCallbacks{}
	if inner != nil {
		*wrappedInner = *inner
	}
	wrappedInner.OnTurnTerminated = func(reason loop.TerminationReason, detail *stream.TurnTerminatedDetail) {
		notice := ""
		if detail != nil && detail.Notice != nil {
			notice = *detail.Notice
		}
		terminationMu.Lock()
		termination = &struct {
			reason loop.TerminationReason
			notice string
		}{reason: reason, notice: notice}
		terminationMu.Unlock()
		if inner != nil && inner.OnTurnTerminated != nil {
			inner.OnTurnTerminated(reason, detail)
		}
	}
	callbacks := events.Callbacks(wrappedInner)

	controller := &AgentTurnController{SessionID: sessionID, TurnID: turnID, Cancel: cancel, done: make(chan turnResult, 1)}
	go func() {
		scopedCtx := ctx
		if services, ok := engine.TryEngineServices(ctx); ok {
			copyServices := *services
			copyServices.PublishEvent = func(event any) { events.Publish(map[string]any{"raw": event}) }
			scopedCtx = engine.WithEngineServices(ctx, &copyServices)
		}
		response, err := stream.StreamChatResponse(scopedCtx, options.ChatHistory, options.Model, options.LLMAPI, turnCtx, callbacks, options.IsCompacting, options.TurnBudgetLimits, runOverrides)
		if err != nil {
			message := err.Error()
			events.Publish(map[string]any{"type": "turn.failed", "message": message})
			controller.done <- turnResult{err: err}
			return
		}
		terminationMu.Lock()
		current := termination
		terminationMu.Unlock()
		if current != nil {
			if loop.IsNormalTermination(current.reason) {
				events.Publish(map[string]any{"type": "turn.completed", "content": response})
			} else {
				interrupted := map[string]any{"type": "turn.interrupted", "reason": current.reason}
				if current.notice != "" {
					interrupted["notice"] = current.notice
				}
				events.Publish(interrupted)
			}
		} else if turnCtx.Err() != nil {
			events.Publish(map[string]any{"type": "turn.interrupted", "reason": "user_abort"})
		} else {
			events.Publish(map[string]any{"type": "turn.completed", "content": response})
		}
		controller.done <- turnResult{content: response}
	}()
	return controller
}

// Done 返回一个等待本轮结束的函数（对应 TS 的 done Promise）。
func (c *AgentTurnController) Done() (string, error) {
	c.once.Lock()
	if c.result == nil {
		c.once.Unlock()
		result := <-c.done
		c.once.Lock()
		c.result = &result
		c.once.Unlock()
	}
	result := c.result
	c.once.Unlock()
	if result.err != nil {
		return "", result.err
	}
	return result.content, nil
}

// Interrupt 中止本轮（默认原因 user_abort）。
func (c *AgentTurnController) Interrupt(reason string) {
	if reason == "" {
		reason = "user_abort"
	}
	if c.Cancel != nil {
		c.Cancel()
	}
}

// RunAgentTurn 只关心文本的调用方使用。
func RunAgentTurn(options AgentTurnOptions) (string, error) {
	return StartAgentTurn(options).Done()
}

var _ = strings.TrimSpace
