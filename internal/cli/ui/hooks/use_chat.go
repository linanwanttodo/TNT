// 聊天主状态机（TS 的 useChat hook）：会话创建/恢复、消息处理流水线、
// 流式响应、中断、斜杠命令、压缩、编辑/回滚、权限与问答应答、远程同步接线。
// Go 版把 React state 变成字段与回调，行为与分支对齐 TS 实现。
//
// 来源：extensions/cli/src/ui/hooks/useChat.ts
package hooks

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
	"github.com/linanwanttodo/TNT/internal/cli/compaction"
	"github.com/linanwanttodo/TNT/internal/cli/memory"
	"github.com/linanwanttodo/TNT/internal/cli/permissions"
	"github.com/linanwanttodo/TNT/internal/cli/protocol"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	cliSession "github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/cli/stream"
	clisubagent "github.com/linanwanttodo/TNT/internal/cli/subagent"
	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/cli/ui/commands"
	cliutils "github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	corei18n "github.com/linanwanttodo/TNT/internal/core/i18n"
	corepermissions "github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coreSession "github.com/linanwanttodo/TNT/internal/core/session"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	coresubagent "github.com/linanwanttodo/TNT/internal/core/subagent"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	"github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// recordTurnCheckpoint 在自动检查点开启时为本轮记录工作区检查点。
func recordTurnCheckpoint(sessionID string, history []core.ChatHistoryItem) {
	if !coreSession.ShouldAutoCheckpoint() {
		return
	}
	turnIndex := 0
	for _, item := range history {
		if item.Message.Role == "user" {
			turnIndex++
		}
	}
	cwd, _ := os.Getwd()
	if _, err := coreSession.CreateWorkspaceCheckpoint(coreSession.CreateWorkspaceCheckpointOptions{
		SessionID:    sessionID,
		WorkspaceDir: cwd,
		TurnIndex:    turnIndex,
		Label:        corei18n.T("chatCli.checkpointLabel", map[string]any{"turn": turnIndex}),
	}); err != nil {
		util.Logger.Warn("Could not create a workspace checkpoint", map[string]any{"error": err})
	}
}

// RunOneTurn 把共享排空循环交来的一条排队消息交给处理函数。
// 渲染停顿留在这里，让 TUI 在下一轮开始前画出出队；进入前已中止的信号表示轮次被停止。
func RunOneTurn(ctx context.Context, queued *stream.QueuedMessage, processQueuedMessage func(message string, imageMap map[string][]byte)) {
	if ctx != nil && ctx.Err() != nil {
		return
	}
	if queued == nil {
		return
	}
	util.Logger.Debug("processing queued message", map[string]any{"queued": queued.Message})
	time.Sleep(100 * time.Millisecond)
	if processQueuedMessage != nil {
		processQueuedMessage(queued.Message, queued.ImageMap)
	}
}

// RegisterStopRequestListener 把其它表面的停止请求桥接到 TUI 的中断路径。
// getHandleInterrupt 让处理函数读取当前状态而不是挂载时的闭包。
func RegisterStopRequestListener(getHandleInterrupt func() func()) func() {
	return services.TurnRunnerInstance.OnStopRequest(func() {
		if getHandleInterrupt == nil {
			return
		}
		if handler := getHandleInterrupt(); handler != nil {
			handler()
		}
	})
}

// ChatController 是 useChat 的 Go 形态。
type ChatController struct {
	Props UseChatProps

	CurrentSession          core.Session
	ChatHistory             []core.ChatHistoryItem
	IsWaitingForResponse    bool
	StreamingText           *string
	StreamingReasoning      *string
	ResponseStartTime       *int64
	IsCompacting            bool
	CompactionStartTime     *int64
	InputMode               bool
	AttachedFiles           []AttachedFile
	ActivePermissionRequest *ActivePermissionRequest
	ActiveQuizQuestion      *ActiveQuizQuestion
	ActiveCommandInput      *ActiveCommandInput
	WasInterrupted          bool
	TurnStatus              string
	QueuedMessages          []*stream.QueuedMessage
	CompactionIndex         *int
	// OnChange 在界面需要重绘时触发（TUI 事件推送入口，替代高频轮询）。
	OnChange func()

	mu                        sync.Mutex
	abortController           *InterruptController
	compactionAbortController *InterruptController
	compactionRunning         bool
	pendingInterrupt          bool
	processing                bool
	turnRunning               bool
	lastAssistantText         *string
	lastUserMessage           *string
	initialRules              []string
	isChatHistoryInitialized  bool
	closed                    bool
	cleanups                  []func()
	queuedPipeline            func(queued *stream.QueuedMessage)
	remoteHostActive          bool
	remotePhoneConnected      bool
}

// notifyChange 通知界面状态已变化。
func (c *ChatController) notifyChange() {
	if c.OnChange != nil {
		c.OnChange()
	}
}

// UseChat 创建聊天主状态机并启动会话/服务初始化流程。
func UseChat(props UseChatProps) *ChatController {
	controller := &ChatController{
		Props:        props,
		InputMode:    true,
		TurnStatus:   "idle",
		initialRules: props.AdditionalRules,
		cleanups:     []func(){},
	}

	// 初始化当前会话。
	if props.IsRemoteMode {
		controller.CurrentSession = coreSession.CreateSession([]core.ChatHistoryItem{}, "", coreSession.CreateSessionOptions{})
	} else if props.Fork != "" {
		if sessionToFork := coreSession.LoadSessionByID(props.Fork); sessionToFork != nil {
			controller.CurrentSession = coreSession.StartNewSession(sessionToFork.History)
		} else {
			controller.CurrentSession = coreSession.CreateSession([]core.ChatHistoryItem{}, "", coreSession.CreateSessionOptions{})
		}
	} else if props.Resume {
		if saved := coreSession.ResumeSession(props.SessionID); saved != nil {
			controller.CurrentSession = *saved
		} else {
			if conflict := coreSession.TakeSessionLeaseConflict(); conflict != nil {
				util.Logger.Warn("Session is open in another TNT process", conflict)
			}
			controller.CurrentSession = coreSession.CreateSession([]core.ChatHistoryItem{}, "", coreSession.CreateSessionOptions{})
		}
	} else {
		controller.CurrentSession = coreSession.CreateSession([]core.ChatHistoryItem{}, "", coreSession.CreateSessionOptions{})
	}

	if props.FullMode && !controller.CurrentSession.FullMode {
		coreSession.SetSessionFullMode(true)
		controller.CurrentSession.FullMode = true
	}

	// 聊天历史由 ChatHistoryService 驱动（单一真源）。
	if services.Services.ChatHistory.IsInitialized() {
		controller.ChatHistory = services.Services.ChatHistory.GetHistory()
	} else {
		controller.ChatHistory = controller.CurrentSession.History
	}
	sessionData := controller.CurrentSession
	services.Services.ChatHistory.Initialize(&sessionData, props.IsRemoteMode)
	controller.ChatHistory = services.Services.ChatHistory.GetHistory()

	controller.isChatHistoryInitialized = props.IsRemoteMode ||
		(props.Resume && len(controller.CurrentSession.History) > 0) ||
		(props.Fork != "" && len(controller.CurrentSession.History) > 0)

	if (props.Resume || props.Fork != "") && len(controller.CurrentSession.History) > 0 {
		controller.CompactionIndex = corecompaction.FindCompactionIndex(controller.CurrentSession.History)
	}

	// 队列展示订阅：队列是权威，每次事件都从快照重绘。
	controller.QueuedMessages = append([]*stream.QueuedMessage{}, stream.MessageQueueInstance.GetAllMessages()...)
	syncQueued := func(_ any) {
		controller.QueuedMessages = append([]*stream.QueuedMessage{}, stream.MessageQueueInstance.GetAllMessages()...)
	}
	for _, event := range []string{"messageQueued", "messageDequeued", "messageRemoved", "messageUpdated", "messageCleared"} {
		controller.cleanups = append(controller.cleanups, stream.MessageQueueInstance.On(event, syncQueued))
	}

	// 问答与命令输入事件订阅。
	quizSvc := services.Services.Quiz
	onQuestion := func(args ...any) {
		if len(args) > 0 {
			if event, ok := args[0].(ActiveQuizQuestion); ok {
				controller.ActiveQuizQuestion = &event
				controller.notifyChange()
			}
		}
	}
	onSettled := func(_ ...any) {
		controller.ActiveQuizQuestion = nil
		controller.notifyChange()
	}
	quizSvc.On("questionRequested", onQuestion)
	quizSvc.On("questionAnswered", onSettled)
	quizSvc.On("questionCancelled", onSettled)
	controller.cleanups = append(controller.cleanups, func() {
		quizSvc.Off("questionRequested", onQuestion)
		quizSvc.Off("questionAnswered", onSettled)
		quizSvc.Off("questionCancelled", onSettled)
	})

	inputSvc := services.Services.CommandInput
	onInputRequested := func(args ...any) {
		if len(args) > 0 {
			if event, ok := args[0].(ActiveCommandInput); ok {
				controller.ActiveCommandInput = &event
				controller.notifyChange()
			}
		}
	}
	onInputSettled := func(_ ...any) {
		controller.ActiveCommandInput = nil
		controller.notifyChange()
	}
	inputSvc.On("inputRequested", onInputRequested)
	inputSvc.On("inputAnswered", onInputSettled)
	inputSvc.On("inputCancelled", onInputSettled)
	controller.cleanups = append(controller.cleanups, func() {
		inputSvc.Off("inputRequested", onInputRequested)
		inputSvc.Off("inputAnswered", onInputSettled)
		inputSvc.Off("inputCancelled", onInputSettled)
	})

	// SessionStart/SessionEnd 钩子。
	source := "startup"
	if props.Resume {
		source = "resume"
	}
	modelName := ""
	if props.Model != nil {
		modelName = props.Model.Model
	}
	sourceValue := hooks.SessionStartSourceStartup
	if source == "resume" {
		sourceValue = hooks.SessionStartSourceResume
	}
	go hooks.FireSessionStart(context.Background(), sourceValue, modelName)
	controller.cleanups = append(controller.cleanups, func() {
		go hooks.FireSessionEnd(context.Background(), hooks.SessionEndReasonOther)
	})

	// 远程事件流与可重连状态同步。
	if props.IsRemoteMode && props.RemoteURL != "" && os.Getenv("NODE_ENV") != "test" {
		stopSync := SetupRemoteSync(SetupRemoteSyncOptions{
			RemoteURL:               props.RemoteURL,
			Token:                   props.RemoteToken,
			SetIsWaitingForResponse: func(value bool) { controller.IsWaitingForResponse = value },
			SetResponseStartTime: func(updater func(prev *int64) *int64) {
				controller.ResponseStartTime = updater(controller.ResponseStartTime)
			},
			SetActivePermissionRequest: func(updater func(current *ActivePermissionRequest) *ActivePermissionRequest) {
				controller.ActivePermissionRequest = updater(controller.ActivePermissionRequest)
				controller.notifyChange()
			},
		})
		controller.cleanups = append(controller.cleanups, stopSync)
	}

	// 聊天历史初始化（非远程且尚未初始化时）。
	if !props.IsRemoteMode && !controller.isChatHistoryInitialized {
		if len(controller.ChatHistory) == 0 {
			history := InitChatHistory(props.Resume, props.AdditionalRules)
			controller.setChatHistoryValue(history)
		}
		controller.isChatHistoryInitialized = true
	}

	// 初始提示与额外提示：在历史初始化后组合并作为用户消息处理。
	if (props.InitialPrompt != "" || len(props.AdditionalPrompts) > 0) && controller.isChatHistoryInitialized {
		combined := cliutils.ProcessAndCombinePrompts(props.AdditionalPrompts, props.InitialPrompt)
		if combined != "" {
			go controller.HandleUserMessage(combined, nil)
		}
	}

	// 进程级排空管线：其它表面在空闲时排入的消息也由本状态机处理。
	controller.queuedPipeline = func(queued *stream.QueuedMessage) {
		controller.processQueuedMessage(queued.Message, queued.ImageMap)
	}
	services.TurnRunnerInstance.SetDefaultRunTurn(func(ctx context.Context, queued *stream.QueuedMessage) error {
		go RunOneTurn(ctx, queued, func(message string, imageMap map[string][]byte) {
			if controller.queuedPipeline != nil {
				controller.queuedPipeline(queued)
			}
		})
		return nil
	})

	// 其它表面的停止请求走同一条中断路径。
	controller.cleanups = append(controller.cleanups, RegisterStopRequestListener(func() func() {
		return controller.HandleInterrupt
	}))

	// 手机远程中继：读取 `tnt --remote` 写入的授权并把消息接进当前会话。
	if !props.IsRemoteMode {
		controller.cleanups = append(controller.cleanups, setupRemoteRelayHost(controller))
	}
	// 内置 ACP 控制端：默认随 TUI 启动，外部客户端可列出并操作当前会话。
	controller.cleanups = append(controller.cleanups, setupACPControl(controller))

	return controller
}

// SetRemoteHostState 更新远程托管与手机在线状态，并通知界面重绘。
func (c *ChatController) SetRemoteHostState(active, phoneConnected bool) {
	c.mu.Lock()
	changed := c.remoteHostActive != active || c.remotePhoneConnected != phoneConnected
	c.remoteHostActive = active
	c.remotePhoneConnected = phoneConnected
	c.mu.Unlock()
	if changed {
		c.notifyChange()
	}
}

// RemoteHostState 返回远程托管与手机在线状态。
func (c *ChatController) RemoteHostState() (bool, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.remoteHostActive, c.remotePhoneConnected
}

// RemoteStatusText 返回状态栏用的远程连接状态文案。
func (c *ChatController) RemoteStatusText() string {
	active, phoneConnected := c.RemoteHostState()
	return relayStatusText(active, phoneConnected)
}

// Close 清理订阅并中止在跑的控制器（组件卸载）。
func (c *ChatController) Close() {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	abort := c.abortController
	compaction := c.compactionAbortController
	cleanups := append([]func(){}, c.cleanups...)
	c.mu.Unlock()
	for _, cleanup := range cleanups {
		if cleanup != nil {
			cleanup()
		}
	}
	abort.Abort()
	compaction.Abort()
}

// setChatHistory 用更新函数更新服务里的唯一历史并同步本地视图。
func (c *ChatController) setChatHistory(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem) {
	svc := services.Services.ChatHistory
	current := svc.GetHistory()
	next := updater(current)
	svc.SetHistory(next)
	c.ChatHistory = svc.GetHistory()
}

func (c *ChatController) setChatHistoryValue(history []core.ChatHistoryItem) {
	c.setChatHistory(func([]core.ChatHistoryItem) []core.ChatHistoryItem { return history })
}

// setChatHistorySetter 适配 TS setChatHistory 类型供辅助函数使用。
func (c *ChatController) setChatHistorySetter() SetChatHistory {
	return func(updater func(prev []core.ChatHistoryItem) []core.ChatHistoryItem) {
		c.setChatHistory(updater)
	}
}

func (c *ChatController) updateAbortController(controller *InterruptController) {
	c.mu.Lock()
	c.abortController = controller
	c.mu.Unlock()
}

func (c *ChatController) updateCompactionAbortController(controller *InterruptController) {
	c.mu.Lock()
	c.compactionAbortController = controller
	c.compactionRunning = controller != nil
	c.mu.Unlock()
}

// ExecuteStreamingResponse 执行一轮流式响应，包含覆盖层、回合事件与收尾。
func (c *ChatController) ExecuteStreamingResponse(newHistory []core.ChatHistoryItem, currentCompactionIndex *int) {
	c.mu.Lock()
	previous := c.abortController
	c.mu.Unlock()
	if previous != nil && !previous.Aborted() {
		previous.Abort()
	}

	controller, _ := NewInterruptController()
	c.updateAbortController(controller)
	c.mu.Lock()
	if c.pendingInterrupt {
		c.pendingInterrupt = false
		controller.Abort()
	}
	c.mu.Unlock()

	c.IsWaitingForResponse = true
	c.TurnStatus = "running"
	c.notifyChange()
	c.mu.Lock()
	c.turnRunning = true
	c.mu.Unlock()
	corestream.BeginTurnUsage()
	userInput := ""
	c.mu.Lock()
	if c.lastUserMessage != nil {
		userInput = *c.lastUserMessage
	}
	c.mu.Unlock()
	protocol.LiveHubSingleton.PublishTurnStarted(userInput)
	now := time.Now().UnixMilli()
	c.ResponseStartTime = &now
	c.InputMode = false
	recordTurnCheckpoint(coreSession.GetCurrentSessionID(), newHistory)
	util.Logger.Debug("Starting chat response stream", map[string]any{"historyLength": len(newHistory)})

	var baseCallbacks *StreamCallbacksBundle
	defer func() {
		// Stop active time tracking。
		if c.ResponseStartTime != nil {
			ui.NotifyTurnComplete(ui.NotifyTurnOptions{
				Mode:      ui.NotifyModeFor(nil),
				ElapsedMs: time.Now().UnixMilli() - *c.ResponseStartTime,
				Text:      corei18n.T("notify.turnComplete", nil),
			})
		}
		telemetry.TelemetryServiceInstance.StopActiveTime()
		c.mu.Lock()
		assistantText := ""
		if c.lastAssistantText != nil {
			assistantText = *c.lastAssistantText
		}
		c.mu.Unlock()
		go hooks.FireStop(context.Background(), assistantText)
		go memory.ConsolidateMemoryAfterTurn(context.Background())

		if controller.Aborted() {
			accumulated := Accumulated{}
			if baseCallbacks != nil {
				accumulated = baseCallbacks.GetAccumulated()
			}
			plan := PlanInterruptedSettle(services.Services.ChatHistory.GetHistory(), accumulated, c.lastUserMessage)
			if plan.RollbackText != nil {
				c.setChatHistory(func(current []core.ChatHistoryItem) []core.ChatHistoryItem {
					return ApplyRollback(current)
				})
				if *plan.RollbackText != "" {
					ui.RequestComposerDraft(*plan.RollbackText)
				}
				c.WasInterrupted = false
			} else if plan.KeepPartial {
				c.WasInterrupted = true
				if c.Props.OnShowStatusMessage != nil {
					c.Props.OnShowStatusMessage(corei18n.T("interrupted.notice", nil))
				}
			}
		}
		c.mu.Lock()
		c.pendingInterrupt = false
		c.turnRunning = false
		c.mu.Unlock()

		c.updateAbortController(nil)
		c.IsWaitingForResponse = false
		c.TurnStatus = "idle"
		c.ResponseStartTime = nil
		c.InputMode = true
		c.StreamingText = nil
		c.StreamingReasoning = nil
		c.notifyChange()

		// 空输入框时的下一步预测提示（尽力而为）。
		c.mu.Lock()
		assistant := c.lastAssistantText
		user := ""
		if c.lastUserMessage != nil {
			user = *c.lastUserMessage
		}
		c.mu.Unlock()
		if assistant != nil && *assistant != "" {
			truncated := *assistant
			if len(truncated) > 2000 {
				truncated = truncated[:2000]
			}
			go cliSession.GeneratePromptSuggestion(context.Background(),
				fmt.Sprintf("User: %s\nAssistant: %s", user, truncated))
		}

		startDrain := func() {
			services.TurnRunnerInstance.StartDraining(context.Background(), func(turnCtx context.Context, queued *stream.QueuedMessage) error {
				go RunOneTurn(turnCtx, queued, func(message string, imageMap map[string][]byte) {
					c.processQueuedMessage(message, imageMap)
				})
				return nil
			})
		}

		if controller.Aborted() {
			remaining := stream.MessageQueueInstance.ClearMessages(stream.ClearOptions{PreserveScheduled: true})
			if remaining > 0 {
				startDrain()
			}
			return
		}
		startDrain()
	}()

	baseCallbacks = CreateStreamCallbacks(CreateStreamCallbacksOptions{
		SetChatHistory: c.setChatHistorySetter(),
		SetActivePermissionRequest: func(request *ActivePermissionRequest) {
			c.ActivePermissionRequest = request
			c.notifyChange()
		},
		LlmApi: c.Props.LLMAPI,
		Model:  c.Props.Model,
		OnAssistantText: func(text string) {
			c.mu.Lock()
			value := text
			c.lastAssistantText = &value
			c.mu.Unlock()
		},
		OnStreamingText: func(text *string) {
			c.mu.Lock()
			if text == nil && c.StreamingText != nil && *c.StreamingText != "" {
				// 保留最终文本覆盖层，直到历史里出现同内容的助手消息（避免闪屏）。
			} else {
				c.StreamingText = text
			}
			c.mu.Unlock()
			c.notifyChange()
		},
		OnStreamingReasoning: func(text *string) { c.StreamingReasoning = text; c.notifyChange() },
	})

	// 共享视图跟随终端渲染的同一条流；基础回调在前，界面不依赖 hub。
	streamCallbacks := baseCallbacks.StreamCallbacks()
	streamCallbacks.OnContent = func(content string) {
		baseCallbacks.OnContent(content)
		protocol.LiveHubSingleton.PublishContent(content)
	}
	streamCallbacks.OnReasoning = func(delta string) {
		baseCallbacks.OnReasoning(delta)
		protocol.LiveHubSingleton.PublishReasoning(delta)
	}
	streamCallbacks.OnToolStart = func(toolName string, toolArgs any, toolCallID string) {
		baseCallbacks.OnToolStart(toolName, toolArgs)
		protocol.LiveHubSingleton.PublishToolStarted(toolName, toolArgs, toolCallID)
	}
	streamCallbacks.OnToolResult = func(result, toolName string, status core.ToolStatus, toolCallID string, _ any) {
		baseCallbacks.OnToolResult(result, toolName, status)
		protocol.LiveHubSingleton.PublishToolFinished(toolName, status, result, toolCallID)
	}
	// 工具运行期间输入的消息在下一个轮边界投递，而不是等整轮结束。
	streamCallbacks.OnRoundBoundary = func(_ context.Context) (bool, error) {
		pending := stream.MessageQueueInstance.PeekNextMessage()
		if pending == nil {
			return false, nil
		}
		// 斜杠命令是回合级动作，留在队列给排空循环，不在工具批次里抢流。
		if strings.HasPrefix(strings.TrimLeft(pending.Message, " \t\n\r"), "/") {
			return false, nil
		}
		func() {
			defer func() { _ = recover() }()
			promptHook := hooks.FireUserPromptSubmit(context.Background(), pending.Message)
			if promptHook.Blocked {
				if c.Props.OnShowStatusMessage != nil {
					reason := promptHook.BlockReason
					if reason == "" {
						reason = corei18n.T("uiHooks.blockedByHook", nil)
					}
					c.Props.OnShowStatusMessage(reason)
				}
				return
			}
			notes := []string{}
			if promptHook.AdditionalContext != "" {
				notes = append(notes, promptHook.AdditionalContext)
			}
			if note := clisubagent.RuntimeContextNote(clisubagent.RuntimeContextNoteInput{Model: c.Props.Model}); note != "" {
				notes = append(notes, note)
			}
			if note, ok := agent.TakeExplorationNote(); ok && note != "" {
				notes = append(notes, note)
			}
			served := coreutils.ComposeServedPrompt(pending.Message, notes)
			item := FormatMessageWithFiles(FormatMessageWithFilesOptions{
				Message:  served,
				ImageMap: pending.ImageMap,
				UserText: &pending.Message,
			})
			// 按 id 出队：hook 或格式化期间别的消费者可能已取走它，重复追加会让用户消息出现两次。
			if stream.MessageQueueInstance.RemoveMessage(pending.ID) == nil {
				return
			}
			services.Services.ChatHistory.AddHistoryItem(item)
			c.setChatHistoryValue(services.Services.ChatHistory.GetHistory())
			c.mu.Lock()
			text := pending.Message
			c.lastUserMessage = &text
			c.mu.Unlock()
		}()
		if stream.MessageQueueInstance.PeekNextMessage() != pending {
			return true, nil
		}
		return false, nil
	}

	err := ExecuteStreaming(ExecuteStreamingOptions{
		ChatHistory:            newHistory,
		Model:                  c.Props.Model,
		LlmApi:                 c.Props.LLMAPI,
		Controller:             controller,
		StreamCallbacks:        streamCallbacks,
		CurrentCompactionIndex: currentCompactionIndex,
		MaxSteps:               c.Props.MaxSteps,
	})

	if err == nil {
		accumulated := baseCallbacks.GetAccumulated()
		protocol.LiveHubSingleton.PublishTurnCompleted(protocol.TurnCompletedOptions{
			Content: accumulated.Text,
			Usage:   turnUsageProjection(corestream.EndTurnUsage()),
		})
		c.setChatHistory(func(currentHistory []core.ChatHistoryItem) []core.ChatHistoryItem {
			updatedSession := c.CurrentSession
			updatedSession.History = currentHistory
			coreSession.UpdateSessionHistory(currentHistory)
			c.CurrentSession = updatedSession
			util.Logger.Debug("Session saved", nil)
			return currentHistory
		})
		return
	}

	// 被中断的轮次不是失败。把读者看到的部分答案与推理记录进转录（与参考 CLI 一致），
	// 让下一条消息接着它继续而不是整轮消失；故障另加错误提示。
	accumulated := baseCallbacks.GetAccumulated()
	if accumulated.Text != "" || accumulated.Reasoning != "" {
		services.Services.ChatHistory.AddAssistantMessage(accumulated.Text, nil, nil, accumulated.Reasoning)
	}
	if controller.Aborted() {
		protocol.LiveHubSingleton.PublishTurnCompleted(protocol.TurnCompletedOptions{
			Interrupted: true,
			Usage:       turnUsageProjection(corestream.EndTurnUsage()),
		})
		c.WasInterrupted = true
		return
	}
	errorMessage := corei18n.T("chatCli.errorPrefix", map[string]any{"message": coreutils.FormatError(err)})
	c.TurnStatus = "error"
	protocol.LiveHubSingleton.PublishTurnFailed(errorMessage)
	corestream.EndTurnUsage()
	c.setChatHistory(appendSystemItem(errorMessage))
}

func turnUsageProjection(snapshot *corestream.TurnUsageSnapshot) *protocol.TurnUsageProjection {
	if snapshot == nil {
		return nil
	}
	return &protocol.TurnUsageProjection{
		InputTokens:     snapshot.InputTokens,
		OutputTokens:    snapshot.OutputTokens,
		CacheReadTokens: snapshot.CacheReadTokens,
		Cost:            snapshot.Cost,
		Rounds:          snapshot.Rounds,
	}
}

// HandleSlashCommandProcessing 处理斜杠命令；返回继续作为输入的文本（nil 表示已处理）。
func (c *ChatController) handleSlashCommandProcessing(message string) *string {
	if c.Props.Assistant == nil {
		return &message
	}
	commandResult := commands.HandleSlashCommands(message, c.Props.Assistant)
	if commandResult == nil {
		return &message
	}
	if commandResult.Compact {
		// 压缩会改写正在运行的轮次读取的历史；轮次中途触发时退回队列在边界执行。
		c.mu.Lock()
		running := c.turnRunning
		c.mu.Unlock()
		if running {
			stream.MessageQueueInstance.EnqueueMessage(message, nil, nil)
			return nil
		}
		HandleCompactCommand(HandleCompactCommandOptions{
			ChatHistory:    c.ChatHistory,
			Model:          c.Props.Model,
			LlmApi:         c.Props.LLMAPI,
			SetChatHistory: c.setChatHistorySetter(),
			SetCompactionIndex: func(index *int) {
				c.CompactionIndex = index
			},
			CurrentSession: c.CurrentSession,
			SetCurrentSession: func(updated core.Session) {
				c.CurrentSession = updated
			},
			SetIsCompacting: func(value bool) { c.IsCompacting = value },
			SetCompactionStartTime: func(value *int64) {
				c.CompactionStartTime = value
			},
			SetCompactionAbortController: c.updateCompactionAbortController,
		})
		return nil
	}

	newInput := ProcessSlashCommandResult(ProcessSlashCommandResultOptions{
		Result:                  *commandResult,
		ChatHistory:             c.ChatHistory,
		SetChatHistory:          c.setChatHistorySetter(),
		OnShowModelSelector:     c.Props.OnShowModelSelector,
		OnShowThinkingSelector:  c.Props.OnShowThinkingSelector,
		OnShowUpdateSelector:    c.Props.OnShowUpdateSelector,
		OnShowThemeSelector:     c.Props.OnShowThemeSelector,
		OnShowLanguageSelector:  c.Props.OnShowLanguageSelector,
		OnShowConfigSelector:    c.Props.OnShowConfigSelector,
		OnShowMCPSelector:       c.Props.OnShowMCPSelector,
		OnShowMcpMarketplace:    c.Props.OnShowMcpMarketplace,
		OnShowPluginsBrowser:    c.Props.OnShowPluginsBrowser,
		OnShowUsageScreen:       c.Props.OnShowUsageScreen,
		OnShowSkillsBrowser:     c.Props.OnShowSkillsBrowser,
		OnShowSessionSelector:   c.Props.OnShowSessionSelector,
		OnShowSubagentsSelector: c.Props.OnShowSubagentsSelector,
		OnShowTreeSelector:      c.Props.OnShowTreeSelector,
		OnShowTeamTasksSelector: c.Props.OnShowTeamTasksSelector,
		OnLoadSession:           c.Props.OnLoadSession,
		OnShowJobsSelector:      c.Props.OnShowJobsSelector,
		OnShowTaskBoard:         c.Props.OnShowTaskBoard,
		OnShowExportSelector:    c.Props.OnShowExportSelector,
		OnShowReport:            c.Props.OnShowReport,
		OnClear:                 c.Props.OnClear,
	})

	// prompt 命令继续开启一轮；轮次中途会与正在跑的流竞争，同样退回队列边界。
	if newInput != nil && *newInput != "" {
		c.mu.Lock()
		running := c.turnRunning
		c.mu.Unlock()
		if running {
			stream.MessageQueueInstance.EnqueueMessage(message, nil, nil)
			return nil
		}
		return newInput
	}
	return nil
}

// convertMessageContentToString 把消息内容转成字符串（图片/附件以占位文本表示）。
func convertMessageContentToString(content any) string {
	if text, ok := content.(string); ok {
		return text
	}
	var builder strings.Builder
	switch parts := content.(type) {
	case []core.MessagePart:
		for _, part := range parts {
			switch part.Type {
			case "text":
				builder.WriteString(part.Text)
			case "imageUrl":
				builder.WriteString("[Image]")
			case "attachment":
				if part.Attachment != nil {
					builder.WriteString(formatAttachmentPlaceholder(part.Attachment))
				}
			}
		}
	case []any:
		for _, raw := range parts {
			part, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			partType, _ := part["type"].(string)
			switch partType {
			case "text":
				if text, ok := part["text"].(string); ok {
					builder.WriteString(text)
				}
			case "imageUrl":
				builder.WriteString("[Image]")
			case "attachment":
				if attachment, ok := part["attachment"].(map[string]any); ok {
					kind, _ := attachment["kind"].(string)
					name, _ := attachment["name"].(string)
					if kind == "image" {
						if name != "" {
							builder.WriteString("[Image: " + name + "]")
						} else {
							builder.WriteString("[Image]")
						}
					} else if name != "" {
						builder.WriteString("[File: " + name + "]")
					} else {
						builder.WriteString("[File]")
					}
				}
			}
		}
	}
	return builder.String()
}

func formatAttachmentPlaceholder(attachment *core.AttachmentRef) string {
	if attachment.Kind == "image" {
		if attachment.Name != "" {
			return "[Image: " + attachment.Name + "]"
		}
		return "[Image]"
	}
	if attachment.Name != "" {
		return "[File: " + attachment.Name + "]"
	}
	return "[File]"
}

// refuseUnanswerableTurn 委派转录与缺模型两种情况用系统提示拒绝新轮次。
func (c *ChatController) refuseUnanswerableTurn() bool {
	if c.Props.IsReadOnlySession {
		c.setChatHistory(appendSystemItem(corei18n.T("subagent.readOnly", nil)))
		return true
	}
	if c.Props.Model == nil || c.Props.LLMAPI == nil {
		c.setChatHistory(appendSystemItem(corei18n.T("chat.noModelConfigured", nil)))
		return true
	}
	return false
}

// clearQueueOnInterrupt 停止时清空排队的用户消息；定时任务的条目保留并继续排空。
func (c *ChatController) clearQueueOnInterrupt() {
	remaining := stream.MessageQueueInstance.ClearMessages(stream.ClearOptions{PreserveScheduled: true})
	if remaining > 0 {
		services.TurnRunnerInstance.StartDraining(context.Background(), func(turnCtx context.Context, queued *stream.QueuedMessage) error {
			go RunOneTurn(turnCtx, queued, func(message string, imageMap map[string][]byte) {
				c.processQueuedMessage(message, imageMap)
			})
			return nil
		})
	}
}

func removeQueuedMessage(list []*stream.QueuedMessage, target *stream.QueuedMessage) []*stream.QueuedMessage {
	filtered := make([]*stream.QueuedMessage, 0, len(list))
	for _, item := range list {
		if item != target {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

// ProcessMessage 处理一条用户/排队消息的完整流水线。
func (c *ChatController) ProcessMessage(message string, imageMap map[string][]byte, isQueuedMessage bool, baseHistory []core.ChatHistoryItem) {
	// 空提示永不成为一轮。
	if strings.TrimSpace(message) == "" {
		return
	}
	// 接受的提交结束被中断状态。
	c.WasInterrupted = false
	currentHistory := c.ChatHistory
	if baseHistory != nil {
		currentHistory = baseHistory
	}

	handled := HandleSpecialCommands(HandleSpecialCommandsOptions{
		Message:             message,
		IsRemoteMode:        c.Props.IsRemoteMode,
		RemoteURL:           c.Props.RemoteURL,
		RemoteToken:         c.Props.RemoteToken,
		Exit:                func() { coreutils.GracefulExit(0) },
		OnShowDiff:          c.Props.OnShowDiff,
		OnShowStatusMessage: c.Props.OnShowStatusMessage,
	})
	if handled {
		return
	}

	bashProcessed := HandleBashModeProcessing(message, &ShellModeCallbacks{
		OnToolPermissionRequest: func(toolName string, toolArgs any, requestID string, preview []core.PermissionPreview, _ *corestream.ToolPermissionRequestDetails) {
			c.ActivePermissionRequest = &ActivePermissionRequest{
				ToolName:             toolName,
				ToolArgs:             toolArgs,
				RequestID:            requestID,
				ToolCallPreview:      preview,
				HasDynamicEvaluation: toolHasDynamicEvaluation(toolName),
			}
			c.notifyChange()
		},
	})
	if bashProcessed == nil {
		return
	}
	message = *bashProcessed

	// 斜杠命令必须在远程消息处理之前。
	processed := c.handleSlashCommandProcessing(message)
	if processed == nil {
		return
	}
	message = *processed

	if c.refuseUnanswerableTurn() {
		return
	}

	// 在 hook 之前注册轮次控制器，让长 UserPromptSubmit hook 期间的 Esc 能中止它。
	promptHookController, promptCtx := NewInterruptController()
	c.updateAbortController(promptHookController)
	c.mu.Lock()
	if c.pendingInterrupt {
		c.pendingInterrupt = false
		promptHookController.Abort()
	}
	c.mu.Unlock()
	promptHook := hooks.FireUserPromptSubmit(promptCtx, message)
	if promptHookController.Aborted() {
		ui.RequestComposerDraft(message)
		return
	}
	if promptHook.Blocked {
		if c.Props.OnShowStatusMessage != nil {
			reason := promptHook.BlockReason
			if reason == "" {
				reason = corei18n.T("uiHooks.blockedByHook", nil)
			}
			c.Props.OnShowStatusMessage(reason)
		}
		return
	}

	// 会话提示在前，用户输入最后；未组装文本留给转录展示。
	userText := message
	// 输入框里引用的 skill:/plugin: 在用户消息之后追加独立引用块（只含名称、描述与路径）。
	message = cliutils.AppendReferenceBlock(message)
	notes := []string{}
	if note := hooks.TakeSessionStartContext(); note != "" {
		notes = append(notes, note)
	}
	if promptHook.AdditionalContext != "" {
		notes = append(notes, promptHook.AdditionalContext)
	}
	if note, ok := agent.DescribeChangedFiles(); ok && note != "" {
		notes = append(notes, note)
	}
	if c.Props.Model != nil {
		modelUtils := modelConfigToUtilsModel(c.Props.Model)
		if note := compaction.DescribeContextBudget(currentHistory, modelUtils); note != nil && *note != "" {
			notes = append(notes, *note)
		}
	}
	if note := clisubagent.RuntimeContextNote(clisubagent.RuntimeContextNoteInput{Model: c.Props.Model}); note != "" {
		notes = append(notes, note)
	}
	if note, ok := agent.TakeExplorationNote(); ok && note != "" {
		notes = append(notes, note)
	}
	message = coreutils.ComposeServedPrompt(message, notes)

	TrackUserMessage(message, c.Props.Model)

	// 远程模式把消息发给服务端而非本地处理。
	if c.Props.IsRemoteMode && c.Props.RemoteURL != "" {
		HandleRemoteMessage(HandleRemoteMessageOptions{
			RemoteURL:      c.Props.RemoteURL,
			MessageContent: convertMessageContentToString(message),
			Token:          c.Props.RemoteToken,
		})
		return
	}

	if isQueuedMessage {
		formattedQueued := FormatMessageWithFiles(FormatMessageWithFilesOptions{
			Message:  message,
			ImageMap: imageMap,
			UserText: &userText,
		})

		compactionController, _ := NewInterruptController()
		c.updateCompactionAbortController(compactionController)
		c.IsCompacting = true
		now := time.Now().UnixMilli()
		c.CompactionStartTime = &now
		c.notifyChange()

		queuedForDisplay := &stream.QueuedMessage{
			ID:        fmt.Sprintf("processing-%d", time.Now().UnixMilli()),
			Message:   userText,
			ImageMap:  imageMap,
			Timestamp: time.Now().UnixMilli(),
		}
		c.QueuedMessages = append(c.QueuedMessages, queuedForDisplay)

		result := HandleAutoCompaction(HandleAutoCompactionOptions{
			ChatHistory:        currentHistory,
			Model:              c.Props.Model,
			LlmApi:             c.Props.LLMAPI,
			CompactionIndex:    c.CompactionIndex,
			SetChatHistory:     c.setChatHistorySetter(),
			SetCompactionIndex: func(index *int) { c.CompactionIndex = index },
			AbortController:    compactionController,
		})
		currentChatHistory := result.CurrentChatHistory
		currentCompactionIndex := result.CurrentCompactionIndex
		c.IsCompacting = false
		c.CompactionStartTime = nil
		c.notifyChange()
		c.updateCompactionAbortController(nil)

		if compactionController.Aborted() {
			c.clearQueueOnInterrupt()
			return
		}
		c.mu.Lock()
		if c.pendingInterrupt {
			c.pendingInterrupt = false
			c.mu.Unlock()
			c.clearQueueOnInterrupt()
			c.QueuedMessages = removeQueuedMessage(c.QueuedMessages, queuedForDisplay)
			if userText != "" {
				ui.RequestComposerDraft(userText)
			}
			return
		}
		c.mu.Unlock()

		newHistory := append(append([]core.ChatHistoryItem{}, currentChatHistory...), formattedQueued)
		c.setChatHistoryValue(newHistory)
		c.titleSessionFromUserMessage(userText)
		c.QueuedMessages = removeQueuedMessage(c.QueuedMessages, queuedForDisplay)
		c.ExecuteStreamingResponse(newHistory, currentCompactionIndex)
		return
	}

	// 格式化带附件与图片的消息。
	util.Logger.Debug("Processing message with images", map[string]any{
		"hasImages":  len(imageMap) > 0,
		"imageCount": len(imageMap),
	})
	newUserMessage := FormatMessageWithFiles(FormatMessageWithFilesOptions{
		Message:       message,
		AttachedFiles: c.AttachedFiles,
		ImageMap:      imageMap,
		UserText:      &userText,
	})
	util.Logger.Debug("Message formatted successfully", nil)

	if len(c.AttachedFiles) > 0 {
		c.AttachedFiles = []AttachedFile{}
	}

	compactionController, _ := NewInterruptController()
	c.updateCompactionAbortController(compactionController)
	c.IsCompacting = true
	now := time.Now().UnixMilli()
	c.CompactionStartTime = &now
	c.notifyChange()

	compactionQueuedMessage := &stream.QueuedMessage{
		ID:        fmt.Sprintf("compacting-%d", time.Now().UnixMilli()),
		Message:   userText,
		ImageMap:  imageMap,
		Timestamp: time.Now().UnixMilli(),
	}
	c.QueuedMessages = append(c.QueuedMessages, compactionQueuedMessage)

	result := HandleAutoCompaction(HandleAutoCompactionOptions{
		ChatHistory:        currentHistory,
		Model:              c.Props.Model,
		LlmApi:             c.Props.LLMAPI,
		CompactionIndex:    c.CompactionIndex,
		SetChatHistory:     c.setChatHistorySetter(),
		SetCompactionIndex: func(index *int) { c.CompactionIndex = index },
		AbortController:    compactionController,
	})
	currentChatHistory := result.CurrentChatHistory
	currentCompactionIndex := result.CurrentCompactionIndex
	c.IsCompacting = false
	c.CompactionStartTime = nil
	c.notifyChange()
	c.updateCompactionAbortController(nil)

	if compactionController.Aborted() {
		c.clearQueueOnInterrupt()
		return
	}
	c.mu.Lock()
	if c.pendingInterrupt {
		c.pendingInterrupt = false
		c.mu.Unlock()
		c.clearQueueOnInterrupt()
		c.QueuedMessages = removeQueuedMessage(c.QueuedMessages, compactionQueuedMessage)
		if userText != "" {
			ui.RequestComposerDraft(userText)
		}
		return
	}
	c.mu.Unlock()

	newHistory := append(append([]core.ChatHistoryItem{}, currentChatHistory...), newUserMessage)
	c.setChatHistoryValue(newHistory)
	c.titleSessionFromUserMessage(userText)
	c.QueuedMessages = removeQueuedMessage(c.QueuedMessages, compactionQueuedMessage)
	c.ExecuteStreamingResponse(newHistory, currentCompactionIndex)
}

// RefreshHistoryFromService 同步服务里的历史，并在助手消息已覆盖流式内容时收起覆盖层。
func (c *ChatController) RefreshHistoryFromService() {
	svc := services.Services.ChatHistory
	if svc == nil {
		return
	}
	history := svc.GetHistory()
	c.mu.Lock()
	c.ChatHistory = history
	if c.StreamingText != nil && streamingTextSettled(history, *c.StreamingText) {
		c.StreamingText = nil
	}
	c.mu.Unlock()
}

func streamingTextSettled(history []core.ChatHistoryItem, text string) bool {
	if strings.TrimSpace(text) == "" {
		return true
	}
	for index := len(history) - 1; index >= 0; index-- {
		item := history[index]
		if item.Hidden {
			continue
		}
		if item.Message.Role == "assistant" {
			return strings.TrimSpace(messageContentString(item.Message.Content)) == strings.TrimSpace(text)
		}
		if item.Message.Role == "user" {
			break
		}
	}
	return false
}

// titleSessionFromUserMessage 在首条用户消息发出时立即命名会话。
func (c *ChatController) titleSessionFromUserMessage(userText string) {
	if title := cliSession.TitleSessionFromUserMessage(userText); title != nil && *title != "" {
		c.notifyChange()
	}
}

func (c *ChatController) processQueuedMessage(message string, imageMap map[string][]byte) {
	c.mu.Lock()
	c.processing = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.processing = false
		c.mu.Unlock()
	}()
	c.ProcessMessage(message, imageMap, true, nil)
}

// HandleUserMessage 处理用户提交的消息。
func (c *ChatController) HandleUserMessage(message string, imageMap map[string][]byte) {
	c.mu.Lock()
	value := message
	c.lastUserMessage = &value
	c.processing = true
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.processing = false
		c.mu.Unlock()
	}()
	c.ProcessMessage(message, imageMap, false, nil)
}

// HandleInterrupt 处理 Esc / 停止请求。
func (c *ChatController) HandleInterrupt() {
	if c.Props.IsRemoteMode && c.Props.RemoteURL != "" {
		go HandleRemotePause(c.Props.RemoteURL, c.Props.RemoteToken)
		return
	}

	// 后台压缩摘要不能在停止之后继续花钱、稍后换掉历史。
	func() {
		defer func() { _ = recover() }()
		corestream.CancelAsyncCompaction(context.Background())
	}()
	// 后台子代理运行属于会话而非轮次：显式停止要结束它们。
	func() {
		defer func() { _ = recover() }()
		coresubagent.StopAllBackgroundSubagents(coreSession.GetCurrentSessionID())
	}()

	c.mu.Lock()
	compactionController := c.compactionAbortController
	turnController := c.abortController
	turnRunning := c.turnRunning || c.processing
	compactionRunning := c.compactionRunning || c.IsCompacting
	c.mu.Unlock()

	ApplyInterrupt(InterruptInput{
		CompactionController: compactionController,
		TurnController:       turnController,
		TurnRunning:          turnRunning,
		CompactionRunning:    compactionRunning,
	}, InterruptEffects{
		ClearQueue: c.clearQueueOnInterrupt,
		RejectPendingPermission: func() {
			if c.ActivePermissionRequest != nil {
				permissions.DefaultInteractionBroker.Reject(c.ActivePermissionRequest.RequestID)
				c.ActivePermissionRequest = nil
			}
		},
		RecordPendingIntent: func() {
			c.mu.Lock()
			c.pendingInterrupt = true
			c.mu.Unlock()
		},
	})
}

// HandleFileAttached 记录附带的文件。
func (c *ChatController) HandleFileAttached(filePath, content string) {
	c.AttachedFiles = append(c.AttachedFiles, AttachedFile{Path: filePath, Content: content})
}

// ResetChatHistory 重置聊天历史并清空排队消息。
func (c *ChatController) ResetChatHistory() {
	newHistory := InitChatHistory(false, c.initialRules)
	c.setChatHistoryValue(newHistory)
	stream.MessageQueueInstance.ClearMessages()
}

// HandleEditMessage 回滚到某条消息并重新提交编辑后的内容。
func (c *ChatController) HandleEditMessage(messageIndex int, newContent string) {
	util.Logger.Debug("handleEditMessage called", map[string]any{
		"messageIndex":         messageIndex,
		"currentHistoryLength": len(c.ChatHistory),
	})

	if messageIndex < 0 {
		messageIndex = 0
	}
	if messageIndex > len(c.ChatHistory) {
		messageIndex = len(c.ChatHistory)
	}
	rewindedHistory := append([]core.ChatHistoryItem{}, c.ChatHistory[:messageIndex]...)
	util.Logger.Debug("Rewinding history for edit", map[string]any{
		"from": len(c.ChatHistory),
		"to":   len(rewindedHistory),
	})

	stream.MessageQueueInstance.ClearMessages()

	// 各节前缀事实是相对被回滚的窗口测得的，一并丢弃。
	if key := cache.CurrentPromptCacheKey(); key != nil {
		corestream.ClearSeriesSectionBaselines(*key, "")
	}

	c.AttachedFiles = []AttachedFile{}

	// 把工作树放回对话即将继续的位置：被编辑消息之后首次改动的文件从检查点恢复。
	func() {
		defer func() {
			if recovered := recover(); recovered != nil {
				util.Logger.Warn("Could not restore file checkpoints for rewind", map[string]any{"error": recovered})
			}
		}()
		coreSession.RestoreFilesAfterMessage(context.Background(), coreSession.GetCurrentSessionID(), messageIndex, c.ChatHistory)
	}()

	coreSession.UpdateSessionHistory(rewindedHistory)

	if c.Props.OnRefreshStatic != nil {
		c.Props.OnRefreshStatic()
	}

	c.ProcessMessage(newContent, nil, false, rewindedHistory)
}

// appendSystemLine 在转录里追加一条仅屏幕可见的系统提示（不写会话历史）。
func (c *ChatController) appendSystemLine(content string) {
	c.setChatHistory(appendSystemItem(content))
}

// HandleSessionSelect 切换当前会话（对应 TS handleSessionSelect 的加载部分）。
func (c *ChatController) HandleSessionSelect(sessionID string) {
	loaded := coreSession.SelectSession(sessionID)
	if loaded == nil {
		util.Logger.Error("Session " + sessionID + " could not be loaded.")
		return
	}
	c.setChatHistoryValue(loaded.History)
	c.CurrentSession = *loaded
}

// HandleTreeEntry 把对话移动到会话树的另一个条目。
func (c *ChatController) HandleTreeEntry(targetID string, mode string) {
	c.mu.Lock()
	running := c.turnRunning
	c.mu.Unlock()
	if running {
		c.appendSystemLine(corei18n.T("tree.busy", nil))
		return
	}
	options := cliSession.MoveToTreeEntryOptions{TargetID: targetID, Mode: mode}
	if c.Props.Model != nil && c.Props.LLMAPI != nil {
		model := *c.Props.Model
		llmAPI := c.Props.LLMAPI
		options.CarryBranch = func(items []core.ChatHistoryItem) (core.ChatHistoryItem, error) {
			return compaction.CarryBranchSummary(compaction.BranchSummaryRequest{
				Items:     items,
				Model:     modelConfigToUtilsModel(&model),
				LlmApi:    llmAPI,
				Summarize: corestream.SummarizeWithEngine,
			})
		}
	}
	result, err := cliSession.MoveToTreeEntry(options)
	if err != nil {
		util.Logger.Warn("Moving in the session tree failed", map[string]any{"error": err, "mode": mode})
		c.appendSystemLine(corei18n.T("tree.moveFailed", map[string]any{"error": coreutils.FormatError(err)}))
		return
	}
	stream.MessageQueueInstance.ClearMessages()
	if key := cache.CurrentPromptCacheKey(); key != nil {
		corestream.ClearSeriesSectionBaselines(*key, "")
	}
	c.setChatHistoryValue(result.History)
	c.CompactionIndex = corecompaction.FindCompactionIndex(result.History)
	if mode == "derive" {
		c.appendSystemLine(corei18n.T("tree.derived", nil))
	} else if result.HasSummaryError || result.SummaryError != "" {
		c.appendSystemLine(corei18n.T("tree.summaryMissing", map[string]any{"error": result.SummaryError}))
	} else if result.Summarized > 0 {
		c.appendSystemLine(corei18n.T("tree.switched", map[string]any{"count": result.Summarized}))
	} else {
		c.appendSystemLine(corei18n.T("tree.switchedBare", nil))
	}
	if c.Props.OnRefreshStatic != nil {
		c.Props.OnRefreshStatic()
	}
}

// HandleToolPermissionResponse 回答工具权限请求。
func (c *ChatController) HandleToolPermissionResponse(requestID string, approved bool, createPolicy, stopStream, forSession *bool) {
	c.ActivePermissionRequest = nil
	c.notifyChange()

	if c.Props.IsRemoteMode && c.Props.RemoteURL != "" {
		go HandleRemotePermissionResponse(HandleRemotePermissionOptions{
			RemoteURL: c.Props.RemoteURL,
			RequestID: requestID,
			Approved:  approved,
			Token:     c.Props.RemoteToken,
		})
		return
	}

	if approved {
		decision := corepermissions.PermissionDecisionOnce
		if createPolicy != nil && *createPolicy {
			decision = corepermissions.PermissionDecisionAlways
		} else if forSession != nil && *forSession {
			decision = corepermissions.PermissionDecisionSession
		}
		permissions.DefaultInteractionBroker.Answer(requestID, decision)
		return
	}
	stop := stopStream != nil && *stopStream
	if stop {
		permissions.DefaultInteractionBroker.Answer(requestID, corepermissions.PermissionDecisionDenyStop)
		c.mu.Lock()
		controller := c.abortController
		c.mu.Unlock()
		if controller != nil {
			controller.Abort()
			c.setChatHistory(appendSystemItem(corei18n.T("uiHooks.toolCanceled", nil)))
		}
	} else {
		permissions.DefaultInteractionBroker.Answer(requestID, corepermissions.PermissionDecisionDeny)
	}
}

// HandleQuizAnswer 回答问答请求。
func (c *ChatController) HandleQuizAnswer(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer) {
	c.ActiveQuizQuestion = nil
	c.notifyChange()
	permissions.DefaultInteractionBroker.AnswerQuestion(requestID, answer, isCustomAnswer, answers)
}

// HandleCommandInputAnswer 回答等待标准输入的命令。
func (c *ChatController) HandleCommandInputAnswer(requestID, value string) {
	c.ActiveCommandInput = nil
	c.notifyChange()
	services.Services.CommandInput.AnswerInput(requestID, value)
}

// HandleCommandInputCancel 取消等待标准输入的命令。
func (c *ChatController) HandleCommandInputCancel(requestID string) {
	c.ActiveCommandInput = nil
	c.notifyChange()
	services.Services.CommandInput.CancelInput(requestID, "cancelled")
}

// 确保 encoding/json 与 util 在诊断日志里可用。
var _ = json.Marshal
var _ = util.SessionLog
