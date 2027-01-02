// 运行时接线：把已移植的命令、服务、斜杠命令与 TUI 装配到一起。
// 入口在 main 里以空白 import 加载本包，init 完成全部回调注册。
package wire

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/commands"
	reviewpkg "github.com/linanwanttodo/TNT/internal/cli/commands/review"
	"github.com/linanwanttodo/TNT/internal/cli/config"
	// 注册 CLI 默认引擎服务（聊天历史 / 权限 / 系统提示词 / 模型端口）。
	_ "github.com/linanwanttodo/TNT/internal/cli/engine"
	"github.com/linanwanttodo/TNT/internal/cli/services"
	clistream "github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/cli/ui"
	uicommands "github.com/linanwanttodo/TNT/internal/cli/ui/commands"
	uihandlers "github.com/linanwanttodo/TNT/internal/cli/ui/commands/handlers"
	"github.com/linanwanttodo/TNT/internal/cli/ui/hooks"
	"github.com/linanwanttodo/TNT/internal/core"
	corecommands "github.com/linanwanttodo/TNT/internal/core/commands"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/tools/selection"
	"github.com/linanwanttodo/TNT/internal/core/utils"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

func init() {
	// `tnt plugin` 与 `/plugins` 共用同一执行器，避免两个入口的解析与文案漂移。
	commands.SetPluginCommandHook(func(args []string, options commands.PluginCommandRunOptions) (commands.PluginCommandOutcome, error) {
		outcome := uihandlers.RunPluginCommand(args, uihandlers.PluginCommandOptions{Confirm: options.Confirm})
		return commands.PluginCommandOutcome{OK: outcome.OK, Output: outcome.Output}, nil
	})
	commands.ChatRuntimeImpl = commands.ChatRuntime{
		InitializeServices: initializeServices,
		History:            chatHistoryAdapter{services.Services.ChatHistory},
		Model:              currentModel,
		AssistantConfig:    assistantConfig,
		AgentPrompt:        agentPrompt,
		StartTUI:           startTUI,
		HandleSlash:        handleSlash,
	}
	commands.SetPluginCommandHandler(func(args []string, options commands.PluginCommandRunOptions) (commands.PluginCommandOutcome, error) {
		outcome := uihandlers.RunPluginCommand(args, uihandlers.PluginCommandOptions{Confirm: options.Confirm})
		return commands.PluginCommandOutcome{OK: outcome.OK, Output: outcome.Output}, nil
	})
	commands.StartRemoteTUIChatHook = func(url, prompt, token string) error {
		_, err := ui.StartRemoteTUIChat(url, prompt, token)
		return err
	}
	coreconfig.BuiltinModelNamesProvider = coreservices.BuiltinOpencodeFreeModelNames
	ui.ChatBridgeFactory = newChatBridge
	ui.RegisterChatModals()
	commands.SelectSessionFn = ui.RunSessionSelector
	reviewpkg.FindModelByName = func(session reviewpkg.ReadyModelState, name string) *reviewpkg.ReadyModelState {
		state := services.Services.Model.GetState()
		found := coreservices.FindModelByName(&state, name)
		if found == nil || found.Model == nil {
			return nil
		}
		return &reviewpkg.ReadyModelState{Model: schemasModelFromCore(found.Model), LlmAPI: found.LlmApi}
	}
	reviewpkg.InitializeReviewServices = initializeReviewServices

	// 每次请求的工具清单与权限过滤依赖宿主状态，TS 里直接 import 单例，Go 用注入钩子接上。
	selection.AvailableToolsProvider = func(isHeadless, canDelegate bool) []tools.Tool {
		// GetAllAvailableTools 以引擎服务上下文里的模型就绪作为清单门禁，这里补上同一份服务。
		list, err := tools.GetAllAvailableTools(engine.WithEngineServices(context.Background(), &engine.EngineServices{Model: wireModelPort{}}), isHeadless, canDelegate)
		if err != nil {
			return nil
		}
		return list
	}
	selection.SessionFullModeProvider = session.GetSessionFullMode
	selection.EnginePermissionStateProvider = func() selection.EnginePermissionState {
		state := services.Services.ToolPermissions.GetState()
		return selection.EnginePermissionState{Permissions: state.Permissions, Mode: state.CurrentMode}
	}
	selection.CheckToolPermissionFn = permissions.CheckToolPermissionCLI
	// 生命周期 hook 需要宿主提供的服务端口、会话信息与当前权限模式。
	corehooks.SetHooksPortProvider(func() corehooks.HookServicePort { return services.Services.Hooks })
	corehooks.SetSessionInfoProvider(func() (string, string, bool) {
		id := session.GetCurrentSessionID()
		if id == "" {
			return "", "", false
		}
		return id, session.GetTranscriptPath(id), true
	})
	corehooks.SetCurrentPermissionModeProvider(func() string {
		return string(services.Services.ToolPermissions.GetCurrentMode())
	})
	// 待办状态从会话历史重放；后台任务接 CLI 的后台作业服务。
	tools.TodoHistoryProvider = func() []core.ChatHistoryItem {
		if services.Services.ChatHistory == nil {
			return nil
		}
		return services.Services.ChatHistory.GetHistory()
	}
	selection.EngineContextWindowProvider = func() int {
		index := services.Services.Model.GetCurrentModelIndex()
		if limit := services.Services.Model.GetModelContextWindow(index); limit != nil {
			return *limit
		}
		return 0
	}
}

// wireModelPort 把 ModelService 适配成引擎的 ModelPort（只给工具清单门禁读就绪状态）。
type wireModelPort struct{}

func (wireModelPort) GetState() engine.ModelState {
	state := services.Services.Model.GetState()
	if state.Model == nil {
		return engine.ModelState{}
	}
	model := &utils.ModelConfig{Name: state.Model.Name, Model: state.Model.Model, Provider: state.Model.Provider}
	if state.Model.ContextLength != nil {
		value := float64(*state.Model.ContextLength)
		model.ContextLength = &value
	}
	return engine.ModelState{Model: model}
}

func initializeReviewServices(_ context.Context, options reviewpkg.WorkerOptions, worktreePath string) (reviewpkg.ReadyModelState, error) {
	if err := os.Chdir(worktreePath); err != nil {
		return reviewpkg.ReadyModelState{}, err
	}
	initOptions := coreservices.ServiceInitOptions{
		Options: &corecommands.ExtendedCommandOptions{
			BaseCommandOptions: corecommands.BaseCommandOptions{
				Config: options.Config,
				Org:    options.Org,
				Rule:   options.Rule,
			},
			Verbose: options.Verbose,
		},
		Headless: true,
	}
	initOptions.ToolPermissionOverrides.Mode = permissions.PermissionModeAuto
	if err := services.InitializeServices(initOptions); err != nil {
		return reviewpkg.ReadyModelState{}, err
	}
	state := services.Services.Model.GetState()
	if state.Model == nil || state.LlmApi == nil {
		return reviewpkg.ReadyModelState{}, errors.New("Failed to initialize model service")
	}
	ready := reviewpkg.ReadyModelState{Model: schemasModelFromCore(state.Model), LlmAPI: state.LlmApi}
	return reviewpkg.ResolveReviewModelState(ready, options.ReviewModel), nil
}

// chatHistoryAdapter 把 ChatHistoryService 适配成 chat 命令的接口（索引参数是指针）。
type chatHistoryAdapter struct {
	service *coreservices.ChatHistoryService
}

func (a chatHistoryAdapter) GetHistory() []core.ChatHistoryItem {
	return a.service.GetHistory()
}

func (a chatHistoryAdapter) SetHistory(history []core.ChatHistoryItem) {
	a.service.SetHistory(history)
}

func (a chatHistoryAdapter) Clear() { a.service.Clear() }

func (a chatHistoryAdapter) AddUserMessage(content core.MessageContent, contextItems []core.ContextItemWithID) {
	a.service.AddUserMessage(content, contextItems)
}

func (a chatHistoryAdapter) GetHistoryForLLM(compactionIndex int) []core.ChatHistoryItem {
	index := compactionIndex
	return a.service.GetHistoryForLLM(&index)
}

func (a chatHistoryAdapter) Compact(compacted []core.ChatHistoryItem, compactionIndex int) {
	a.service.Compact(compacted, compactionIndex)
}

func initializeServices(options commands.ChatOptions, headless, skipOnboarding bool, overrides config.PermissionOverrides) error {
	base := corecommands.BaseCommandOptions{
		Config:                 options.Config,
		Org:                    options.Org,
		Rule:                   options.Rule,
		Mcp:                    options.Mcp,
		Model:                  options.Model,
		Prompt:                 options.Prompt,
		Allow:                  options.Allow,
		Ask:                    options.Ask,
		Exclude:                options.Exclude,
		Agent:                  options.Agent,
		TrustProject:           options.TrustProject,
		BetaUploadArtifactTool: options.BetaUploadArtifactTool,
	}
	initOptions := coreservices.ServiceInitOptions{
		Options: &corecommands.ExtendedCommandOptions{
			BaseCommandOptions: base,
			Verbose:            options.Verbose,
			Readonly:           options.Readonly,
			Auto:               options.Auto,
			Mode:               options.Mode,
			Format:             string(options.Format),
		},
		Headless:       headless,
		SkipOnboarding: skipOnboarding,
	}
	initOptions.ToolPermissionOverrides.Allow = overrides.Allow
	initOptions.ToolPermissionOverrides.Ask = overrides.Ask
	initOptions.ToolPermissionOverrides.Exclude = overrides.Exclude
	if overrides.Mode != nil {
		initOptions.ToolPermissionOverrides.Mode = permissions.PermissionMode(*overrides.Mode)
	}
	if err := services.InitializeServices(initOptions); err != nil {
		return err
	}
	// 服务容器在 headless 预加载时会吞掉错误；配置校验失败（例如 provider 与模型不匹配）必须报给用户。
	if _, err := services.ServiceContainer.Get(coreservices.ServiceNameConfig); err != nil {
		return err
	}
	return nil
}

func schemasModelFromCore(model *coreconfig.ModelConfig) *schemas.ModelConfig {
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
		options := &schemas.CompletionOptions{}
		if model.DefaultCompletionOptions.ContextLength != nil {
			value := float64(*model.DefaultCompletionOptions.ContextLength)
			options.ContextLength = &value
		}
		if model.DefaultCompletionOptions.MaxTokens != nil {
			value := float64(*model.DefaultCompletionOptions.MaxTokens)
			options.MaxTokens = &value
		}
		out.DefaultCompletionOptions = options
	}
	return out
}

func currentModel() (schemas.ModelConfig, apis.BaseLlmApi) {
	state := services.Services.Model.GetState()
	model := schemasModelFromCore(state.Model)
	if model == nil {
		llm, _ := state.LlmApi.(apis.BaseLlmApi)
		return schemas.ModelConfig{}, llm
	}
	llm, _ := state.LlmApi.(apis.BaseLlmApi)
	return *model, llm
}

// assistantMap 把强类型的助手配置转成斜杠命令与界面使用的通用 map。
func assistantMap(assistant *coreconfig.AssistantUnrolled) sdk.AssistantConfig {
	if assistant == nil {
		return nil
	}
	encoded, err := json.Marshal(assistant)
	if err != nil {
		return nil
	}
	out := sdk.AssistantConfig{}
	if err := json.Unmarshal(encoded, &out); err != nil {
		return nil
	}
	return out
}

func assistantConfig() (sdk.AssistantConfig, bool) {
	state := services.Services.Model.GetState()
	mapped := assistantMap(state.Assistant)
	if mapped == nil {
		return nil, false
	}
	return mapped, true
}

func agentPrompt() string {
	state, _ := services.GetService[coreservices.AgentFileServiceState](coreservices.ServiceNameAgentFile)
	if state.AgentFile == nil {
		return ""
	}
	return state.AgentFile.Prompt
}

func startTUI(options commands.TUIChatOptions) error {
	var overrides *ui.ToolPermissionOverrides
	if mode := options.ToolPermissionOverrides.Mode; mode != nil {
		overrides = &ui.ToolPermissionOverrides{
			Allow:   options.ToolPermissionOverrides.Allow,
			Ask:     options.ToolPermissionOverrides.Ask,
			Exclude: options.ToolPermissionOverrides.Exclude,
			Mode:    permissions.PermissionMode(*mode),
		}
	} else if len(options.ToolPermissionOverrides.Allow) > 0 ||
		len(options.ToolPermissionOverrides.Ask) > 0 ||
		len(options.ToolPermissionOverrides.Exclude) > 0 {
		overrides = &ui.ToolPermissionOverrides{
			Allow:   options.ToolPermissionOverrides.Allow,
			Ask:     options.ToolPermissionOverrides.Ask,
			Exclude: options.ToolPermissionOverrides.Exclude,
		}
	}
	maxSteps := 0
	if options.MaxSteps != nil {
		maxSteps = *options.MaxSteps
	}
	_, err := ui.StartTUIChat(ui.StartTUIChatOptions{
		InitialPrompt:           options.InitialPrompt,
		Resume:                  options.Resume,
		SessionID:               options.SessionID,
		Fork:                    options.Fork,
		MaxSteps:                maxSteps,
		Config:                  options.Config,
		Org:                     options.Org,
		Rule:                    options.Rule,
		Prompt:                  options.Prompt,
		ToolPermissionOverrides: overrides,
		SkipOnboarding:          options.SkipOnboarding,
		FullMode:                options.FullMode,
	})
	return err
}

func handleSlash(prompt string, assistant sdk.AssistantConfig) (commands.SlashCommandResult, bool) {
	result := uicommands.HandleSlashCommands(prompt, assistant)
	if result == nil {
		return commands.SlashCommandResult{}, false
	}
	out := commands.SlashCommandResult{
		Exit:    result.Exit,
		Clear:   result.Clear,
		Compact: result.Compact,
	}
	if result.Output != "" {
		value := result.Output
		out.Output = &value
	}
	if result.NewInput != "" {
		value := result.NewInput
		out.NewInput = &value
	}
	if result.DiffContent != "" {
		value := result.DiffContent
		out.DiffContent = &value
	}
	return out, true
}

func newChatBridge(props ui.TUIRootProps) *ui.ChatBridge {
	state := services.Services.Model.GetState()
	assistant := assistantMap(state.Assistant)
	model := schemasModelFromCore(state.Model)
	var maxSteps *int
	if props.MaxSteps > 0 {
		value := props.MaxSteps
		maxSteps = &value
	}
	llmAPI, _ := state.LlmApi.(apis.BaseLlmApi)
	controller := hooks.UseChat(hooks.UseChatProps{
		Assistant:         assistant,
		Model:             model,
		LLMAPI:            llmAPI,
		InitialPrompt:     props.InitialPrompt,
		Resume:            props.Resume,
		SessionID:         props.SessionID,
		Fork:              props.Fork,
		MaxSteps:          maxSteps,
		FullMode:          props.FullMode,
		AdditionalRules:   props.AdditionalRules,
		AdditionalPrompts: props.AdditionalPrompts,
		IsRemoteMode:      props.RemoteURL != "",
		RemoteURL:         props.RemoteURL,
		RemoteToken:       props.RemoteToken,
	})
	// 状态变化事件推送：任何控制器/历史/队列变化都发一次信号，TUI 立即重绘。
	updates := make(chan struct{}, 1)
	notify := func() {
		select {
		case updates <- struct{}{}:
		default:
		}
	}
	var bridge *ui.ChatBridge
	controller.OnChange = notify
	ui.SubscribeSessionNotices(notify)
	controller.Props.OnShowStatusMessage = func(message string) {
		if bridge.ShowStatusMessage != nil {
			bridge.ShowStatusMessage(message)
		}
	}
	// 斜杠命令里的开屏请求交给 TUI 的导航屏幕；未注册渲染函数的屏幕会自动忽略。
	openScreen := func(id string) {
		if bridge.OpenScreen != nil {
			bridge.OpenScreen(id)
			// 命令是在后台 goroutine 里执行的，开屏后叫醒 TUI 立即重绘，否则要等下一次按键才出现。
			notify()
		}
	}
	controller.Props.OnShowUsageScreen = func() { openScreen("usage") }
	controller.Props.OnShowModelSelector = func() { openScreen("model") }
	controller.Props.OnShowThinkingSelector = func() { openScreen("thinking") }
	controller.Props.OnShowThemeSelector = func() { openScreen("theme") }
	controller.Props.OnShowLanguageSelector = func() { openScreen("language") }
	controller.Props.OnShowConfigSelector = func() { openScreen("config") }
	controller.Props.OnShowMCPSelector = func() { openScreen("mcp") }
	controller.Props.OnShowMcpMarketplace = func() { openScreen("mcpMarket") }
	controller.Props.OnShowPluginsBrowser = func() { openScreen("plugins") }
	controller.Props.OnShowSkillsBrowser = func() { openScreen("skills") }
	controller.Props.OnShowSessionSelector = func() { openScreen("session") }
	controller.Props.OnShowSubagentsSelector = func() { openScreen("subagents") }
	controller.Props.OnShowTreeSelector = func() { openScreen("tree") }
	controller.Props.OnShowTeamTasksSelector = func() { openScreen("teamTasks") }
	controller.Props.OnShowJobsSelector = func() { openScreen("jobs") }
	controller.Props.OnShowTaskBoard = func() { openScreen("taskBoard") }
	controller.Props.OnShowUpdateSelector = func() { openScreen("update") }
	controller.Props.OnShowExportSelector = func() { openScreen("export") }
	controller.Props.OnShowReport = func(title, body string) {
		if bridge.OpenReport != nil {
			bridge.OpenReport(title, body)
			notify()
		}
	}
	controller.Props.OnShowDiff = func(diffContent string) {
		if bridge != nil && bridge.ShowDiff != nil {
			bridge.ShowDiff(diffContent)
		}
	}
	if services.Services.ChatHistory != nil {
		services.Services.ChatHistory.On("stateChanged", func(_ ...any) {
			controller.RefreshHistoryFromService()
			notify()
		})
	}
	for _, event := range []string{"messageQueued", "messageDequeued", "messageRemoved", "messageUpdated", "messageCleared"} {
		clistream.MessageQueueInstance.On(event, func(any) { notify() })
	}
	bridge = &ui.ChatBridge{
		Start: func() {
			if props.InitialPrompt != "" {
				go controller.HandleUserMessage(props.InitialPrompt, nil)
			}
		},
		Submit: func(text string) {
			go controller.HandleUserMessage(text, nil)
		},
		SubmitImages: func(text string, images map[string][]byte) {
			go controller.HandleUserMessage(text, images)
		},
		Interrupt: func() { controller.HandleInterrupt() },
		PermissionResponse: func(requestID string, approved bool, createPolicy, stopStream, forSession *bool) {
			controller.HandleToolPermissionResponse(requestID, approved, createPolicy, stopStream, forSession)
		},
		QuizAnswer: func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer) {
			controller.HandleQuizAnswer(requestID, answer, isCustomAnswer, answers)
		},
		CommandInputAnswer: func(requestID, value string) {
			controller.HandleCommandInputAnswer(requestID, value)
		},
		CommandInputCancel: func(requestID string) {
			controller.HandleCommandInputCancel(requestID)
		},
		Updates: updates,
		Sync: func(chat *ui.TUIChat) {
			if model := services.Services.Model.GetState().Model; model != nil {
				name := model.Name
				if name == "" {
					name = model.Model
				}
				if name != "" {
					chat.Props.ModelName = name
				}
			}
			chat.ChatHistory = controller.ChatHistory
			chat.IsWaitingForResponse = controller.IsWaitingForResponse
			if controller.ResponseStartTime != nil {
				chat.ResponseStartTime = time.UnixMilli(*controller.ResponseStartTime)
			} else {
				chat.ResponseStartTime = time.Time{}
			}
			chat.UpdateTurnStats()
			chat.IsCompacting = controller.IsCompacting
			sessionUsage := session.GetSessionUsage()
			chat.TotalCost = sessionUsage.TotalCost
			chat.UnpricedRequests = sessionUsage.UnpricedRequests
			chat.RemoteStatus = controller.RemoteStatusText()
			chat.QueuedMessages = queuedTexts(controller.QueuedMessages)
			if controller.StreamingText != nil {
				chat.StreamingText = *controller.StreamingText
			} else {
				chat.StreamingText = ""
			}
			if controller.StreamingReasoning != nil {
				chat.StreamingReasoning = *controller.StreamingReasoning
			} else {
				chat.StreamingReasoning = ""
			}
			var permission *ui.PermissionRequestView
			if active := controller.ActivePermissionRequest; active != nil {
				permission = &ui.PermissionRequestView{
					ToolName:             active.ToolName,
					ToolArgs:             active.ToolArgs,
					RequestID:            active.RequestID,
					ToolCallPreview:      active.ToolCallPreview,
					HasDynamicEvaluation: active.HasDynamicEvaluation,
				}
			}
			var quiz *ui.QuizRequestView
			if active := controller.ActiveQuizQuestion; active != nil {
				quiz = &ui.QuizRequestView{RequestID: active.RequestID, Questions: active.Questions}
			}
			var commandInput *coreservices.CommandInputRequest
			if active := controller.ActiveCommandInput; active != nil {
				value := *active
				commandInput = &value
			}
			chat.SetActiveModals(permission, quiz, commandInput)
		},
		SelectSession: controller.HandleSessionSelect,
		TreeEntry:     controller.HandleTreeEntry,
		FileAttached:  controller.HandleFileAttached,
	}
	return bridge
}

func queuedTexts(messages []*clistream.QueuedMessage) []string {
	out := make([]string, 0, len(messages))
	for _, message := range messages {
		if message != nil {
			out = append(out, message.Message)
		}
	}
	return out
}
