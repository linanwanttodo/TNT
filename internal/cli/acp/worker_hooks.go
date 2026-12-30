// ACP worker 的真实钩子实现：接入进程级服务、会话存储、引擎回合、
// 历史回放、权限桥、文件/终端服务与用量投影。
package acp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/agent"
	"github.com/linanwanttodo/TNT/internal/cli/memory"
	"github.com/linanwanttodo/TNT/internal/cli/protocol"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	clisession "github.com/linanwanttodo/TNT/internal/cli/session"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/attachments"
	corecommands "github.com/linanwanttodo/TNT/internal/core/commands"
	"github.com/linanwanttodo/TNT/internal/core/config"
	coreengine "github.com/linanwanttodo/TNT/internal/core/engine"
	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/terminal"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

type acpMessageConversionBackend struct{}

func (acpMessageConversionBackend) FilePathIfExists(ref core.AttachmentRef) *string {
	filePath, ok := attachments.AttachmentFilePath(ref)
	if !ok {
		return nil
	}
	if _, err := os.Stat(filePath); err != nil {
		return nil
	}
	return &filePath
}

func (acpMessageConversionBackend) ReadAsDataURL(ref core.AttachmentRef) *string {
	data := attachments.ReadAttachment(ref)
	if data == nil {
		return nil
	}
	mime := ref.Mime
	if mime == "" {
		mime = "application/octet-stream"
	}
	value := "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
	return &value
}

func (acpMessageConversionBackend) PutDataURL(dataURL string) *core.AttachmentRef {
	return attachments.PutAttachmentDataURL(dataURL, nil)
}

func init() {
	coreutil.SetMessageConversionAttachmentBackend(acpMessageConversionBackend{})
}

func realAcpWorkerHooks() acpWorkerHooks {
	return acpWorkerHooks{
		EnsureBooted:      acpEnsureBooted,
		PrepareSession:    acpPrepareSession,
		RunTurn:           acpRunTurn,
		ReplayHistory:     acpReplayHistory,
		ConfigOptions:     acpConfigOptions,
		ApplyConfigOption: acpApplyConfigOption,
		SessionMeta:       acpSessionMeta,
		Cleanup:           acpCleanup,
		DeleteSession: func(state *acpWorkerState) {
			coresession.SessionStoreSingleton.Delete(state.sessionID, true)
		},
		LoadSessionExists: acpLoadSessionExists,
		GetSessionUsage:   acpGetSessionUsage,
		CountTokens:       acpCountTokens,
		TitleSession:      acpTitleSession,
	}
}

func acpModelState() (schemas.ModelConfig, apis.BaseLlmApi, error) {
	state := services.Services.Model.GetState()
	if state.Model == nil || state.LlmApi == nil {
		return schemas.ModelConfig{}, nil, acpInternalError("No chat model is configured")
	}
	llmAPI, ok := state.LlmApi.(apis.BaseLlmApi)
	if !ok || llmAPI == nil {
		return schemas.ModelConfig{}, nil, acpInternalError("No chat model is configured")
	}
	return acpSchemasModel(state.Model), llmAPI, nil
}

func acpSchemasModel(model *config.ModelConfig) schemas.ModelConfig {
	out := schemas.ModelConfig{Name: model.Name, Model: model.Model, Provider: model.Provider}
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

func acpUtilsModel(model *config.ModelConfig) coreutils.ModelConfig {
	if model == nil {
		return coreutils.ModelConfig{}
	}
	out := coreutils.ModelConfig{Name: model.Name, Model: model.Model, Provider: model.Provider}
	if model.ContextLength != nil {
		value := float64(*model.ContextLength)
		out.ContextLength = &value
	}
	if model.MaxTokens != nil {
		value := float64(*model.MaxTokens)
		out.MaxTokens = &value
	}
	if model.DefaultCompletionOptions != nil {
		opts := &coreutils.ModelCompletionOptions{}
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

func acpLoadDefaultMode() string {
	cwd, _ := os.Getwd()
	settings, sources, _ := config.LoadSettingsWithSources(cwd)
	explicit := false
	var raw any
	if _, ok := sources["permissions.defaultMode"]; ok {
		explicit = true
		if permissionsMap, ok := settings["permissions"].(map[string]any); ok {
			raw = permissionsMap["defaultMode"]
		}
	}
	if _, ok := sources["defaultMode"]; ok {
		explicit = true
		if raw == nil {
			raw = settings["defaultMode"]
		}
	}
	if !explicit {
		// 合并层总会注入 defaultMode=auto（TUI 默认）；ACP 保留历史 Ask 默认。
		return "default"
	}
	if mode := permissions.NormalizePermissionMode(raw); mode != nil && ACPModeIDs[*mode] {
		return string(*mode)
	}
	return "default"
}

func acpEnsureBooted(state *acpWorkerState) error {
	if state.booted {
		return nil
	}
	var options *corecommands.BaseCommandOptions
	if state.configPath != "" {
		options = &corecommands.BaseCommandOptions{Config: state.configPath}
	}
	if err := services.InitializeServices(coreservices.ServiceInitOptions{
		Options:        options,
		Headless:       true,
		SkipOnboarding: true,
	}); err != nil {
		return acpInternalError(err.Error())
	}
	if _, err := services.ServiceContainer.Get(coreservices.ServiceNameConfig); err != nil {
		return acpInternalError(err.Error())
	}
	// ACP 有客户端可问，不沿用无头模式的远程历史与非交互权限。
	services.Services.ChatHistory.Initialize(nil, false)
	state.mode = acpLoadDefaultMode()
	isHeadless := false
	agentFileState := services.Services.AgentFile.GetState()
	mcpState := services.Services.MCP.GetState()
	services.Services.ToolPermissions.InitializeSync(&coreservices.InitializeToolServiceOverrides{
		IsHeadless: &isHeadless,
		Mode:       permissions.PermissionMode(state.mode),
	}, &agentFileState, &mcpState)
	services.ServiceContainer.Set(services.ServiceNames["TOOL_PERMISSIONS"], services.Services.ToolPermissions.GetState())
	if _, err := services.GetService[coreservices.ModelServiceState](coreservices.ServiceNameModel); err != nil {
		return acpInternalError(err.Error())
	}
	tools.SetRegistryHooks(nil, nil, func() []tools.MCPConnectionInfo {
		mcpState := services.Services.MCP.GetState()
		connections := make([]tools.MCPConnectionInfo, 0, len(mcpState.Connections))
		for _, connection := range mcpState.Connections {
			var convertedTools []core.MCPTool
			if raw, err := json.Marshal(connection.Tools); err == nil {
				_ = json.Unmarshal(raw, &convertedTools)
			}
			connections = append(connections, tools.MCPConnectionInfo{
				Config: tools.MCPConnectionConfig{Name: connection.Config.Name},
				Status: connection.Status,
				Tools:  convertedTools,
			})
		}
		return connections
	})
	state.booted = true
	return nil
}

func acpSameDirectory(left, right string) bool {
	resolve := func(value string) string {
		abs, err := filepath.Abs(value)
		if err != nil {
			abs = filepath.Clean(value)
		}
		if evaluated, err := filepath.EvalSymlinks(abs); err == nil {
			return evaluated
		}
		return abs
	}
	return resolve(left) == resolve(right)
}

type acpWorkspaceFileService struct {
	client    ACPClient
	sessionID string
	canRead   bool
	canWrite  bool
}

func (s *acpWorkspaceFileService) ReadTextFile(absolutePath string) (string, error) {
	if !s.canRead {
		return "", errors.New("The editor does not support reading files")
	}
	response, err := s.client.Request(context.Background(), acpMethodFsReadTextFile, map[string]any{
		"sessionId": s.sessionID,
		"path":      absolutePath,
	})
	if err != nil {
		return "", err
	}
	record, _ := response.(map[string]any)
	content, _ := record["content"].(string)
	return content, nil
}

func (s *acpWorkspaceFileService) WriteTextFile(absolutePath string, content string) error {
	if !s.canWrite {
		return errors.New("The editor does not support writing files")
	}
	_, err := s.client.Request(context.Background(), acpMethodFsWriteTextFile, map[string]any{
		"sessionId": s.sessionID,
		"path":      absolutePath,
		"content":   content,
	})
	return err
}

func installACPWorkspaceFileService(state *acpWorkerState, client ACPClient) {
	canRead := state.clientCapability("fs", "readTextFile")
	canWrite := state.clientCapability("fs", "writeTextFile")
	if !canRead && !canWrite {
		tools.SetWorkspaceFileService(nil)
		return
	}
	tools.SetWorkspaceFileService(&acpWorkspaceFileService{
		client: client, sessionID: state.sessionID, canRead: canRead, canWrite: canWrite,
	})
}

type acpCoreTerminalRunner struct {
	runner TerminalRunner
}

func (a *acpCoreTerminalRunner) Run(ctx context.Context, options terminal.TerminalRunOptions) (terminal.TerminalRunResult, error) {
	result, err := a.runner.Run(TerminalRunOptions{
		Shell:     options.Shell,
		Args:      options.Args,
		Cwd:       options.Cwd,
		TimeoutMs: int(options.TimeoutMs),
		SessionID: options.SessionId,
	}, ctx)
	if err != nil {
		return terminal.TerminalRunResult{}, err
	}
	return terminal.TerminalRunResult{
		Output:          result.Output,
		ExitCode:        result.ExitCode,
		Signal:          result.Signal,
		TimedOut:        result.TimedOut,
		BackgroundJobId: result.BackgroundJobID,
	}, nil
}

func (a *acpCoreTerminalRunner) Dispose(ctx context.Context) error {
	return a.runner.Dispose()
}

func installACPTerminalRunner(state *acpWorkerState, client ACPClient) {
	if !state.clientCapability("terminal") {
		terminal.SetTerminalRunner(nil)
		return
	}
	runner := CreateAcpTerminalRunner(client, state.sessionID, AcpTerminalRunnerOptions{
		CoreJobs: coreservices.BackgroundJobServiceInstance,
	})
	terminal.SetTerminalRunner(&acpCoreTerminalRunner{runner: runner})
}

func injectACPMcpServers(state *acpWorkerState, servers []ACPMcpServer) {
	if state.mcpInjected || len(servers) == 0 {
		return
	}
	state.mcpInjected = true
	for _, server := range servers {
		config := ToMcpServerConfig(server)
		converted := coreservices.MCPServerConfig{
			Name:    config.Name,
			Command: config.Command,
			Args:    config.Args,
			Env:     config.Env,
			URL:     config.URL,
			Type:    config.Type,
		}
		if config.RequestOptions != nil {
			converted.RequestOptions = &coreservices.MCPRequestOptions{Headers: config.RequestOptions.Headers}
		}
		services.Services.MCP.AddServer(converted)
	}
}

func acpPrepareSession(state *acpWorkerState, kind, cwd string, mcpServers []ACPMcpServer, additionalDirectories []string, client ACPClient) error {
	if kind != "new" && !acpLoadSessionExists(state.sessionID) {
		return acpSessionNotFound(state.sessionID)
	}
	if err := acpEnsureBooted(state); err != nil {
		return err
	}
	installACPWorkspaceFileService(state, client)
	installACPTerminalRunner(state, client)
	injectACPMcpServers(state, mcpServers)

	currentCwd, _ := os.Getwd()
	if !acpSameDirectory(cwd, currentCwd) {
		return acpInvalidParams(fmt.Sprintf("Session cwd %s does not match the worker cwd %s", cwd, currentCwd))
	}
	resolved := cwd
	if abs, err := filepath.Abs(cwd); err == nil {
		resolved = abs
	}
	if info, err := os.Stat(resolved); err != nil || !info.IsDir() {
		return acpInvalidParams("Session cwd does not exist: " + cwd)
	}
	for _, directory := range additionalDirectories {
		if !filepath.IsAbs(directory) {
			return acpInvalidParams("additionalDirectories must be absolute: " + directory)
		}
		if info, err := os.Stat(directory); err != nil || !info.IsDir() {
			return acpInvalidParams("additionalDirectories does not exist: " + directory)
		}
	}
	permissions.SetAdditionalWorkspaceDirectories(additionalDirectories)

	var session core.Session
	if kind == "new" {
		session = coresession.LoadOrCreateSessionByID(state.sessionID, []core.ChatHistoryItem{}, coresession.CreateSessionOptions{
			Source: coresession.SourceACP, PersistEmpty: true, Lease: true,
		})
	} else {
		loaded := coresession.SelectSession(state.sessionID)
		if loaded == nil {
			return acpSessionNotFound(state.sessionID)
		}
		session = *loaded
	}

	prepared := coresession.PrepareTurn(context.Background(), coresession.PrepareTurnOptions{
		Session: &session,
		SeedSystemMessage: &coresession.SystemMessageSeed{
			Mode:     permissions.PermissionMode(state.mode),
			Headless: false,
		},
	})
	session = prepared.Session
	coresession.GetSessionManager().SetSession(session)
	services.Services.ChatHistory.Initialize(&session, false)
	state.prepared = true

	modelName := ""
	if modelState, err := services.GetService[coreservices.ModelServiceState](coreservices.ServiceNameModel); err == nil && modelState.Model != nil {
		modelName = modelState.Model.Model
	}
	source := corehooks.SessionStartSourceStartup
	if kind != "new" {
		source = corehooks.SessionStartSourceResume
	}
	corehooks.FireSessionStart(context.Background(), source, modelName)
	return nil
}

func acpReplayHistory(state *acpWorkerState, client ACPClient) error {
	history := services.Services.ChatHistory.GetHistory()
	raw, err := json.Marshal(history)
	if err != nil {
		return err
	}
	var maps []map[string]any
	_ = json.Unmarshal(raw, &maps)
	if err := replayHistory(client, state.sessionID, maps); err != nil {
		return err
	}
	if todos, _ := tools.ReadTodoState(history); len(todos) > 0 {
		planTodos := make([]PlanTodo, 0, len(todos))
		for _, todo := range todos {
			planTodos = append(planTodos, PlanTodo{Text: todo.Text, Done: todo.Done})
		}
		_ = SendUpdate(client, state.sessionID, PlanUpdateFromTodos(planTodos))
	}
	if modelState, err := services.GetService[coreservices.ModelServiceState](coreservices.ServiceNameModel); err == nil && modelState.Model != nil {
		utilsModel := acpUtilsModel(modelState.Model)
		used := coreutils.CountChatHistoryTokens(history, utilsModel)
		limit := coreutils.GetModelContextLimit(utilsModel, nil)
		usage := acpGetSessionUsage()
		var totals SessionUsageTotals
		if usage != nil {
			totals = *usage
		}
		if update := UsageUpdate(float64(used), float64(limit), totals.TotalCost, &totals); update != nil {
			_ = SendUpdate(client, state.sessionID, update)
		}
	}
	return nil
}

func acpEventFromMap(event map[string]any) protocol.AgentEvent {
	out := protocol.AgentEvent{}
	out.Type = stringOf(event["type"])
	out.Delta = stringOf(event["delta"])
	out.ToolName = stringOf(event["toolName"])
	out.ToolCallID = stringOf(event["toolCallId"])
	out.Status = stringOf(event["status"])
	out.Result = stringOf(event["result"])
	out.Message = stringOf(event["message"])
	if args, ok := event["args"]; ok {
		out.Args = args
	}
	return out
}

func acpSwitchMode(mode permissions.PermissionMode) {
	services.Services.ToolPermissions.SwitchMode(mode)
	services.ServiceContainer.Set(services.ServiceNames["TOOL_PERMISSIONS"], services.Services.ToolPermissions.GetState())
}

func applyACPMode(mode permissions.PermissionMode) {
	acpSwitchMode(mode)
}

func acpRunTurn(
	ctx context.Context,
	state *acpWorkerState,
	prompt workerPrompt,
	client ACPClient,
	onEvent func(protocol.AgentEvent),
	queueSegment func(toolCallID, toolName, argumentsStr string),
) (string, string, *SessionUsageTotals, error) {
	model, llmAPI, err := acpModelState()
	if err != nil {
		return "", "", nil, err
	}
	promptHook := corehooks.FireUserPromptSubmit(context.Background(), prompt.Text)
	state.mu.Lock()
	pending := state.pendingCancel
	state.mu.Unlock()
	if pending {
		return "", "cancelled", nil, nil
	}
	if promptHook.Blocked {
		return "", "refusal", nil, nil
	}
	notes := make([]string, 0, 2)
	if note := corehooks.TakeSessionStartContext(state.sessionID); note != "" {
		notes = append(notes, note)
	}
	if promptHook.AdditionalContext != "" {
		notes = append(notes, promptHook.AdditionalContext)
	}
	var mentions agent.ExpandedMentions
	hasMentions := false
	if prompt.Text != "" {
		mentions = agent.ExpandMentions(context.Background(), prompt.Text, "", nil)
		hasMentions = true
	}
	baseContent := prompt.Content
	if text, ok := prompt.Content.(string); ok && len(notes) > 0 {
		baseContent = coreutils.ComposeServedPrompt(text, notes)
	}
	content := baseContent
	if hasMentions {
		content = agent.ContentWithAttachments(baseContent, mentions.Attachments)
	}
	var contextItems []core.ContextItemWithID
	if hasMentions {
		contextItems = mentions.ContextItems
	}
	services.Services.ChatHistory.AddUserMessage(content, contextItems)

	turnCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	scopedServices := *coreengine.GetEngineServices(ctx)
	scopedServices.PermissionManager = permissions.ToolPermissionManagerInstance
	scopedServices.PermissionEngine = services.Services.ToolPermissions.Engine()
	scopedServices.SessionID = func() string { return state.sessionID }
	runCtx := coreengine.WithEngineServices(turnCtx, &scopedServices)
	callbacks := &stream.StreamCallbacks{
		OnToolCallDelta: func(delta stream.ToolCallDelta) {
			if queueSegment != nil {
				queueSegment(delta.ToolCallID, delta.ToolName, delta.ArgumentsStr)
			}
		},
		OnToolPermissionRequest: func(toolName string, toolArgs any, requestID string, preview []core.PermissionPreview, details *stream.ToolPermissionRequestDetails) {
			toolCallID := ""
			if details != nil {
				toolCallID = details.ToolCallID
			}
			RequestToolPermission(ToolPermissionRequest{
				Client:     client,
				SessionID:  state.sessionID,
				ToolName:   toolName,
				ToolArgs:   toolArgs,
				RequestID:  requestID,
				ToolCallID: toolCallID,
				Signal:     turnCtx,
			})
		},
	}
	history := coresession.RequestHistory(services.Services.ChatHistory.GetHistoryForLLM(nil))
	isHeadless := false
	mode := state.mode
	controller := coresession.StartAgentTurn(coresession.AgentTurnOptions{
		ChatHistory: history,
		Model:       model,
		LLMAPI:      llmAPI,
		Context:     runCtx,
		Callbacks:   callbacks,
		RunOverrides: &stream.StreamRunOverrides{
			IsHeadless: &isHeadless,
			Mode:       &mode,
			SessionID:  state.sessionID,
		},
		SessionID: state.sessionID,
		OnEvent: func(event map[string]any) {
			if onEvent != nil {
				onEvent(acpEventFromMap(event))
			}
		},
	})
	state.mu.Lock()
	state.activeCancel = cancel
	pending = state.pendingCancel
	state.mu.Unlock()
	if pending {
		state.mu.Lock()
		state.pendingCancel = false
		state.mu.Unlock()
		cancel()
	}
	response, runErr := controller.Done()
	state.mu.Lock()
	state.activeCancel = nil
	state.mu.Unlock()
	interrupted := turnCtx.Err() != nil
	if runErr != nil && !interrupted {
		coresession.SaveSession()
		return "", "end_turn", nil, runErr
	}
	coresession.SaveSession()
	if interrupted {
		return "", "cancelled", nil, nil
	}
	return response, "end_turn", nil, nil
}

func acpConfigOptions(mode string) []any {
	var modelState *config.ModelConfig
	currentModels := services.Services.Model.GetState()
	if currentModels.Model != nil {
		modelState = currentModels.Model
	}
	available := services.Services.Model.GetAvailableChatModels()
	models := make([]ConfigOptionModel, 0, len(available))
	for _, info := range available {
		models = append(models, ConfigOptionModel{Index: info.Index, Name: info.Name, Provider: info.Provider})
	}
	var schemasModel *schemas.ModelConfig
	if modelState != nil {
		converted := acpSchemasModel(modelState)
		schemasModel = &converted
	}
	built := BuildConfigOptions(BuildConfigOptionsInput{
		Models:            models,
		CurrentModelIndex: services.Services.Model.GetCurrentModelIndex(),
		Mode:              permissions.PermissionMode(mode),
		ThoughtLevel:      EffectiveThoughtLevel(schemasModel),
	})
	out := make([]any, 0, len(built))
	for _, option := range built {
		raw, err := json.Marshal(option)
		if err != nil {
			continue
		}
		var record map[string]any
		if json.Unmarshal(raw, &record) == nil {
			out = append(out, record)
		}
	}
	return out
}

func acpApplyConfigOption(configID string, value any, state *acpWorkerState) (string, error) {
	applied, err := ApplyConfigOption(configID, value, ApplyConfigOptionDeps{
		AvailableModelCount: len(services.Services.Model.GetAvailableChatModels()),
		SwitchModel: func(index int) error {
			next, err := services.Services.Model.SwitchModel(index)
			if err != nil {
				return err
			}
			services.ServiceContainer.Set(services.ServiceNames["MODEL"], next)
			return nil
		},
		SwitchMode: func(mode permissions.PermissionMode) {
			acpSwitchMode(mode)
		},
		SetThoughtLevel: func(depth coresession.ReasoningDepth) {
			_ = ApplyThoughtLevel(depth)
		},
	})
	if err != nil {
		return "", err
	}
	if applied.ConfigID == "mode" {
		return string(applied.Mode), nil
	}
	return state.mode, nil
}

func acpSessionMeta(sessionID string) map[string]any {
	meta := coresession.SessionStoreSingleton.GetMeta(sessionID)
	if meta == nil {
		return nil
	}
	updatedAt := any(meta.UpdatedAt)
	if parsed, err := time.Parse(time.RFC3339Nano, meta.UpdatedAt); err == nil {
		updatedAt = parsed.UnixMilli()
	} else if parsed, err := time.Parse(time.RFC3339, meta.UpdatedAt); err == nil {
		updatedAt = parsed.UnixMilli()
	} else if ms, err := strconv.ParseInt(meta.UpdatedAt, 10, 64); err == nil {
		updatedAt = ms
	}
	return map[string]any{
		"sessionId": sessionID,
		"cwd":       meta.WorkspaceDirectory,
		"title":     meta.Title,
		"updatedAt": updatedAt,
	}
}

func acpCleanup(state *acpWorkerState) {
	state.cancelActive()
	if runner := terminal.GetTerminalRunner(); runner != nil {
		if disposer, ok := runner.(terminal.TerminalRunnerDisposer); ok {
			_ = disposer.Dispose(context.Background())
		}
	}
	terminal.SetTerminalRunner(nil)
	tools.SetWorkspaceFileService(nil)
	permissions.SetAdditionalWorkspaceDirectories([]string{})
	corehooks.FireSessionEnd(context.Background(), corehooks.SessionEndReasonOther)
	coresession.SessionStoreSingleton.ReleaseLease(state.sessionID)
	_ = services.Services.MCP.Cleanup()
	state.prepared = false
}

func acpLoadSessionExists(sessionID string) bool {
	return coresession.SessionStoreSingleton.GetMeta(sessionID) != nil
}

func acpGetSessionUsage() *SessionUsageTotals {
	usage := coresession.GetSessionUsage()
	totals := &SessionUsageTotals{
		PromptTokens:     float64(usage.PromptTokens),
		CompletionTokens: float64(usage.CompletionTokens),
		TotalCost:        usage.TotalCost,
		UnpricedRequests: usage.UnpricedRequests,
	}
	if usage.PromptTokensDetails != nil {
		cached := float64(usage.PromptTokensDetails.CachedTokens)
		cacheWrite := float64(usage.PromptTokensDetails.CacheWriteTokens)
		totals.PromptTokensDetails = &PromptTokensDetails{
			CachedTokens:     &cached,
			CacheWriteTokens: &cacheWrite,
		}
	}
	return totals
}

func acpCountTokens() (float64, float64) {
	modelState, err := services.GetService[coreservices.ModelServiceState](coreservices.ServiceNameModel)
	if err != nil || modelState.Model == nil {
		return 0, 0
	}
	utilsModel := acpUtilsModel(modelState.Model)
	used := coreutils.CountChatHistoryTokens(services.Services.ChatHistory.GetHistoryForLLM(nil), utilsModel)
	limit := coreutils.GetModelContextLimit(utilsModel, nil)
	return float64(used), float64(limit)
}

func acpTitleSession(response string) error {
	model, llmAPI, err := acpModelState()
	if err != nil {
		return nil
	}
	current := coresession.GetCurrentSession()
	clisession.TitleSessionIfUntitled(context.Background(), clisession.TitleSessionOptions{
		Session:           &current,
		AssistantResponse: response,
		LlmAPI:            llmAPI,
		Model:             model,
	})
	corehooks.FireStop(context.Background(), response)
	memory.ConsolidateMemoryAfterTurn(context.Background())
	coresession.SaveSession()
	return nil
}

var _ = strings.TrimSpace
