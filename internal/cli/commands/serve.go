// `tnt serve`：把一次对话托管成 HTTP 服务（/state、/message、/permission、
// /pause、/diff、/events、/exit），接受消息队列、工具权限应答与空闲超时退出。
//
// 来源：extensions/cli/src/commands/serve.ts
package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
	cliautonomous "github.com/linanwanttodo/TNT/internal/cli/autonomous"
	cliconfig "github.com/linanwanttodo/TNT/internal/cli/config"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/cli/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	corecommands "github.com/linanwanttodo/TNT/internal/core/commands"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// ServeOptions 是 serve 命令的选项（flag 名与 TS 的 commander 选项一致）。
type ServeOptions struct {
	corecommands.ExtendedCommandOptions
	Timeout string
	Port    string
	// Host 是绑定接口；默认 loopback。
	Host string
	// Token 是每个请求必须携带的令牌；非 loopback 绑定时强制要求。
	Token string
	// ID 是远程同步使用的存储标识。
	ID string
	// MaxSteps 是每轮允许的模型轮数。
	MaxSteps *int
}

// serveChatHistoryAdapter 把真实 ChatHistoryService 适配成 serve.helpers 的错误返回端口。
type serveChatHistoryAdapter struct {
	service *coreservices.ChatHistoryService
}

func (a serveChatHistoryAdapter) GetHistory() ([]core.ChatHistoryItem, error) {
	return a.service.GetHistory(), nil
}

func (a serveChatHistoryAdapter) SetHistory(history []core.ChatHistoryItem) error {
	a.service.SetHistory(history)
	return nil
}

func (a serveChatHistoryAdapter) AddSystemMessage(message string) error {
	a.service.AddSystemMessage(message)
	return nil
}

func (a serveChatHistoryAdapter) AddAssistantMessage(message string) error {
	a.service.AddAssistantMessage(message, nil, nil, "")
	return nil
}

func serveAddAssistantMessage(state *ServerState, reason string) {
	if svc := services.Services.ChatHistory; svc != nil {
		svc.AddAssistantMessage(reason, nil, nil, "")
		return
	}
	state.Session.History = append(state.Session.History, core.ChatHistoryItem{
		Message:      core.ChatMessage{Role: "assistant", Content: reason},
		ContextItems: []core.ContextItemWithID{},
	})
}

// recordBlockedServedPrompt 记录被 UserPromptSubmit hook 拒绝的提示，作为助手轮次回应等待中的客户端。
func recordBlockedServedPrompt(state *ServerState, reason string) {
	coreutil.SessionLog.Info("Served prompt blocked by a UserPromptSubmit hook")
	serveAddAssistantMessage(state, reason)
}

func findReportFailureTool() *tools.Tool {
	for _, tool := range tools.AllBuiltInTools() {
		if tool != nil && tool.Name == "ReportFailure" {
			return tool
		}
	}
	return nil
}

func updateAgentMetadataSafely(history []core.ChatHistoryItem, isComplete bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			coreutil.SessionLog.Debug("Failed to update metadata (non-critical)", map[string]any{"error": fmt.Sprint(recovered)})
		}
	}()
	coreutils.UpdateAgentMetadata(history, isComplete)
}

// handleServedTurnError 结算失败的 served 轮次：中止则清理半条助手消息，否则记错误并上报失败。
func handleServedTurnError(state *ServerState, err error) {
	if coreutil.IsAbortError(err) {
		coreutil.SessionLog.Debug("Response interrupted")
		state.Session.History = RemovePartialAssistantMessage(state.Session.History)
		return
	}
	errorMessage := "Error: " + coreutils.FormatError(err)
	coreutil.SessionLog.Error(errorMessage, err)
	serveAddAssistantMessage(state, errorMessage)
	if tool := findReportFailureTool(); tool != nil && tool.Run != nil {
		if _, reportErr := tool.Run(map[string]any{"errorMessage": coreutils.FormatError(err)}, &tools.ToolRunContext{}); reportErr != nil {
			coreutil.SessionLog.Error("Failed to report agent failure: "+coreutils.FormatError(reportErr), reportErr)
		}
	}
}

func serveSchemasModel(model *coreconfig.ModelConfig) *schemas.ModelConfig {
	if model == nil {
		return nil
	}
	out := &schemas.ModelConfig{
		Name:     model.Name,
		Model:    model.Model,
		Provider: model.Provider,
	}
	if model.ContextLength != nil {
		value := float64(*model.ContextLength)
		out.ContextLength = &value
	}
	if model.MaxTokens != nil {
		value := float64(*model.MaxTokens)
		out.MaxTokens = &value
	}
	if model.DefaultCompletionOptions != nil {
		opts := &schemas.CompletionOptions{}
		if model.DefaultCompletionOptions.ContextLength != nil {
			value := float64(*model.DefaultCompletionOptions.ContextLength)
			opts.ContextLength = &value
		}
		if model.DefaultCompletionOptions.MaxTokens != nil {
			value := float64(*model.DefaultCompletionOptions.MaxTokens)
			opts.MaxTokens = &value
		}
		out.DefaultCompletionOptions = opts
	}
	return out
}

func serveParseInt(value string) int {
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0
	}
	return parsed
}

// serveProcessMessages 顺序处理队列中的消息；每条消息开始前先跑 prompt hook。
func serveProcessMessages(state *ServerState, llmAPI apis.BaseLlmApi, options ServeOptions) {
	processedMessage := false
	for state.ServerRunning {
		queuedMessage := stream.MessageQueueInstance.GetNextMessage()
		if queuedMessage == nil {
			break
		}
		userMessage := queuedMessage.Message
		state.IsProcessing = true
		state.LastActivity = time.Now().UnixMilli()
		processedMessage = true

		turnCtx, cancel := context.WithCancel(context.Background())
		state.CurrentAbortController = cancel
		prepared := PrepareServedPrompt(turnCtx, userMessage, state.Model)
		if turnCtx.Err() != nil {
			cancel()
			state.IsProcessing = false
			continue
		}
		if prepared.Blocked {
			reason := prepared.BlockReason
			if reason == "" {
				reason = "blocked by UserPromptSubmit hook"
			}
			recordBlockedServedPrompt(state, reason)
			cancel()
			state.IsProcessing = false
			continue
		}

		// `@path` 在 served prompt 里与 TUI 含义相同。
		mentions := agent.ExpandMentions(turnCtx, prepared.Text, "", nil)
		servedContent := agent.ContentWithAttachments(prepared.Text, mentions.Attachments)
		if svc := services.Services.ChatHistory; svc != nil {
			svc.AddUserMessage(servedContent, mentions.ContextItems)
		} else {
			state.Session.History = append(state.Session.History, core.ChatHistoryItem{
				Message:      core.ChatMessage{Role: "user", Content: servedContent},
				ContextItems: mentions.ContextItems,
			})
		}

		var turnBudget *loop.TurnBudgetLimits
		if options.MaxSteps != nil {
			turnBudget = &loop.TurnBudgetLimits{MaxSteps: options.MaxSteps}
		}
		response := StreamServeResponse(turnCtx, state, llmAPI, turnBudget)
		TitleServeSessionIfUntitled(&state.Session, response, llmAPI, state.Model)
		FinishServedTurn(response)
		state.LastActivity = time.Now().UnixMilli()

		history := state.Session.History
		if svc := services.Services.ChatHistory; svc != nil {
			history = svc.GetHistory()
		}
		updateAgentMetadataSafely(history, CheckAgentComplete(history))
		cancel()
		state.CurrentAbortController = nil
		state.IsProcessing = false
	}

	if processedMessage && state.ServerRunning && stream.MessageQueueInstance.GetQueueLength() == 0 {
		services.Services.StorageSync.MarkAgentStatusUnread()
	}
}

// Serve 启动 HTTP 服务并阻塞到服务停止。
func Serve(prompt string, options ServeOptions) error {
	actualPrompt := prompt
	if actualPrompt == "" {
		if stdinInput, ok := utils.ReadStdinSync(); ok && stdinInput != "" {
			actualPrompt = stdinInput
		}
	}
	timeoutSeconds := serveParseInt(options.Timeout)
	if options.Timeout == "" {
		timeoutSeconds = 300
	}
	idleTimeoutMs := int64(0)
	if timeoutSeconds > 0 {
		idleTimeoutMs = int64(timeoutSeconds) * 1000
	}
	port := serveParseInt(options.Port)
	if options.Port == "" {
		port = 8000
	}

	serveHost := strings.TrimSpace(options.Host)
	if serveHost == "" {
		serveHost = "127.0.0.1"
	}
	serveToken := strings.TrimSpace(options.Token)
	if serveToken == "" {
		serveToken = strings.TrimSpace(os.Getenv("TNT_SERVE_TOKEN"))
	}
	if refusal := ServeTokenRefusal(serveHost, serveToken); refusal != nil {
		return errors.New(*refusal)
	}

	settings := coreconfig.LoadSettings("")
	defaultMode, _ := settings["defaultMode"].(string)
	processedFlags, err := cliconfig.ProcessCommandFlags(cliconfig.CommandFlagOptions{
		Allow:    options.Allow,
		Ask:      options.Ask,
		Exclude:  options.Exclude,
		Mode:     options.Mode,
		Readonly: options.Readonly,
		Auto:     options.Auto,
	}, defaultMode)
	if err != nil {
		return err
	}
	for _, warning := range processedFlags.Warnings {
		fmt.Fprintln(os.Stderr, warning)
	}

	initializeOptions := coreservices.ServiceInitOptions{
		Options:  &options.ExtendedCommandOptions,
		Headless: true,
	}
	initializeOptions.ToolPermissionOverrides.Allow = processedFlags.PermissionOverrides.Allow
	initializeOptions.ToolPermissionOverrides.Ask = processedFlags.PermissionOverrides.Ask
	initializeOptions.ToolPermissionOverrides.Exclude = processedFlags.PermissionOverrides.Exclude
	if processedFlags.PermissionOverrides.Mode != nil {
		initializeOptions.ToolPermissionOverrides.Mode = permissions.PermissionMode(*processedFlags.PermissionOverrides.Mode)
	}
	if err := services.InitializeServices(initializeOptions); err != nil {
		return err
	}

	configState, err := services.GetService[coreservices.ConfigServiceState](coreservices.ServiceNameConfig)
	if err != nil {
		return err
	}
	modelState, err := services.GetService[coreservices.ModelServiceState](coreservices.ServiceNameModel)
	if err != nil {
		return err
	}
	permissionsState, err := services.GetService[coreservices.ToolPermissionServiceState](coreservices.ServiceNameToolPermissions)
	if err != nil {
		return err
	}
	agentFileState, err := services.GetService[coreservices.AgentFileServiceState](coreservices.ServiceNameAgentFile)
	if err != nil {
		agentFileState = coreservices.AgentFileServiceState{}
	}

	var llmAPI apis.BaseLlmApi
	if modelState.LlmApi != nil {
		llmAPI, _ = modelState.LlmApi.(apis.BaseLlmApi)
	}
	if configState.Config == nil || llmAPI == nil || modelState.Model == nil {
		return errors.New(i18n.T("serve.servicesUnavailable", nil))
	}
	configInfo := configState.Config
	schemaModel := serveSchemasModel(modelState.Model)

	fmt.Println(i18n.T("serve.configHeader", nil))
	fmt.Println(i18n.T("serve.assistantLine", map[string]any{"name": configInfo.Name}))
	fmt.Println(i18n.T("serve.modelLine", map[string]any{"provider": modelState.Model.Provider, "model": modelState.Model.Model}))
	if options.Config != "" {
		fmt.Println(i18n.T("serve.configFileLine", map[string]any{"path": options.Config}))
	}

	trimmedID := strings.TrimSpace(options.ID)
	preparedTurn := coresession.PrepareTurn(context.Background(), coresession.PrepareTurnOptions{
		SessionID: trimmedID,
		SeedSystemMessage: &coresession.SystemMessageSeed{
			Mode:     permissionsState.CurrentMode,
			Rules:    options.Rule,
			Headless: true,
		},
		InitializeChatHistory: true,
	})
	session := preparedTurn.Session
	resumedSession := trimmedID != "" && preparedTurn.Resumed

	state := &ServerState{
		Session:           session,
		Config:            configInfo,
		Model:             schemaModel,
		IsProcessing:      false,
		LastActivity:      time.Now().UnixMilli(),
		ServerRunning:     true,
		PendingPermission: nil,
	}
	// serve 的流式回调通过端口写系统提示与历史。
	if svc := services.Services.ChatHistory; svc != nil {
		ChatHistory = serveChatHistoryAdapter{service: svc}
		if initialized := svc.Initialize(&state.Session, false); initialized.History != nil {
			state.Session.History = initialized.History
		}
	}

	var autonomousGoalHost interface{ Stop() }
	stopAutonomousGoalHost := func() {
		if autonomousGoalHost != nil {
			autonomousGoalHost.Stop()
			autonomousGoalHost = nil
		}
	}
	syncSessionHistory := func() {
		if svc := services.Services.ChatHistory; svc != nil {
			state.Session.History = svc.GetHistory()
		}
	}
	storageSyncActive, _ := services.Services.StorageSync.StartFromOptions(options.ID, "", coreservices.StorageSyncStartOptions{
		SyncSessionHistory: syncSessionHistory,
		GetCompleteStateSnapshot: func() any {
			return coresession.GetCompleteStateSnapshot(state.Session, state.IsProcessing, stream.MessageQueueInstance.GetQueueLength(), state.PendingPermission)
		},
		IsActive: func() bool { return state.ServerRunning },
	})
	var stopStorageSyncOnce sync.Once
	stopStorageSync := func() {
		stopStorageSyncOnce.Do(func() {
			if storageSyncActive {
				services.Services.StorageSync.Stop()
				storageSyncActive = false
			}
		})
	}

	telemetry.TelemetryServiceInstance.RecordSessionStart()
	telemetry.TelemetryServiceInstance.StartActiveTime()
	StartServedSession(resumedSession, modelState.Model.Model)

	mux := http.NewServeMux()
	mux.HandleFunc("/state", func(w http.ResponseWriter, r *http.Request) {
		state.LastActivity = time.Now().UnixMilli()
		syncSessionHistory()
		snapshot := coresession.GetCompleteStateSnapshot(state.Session, state.IsProcessing, stream.MessageQueueInstance.GetQueueLength(), state.PendingPermission)
		writeServedJSON(w, http.StatusOK, snapshot)
	})
	RegisterSseEventRoute(mux, state)
	mux.HandleFunc("/message", func(w http.ResponseWriter, r *http.Request) {
		state.LastActivity = time.Now().UnixMilli()
		var body struct {
			Message any `json:"message"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeServedJSONError(w, http.StatusBadRequest, "Message field is required")
			return
		}
		message := ""
		if body.Message != nil {
			if text, ok := body.Message.(string); ok {
				message = text
			}
		}
		if message == "" {
			writeServedJSONError(w, http.StatusBadRequest, "Message field is required")
			return
		}
		stream.MessageQueueInstance.EnqueueMessage(message, nil, nil)
		writeServedJSON(w, http.StatusOK, map[string]any{
			"queued":   true,
			"position": stream.MessageQueueInstance.GetQueueLength(),
		})
		if !state.IsProcessing {
			go serveProcessMessages(state, llmAPI, options)
		}
	})
	mux.HandleFunc("/permission", func(w http.ResponseWriter, r *http.Request) {
		state.LastActivity = time.Now().UnixMilli()
		var body struct {
			RequestID string `json:"requestId"`
			Approved  bool   `json:"approved"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if state.PendingPermission == nil {
			writeServedJSONError(w, http.StatusBadRequest, "No pending permission request")
			return
		}
		if state.PendingPermission.RequestID != body.RequestID {
			writeServedJSONError(w, http.StatusBadRequest, "Invalid request ID")
			return
		}
		if body.Approved {
			permissions.ToolPermissionManagerInstance.ApproveRequest(body.RequestID, false)
		} else {
			permissions.ToolPermissionManagerInstance.RejectRequest(body.RequestID, false)
		}
		state.PendingPermission = nil
		writeServedJSON(w, http.StatusOK, map[string]any{"success": true, "approved": body.Approved})
	})
	mux.HandleFunc("/pause", func(w http.ResponseWriter, r *http.Request) {
		success, message := PauseServedRun(state)
		writeServedJSON(w, http.StatusOK, map[string]any{"success": success, "message": message})
	})
	RegisterDiffRoute(mux, state)

	var inactiveMu sync.Mutex
	var inactivityTicker *time.Ticker
	stopInactivityTicker := func() {
		inactiveMu.Lock()
		if inactivityTicker != nil {
			inactivityTicker.Stop()
			inactivityTicker = nil
		}
		inactiveMu.Unlock()
	}

	var server *http.Server
	finishExit := func() {
		stopAutonomousGoalHost()
		telemetry.TelemetryServiceInstance.StopActiveTime()
		history := state.Session.History
		if svc := services.Services.ChatHistory; svc != nil {
			history = svc.GetHistory()
		}
		updateAgentMetadataSafely(history, true)
		EndServedSession("other")
		coreutils.GracefulExit(0)
	}

	mux.HandleFunc("/exit", func(w http.ResponseWriter, r *http.Request) {
		fmt.Println(i18n.T("serve.exitRequested", nil))
		writeServedJSON(w, http.StatusOK, map[string]any{"message": "Server shutting down", "success": true})
		state.ServerRunning = false
		stopStorageSync()
		if state.CurrentAbortController != nil {
			state.CurrentAbortController()
		}
		stopInactivityTicker()
		go func() {
			time.Sleep(100 * time.Millisecond)
			if server != nil {
				_ = server.Close()
			}
			finishExit()
		}()
	})

	var handler http.Handler = mux
	// 浏览器来源守卫在前面；若有令牌，令牌门再套在最外层，匿名请求连守卫都看不到。
	handler = AttachBrowserOriginGuard(handler, port, options.Host)
	if serveToken != "" {
		handler = RegisterServeTokenGate(handler, serveToken)
	}
	server = &http.Server{Handler: handler}

	addr := net.JoinHostPort(serveHost, strconv.Itoa(port))
	listener, listenErr := net.Listen("tcp", addr)
	if listenErr != nil {
		handlerHost := options.Host
		if handlerHost == "" {
			handlerHost = "127.0.0.1"
		}
		AttachBindErrorHandler(handlerHost, port)(listenErr)
		return listenErr
	}
	serveErrors := make(chan error, 1)
	go func() {
		serveErrors <- server.Serve(listener)
	}()

	for _, line := range RenderServerStartupHelp(port, timeoutSeconds, serveToken != "", state.Session.SessionID) {
		fmt.Println(line)
	}
	autonomousGoalHost = cliautonomous.StartAutonomousGoalHost("cli-serve")
	go utils.RunEnvironmentInstallSafe()

	agentPrompt := ""
	if agentFileState.AgentFile != nil {
		agentPrompt = agentFileState.AgentFile.Prompt
	}
	initialPrompt := utils.PrependPrompt(agentPrompt, actualPrompt)
	if initialPrompt != "" {
		existingHistory := state.Session.History
		if svc := services.Services.ChatHistory; svc != nil {
			existingHistory = svc.GetHistory()
		}
		promptPtr := &initialPrompt
		if ShouldQueueInitialPrompt(existingHistory, promptPtr) {
			coreutil.SessionLog.Info(i18n.T("serve.processingInitialPrompt", nil))
			stream.MessageQueueInstance.EnqueueMessage(initialPrompt, nil, nil)
			go serveProcessMessages(state, llmAPI, options)
		} else {
			coreutil.SessionLog.Info(i18n.T("serve.skippingInitialPrompt", nil))
		}
	}

	if idleTimeoutMs > 0 {
		inactiveMu.Lock()
		inactivityTicker = time.NewTicker(time.Second)
		ticker := inactivityTicker
		inactiveMu.Unlock()
		go func() {
			for range ticker.C {
				if state.IsProcessing {
					continue
				}
				if time.Now().UnixMilli()-state.LastActivity <= idleTimeoutMs {
					continue
				}
				fmt.Println(i18n.T("serve.inactivityShutdown", map[string]any{"seconds": timeoutSeconds}))
				state.ServerRunning = false
				stopStorageSync()
				stopInactivityTicker()
				if server != nil {
					_ = server.Close()
				}
				finishExit()
				return
			}
		}()
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt)
	go func() {
		for range signals {
			fmt.Println(i18n.T("serve.shuttingDown", nil))
			state.ServerRunning = false
			stopStorageSync()
			stopInactivityTicker()
			if server != nil {
				_ = server.Close()
			}
			finishExit()
			return
		}
	}()

	serveErr := <-serveErrors
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return nil
}
