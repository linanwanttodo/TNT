// CLI 服务注册表：实例化全部服务、向 ServiceContainer 注册工厂与依赖，
// 并按 headless 或交互模式加载；此外提供获取/重载/状态查询入口与自动化调度器。
//
// 来源：extensions/cli/src/services/index.ts
package services

import (
	"context"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/core/commands"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/protocol"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 服务实例（对应 TS 模块级的单例实例）。
var (
	configService             = coreservices.NewConfigService()
	modelService              = coreservices.NewModelService()
	apiClientService          = coreservices.NewApiClientService()
	mcpService                = coreservices.NewMCPService()
	fileIndexService          = coreservices.NewFileIndexService()
	resourceMonitoringService = coreservices.NewResourceMonitoringService()
	chatHistoryService        = coreservices.NewChatHistoryService()
	updateService             = coreservices.NewUpdateService()
	storageSyncService        = coreservices.NewStorageSyncService()
	agentFileService          = coreservices.NewAgentFileService()
	toolPermissionService     = coreservices.NewToolPermissionService()
	systemMessageService      = coreservices.NewSystemMessageService()
	gitAiIntegrationService   = coreservices.NewGitAiIntegrationService()
	hookService               = hooks.NewHookService()
)

// ServicesSet 是各服务实例的直接访问集合（对应 TS 的 services）。
type ServicesSet struct {
	Config             *coreservices.ConfigService
	Model              *coreservices.ModelService
	APIClient          *coreservices.ApiClientService
	MCP                *coreservices.MCPService
	FileIndex          *coreservices.FileIndexService
	ResourceMonitoring *coreservices.ResourceMonitoringService
	SystemMessage      *coreservices.SystemMessageService
	ChatHistory        *coreservices.ChatHistoryService
	UpdateService      *coreservices.UpdateService
	StorageSync        *coreservices.StorageSyncService
	AgentFile          *coreservices.AgentFileService
	ToolPermissions    *coreservices.ToolPermissionService
	GitAIIntegration   *coreservices.GitAiIntegrationService
	BackgroundJobs     *coreservices.BackgroundJobService
	Quiz               *coreservices.QuizService
	CommandInput       *coreservices.CommandInputService
	Hooks              *hooks.HookService
	// AdvisorSettings 懒读设置文件的 advisor 节（对应 TS 的函数属性）。
	AdvisorSettings func() any
}

// Services 是进程级服务实例集合。
var Services = &ServicesSet{
	Config:             configService,
	Model:              modelService,
	APIClient:          apiClientService,
	MCP:                mcpService,
	FileIndex:          fileIndexService,
	ResourceMonitoring: resourceMonitoringService,
	SystemMessage:      systemMessageService,
	ChatHistory:        chatHistoryService,
	UpdateService:      updateService,
	StorageSync:        storageSyncService,
	AgentFile:          agentFileService,
	ToolPermissions:    toolPermissionService,
	GitAIIntegration:   gitAiIntegrationService,
	BackgroundJobs:     coreservices.BackgroundJobServiceInstance,
	Quiz:               coreservices.QuizServiceInstance,
	CommandInput:       coreservices.CommandInputServiceInstance,
	Hooks:              hookService,
	AdvisorSettings: func() any {
		cwd, _ := os.Getwd()
		return coreconfig.LoadSettings(cwd)["advisor"]
	},
}

// ServiceContainer 是进程级服务容器（TS 的 serviceContainer）。
var ServiceContainer = coreservices.ServiceContainerInstance

// ServiceNames 是服务名常量表（TS 的 SERVICE_NAMES）。
var ServiceNames = coreservices.ServiceNames

// serviceRegistrationHook 记录注册的依赖（对应 TS 测试对 container.register 的 monkey patch）。
var serviceRegistrationHook func(name string, deps []string)

// configInitializeHook 统计配置服务初始化（对应 TS 测试对 services.config.initialize 的 spy）。
var configInitializeHook func()

// initializeServicesFn 是 EnsureServicesInitialized 的测试替换点（对应 TS vi.spyOn 初始化抛错）。
var initializeServicesFn = InitializeServices

func registerService(name string, factory func() (any, error), deps ...string) {
	if serviceRegistrationHook != nil {
		serviceRegistrationHook(name, deps)
	}
	ServiceContainer.Register(name, factory, deps)
}

// commandFormat 从命令选项读取可选的 format 字段
// （TS 侧 `(commandOptions as any).format`；Go 的 BaseCommandOptions 未声明该字段）。
func commandFormat(options any) *coreconfig.OutputFormat {
	if options == nil {
		return nil
	}
	value := reflect.ValueOf(options)
	if value.Kind() == reflect.Ptr {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return nil
	}
	field := value.FieldByName("Format")
	if !field.IsValid() || field.Kind() != reflect.String {
		return nil
	}
	text := field.String()
	if text == "" {
		return nil
	}
	format := coreconfig.OutputFormat(text)
	return &format
}

func commandBaseOptions(options any) *commands.BaseCommandOptions {
	switch typed := options.(type) {
	case *commands.BaseCommandOptions:
		return typed
	case commands.BaseCommandOptions:
		return &typed
	case *commands.ExtendedCommandOptions:
		if typed == nil {
			return nil
		}
		return &typed.BaseCommandOptions
	case commands.ExtendedCommandOptions:
		return &typed.BaseCommandOptions
	}
	return nil
}

// InitializeServices 初始化全部服务并向服务容器注册（对应 initializeServices）。
// 交互入口在调用前自行完成 onboarding，因此引擎图不包含 Ink onboarding 界面。
func InitializeServices(initOptions coreservices.ServiceInitOptions) error {
	util.SessionLog.Debug("Initializing service registry", nil)

	commandOptions := commandBaseOptions(initOptions.Options)
	commandAgent := ""
	trustProject := false
	betaUpload := false
	var rules []string
	configFlag := ""
	if commandOptions != nil {
		commandAgent = commandOptions.Agent
		trustProject = commandOptions.TrustProject
		betaUpload = commandOptions.BetaUploadArtifactTool
		rules = commandOptions.Rule
		configFlag = commandOptions.Config
	}

	// 信任必须在任何读取方加载项目层之前记录；环境变量覆盖无法传 flag 的 headless 运行。
	if trustProject || os.Getenv("TNT_TRUST_PROJECT") == "1" {
		cwd, _ := os.Getwd()
		coreconfig.TrustProject(cwd)
	}

	if betaUpload {
		tools.SetBetaUploadArtifactToolEnabled(true)
	}
	// 交互运行在任何读取方加载项目层前确认项目信任；headless 与 serve 保留 flag/env 门禁。
	// 非 TTY 环境里提示本身是空操作，测试与管道不受影响。
	if !initOptions.Headless {
		_ = startup.MaybePromptForProjectTrust(startup.TrustPromptOptions{})
	}

	registerService(coreservices.ServiceNameAPIClient, func() (any, error) {
		return apiClientService.Initialize()
	})

	registerService(coreservices.ServiceNameAgentFile, func() (any, error) {
		var agentPath *string
		if commandAgent != "" {
			path := commandAgent
			agentPath = &path
		}
		return agentFileService.Initialize(agentPath)
	})

	registerService(coreservices.ServiceNameToolPermissions, func() (any, error) {
		mcpValue, err := ServiceContainer.Get(coreservices.ServiceNameMCP)
		if err != nil {
			return nil, err
		}
		mcpState, _ := mcpValue.(coreservices.MCPServiceState)
		agentFileValue, err := ServiceContainer.Get(coreservices.ServiceNameAgentFile)
		if err != nil {
			return nil, err
		}
		agentFileState, _ := agentFileValue.(coreservices.AgentFileServiceState)

		headless := initOptions.Headless
		overrides := initOptions.ToolPermissionOverrides
		hasOverrides := len(overrides.Allow) > 0 || len(overrides.Ask) > 0 ||
			len(overrides.Exclude) > 0 || overrides.Mode != ""
		if hasOverrides {
			initArgs := &coreservices.InitializeToolServiceOverrides{
				Allow:      overrides.Allow,
				Ask:        overrides.Ask,
				Exclude:    overrides.Exclude,
				Mode:       overrides.Mode,
				IsHeadless: &headless,
			}
			return toolPermissionService.Initialize(initArgs, &agentFileState, &mcpState)
		}
		// 即使没有覆盖项也要用默认值初始化。
		return toolPermissionService.Initialize(&coreservices.InitializeToolServiceOverrides{
			IsHeadless: &headless,
		}, &agentFileState, &mcpState)
	}, coreservices.ServiceNameAgentFile, coreservices.ServiceNameMCP)

	registerService(coreservices.ServiceNameSystemMessage, func() (any, error) {
		headless := initOptions.Headless
		return systemMessageService.Initialize(coreservices.SystemMessageServiceInitArgs{
			AdditionalRules: rules,
			Format:          commandFormat(initOptions.Options),
			Headless:        &headless,
		})
	}, coreservices.ServiceNameToolPermissions)

	registerService(coreservices.ServiceNameUpdate, func() (any, error) {
		return updateService.Initialize(initOptions.Headless)
	})

	registerService(coreservices.ServiceNameConfig, func() (any, error) {
		apiClientValue, err := ServiceContainer.Get(coreservices.ServiceNameAPIClient)
		if err != nil {
			return nil, err
		}
		apiClientState, _ := apiClientValue.(coreservices.ApiClientServiceState)
		agentFileValue, err := ServiceContainer.Get(coreservices.ServiceNameAgentFile)
		if err != nil {
			return nil, err
		}
		agentFileState, _ := agentFileValue.(coreservices.AgentFileServiceState)
		if apiClientState.APIClient == nil {
			return nil, errors.New(i18n.T("services.apiClientUnavailable", nil))
		}
		apiClient, _ := apiClientState.APIClient.(coreconfig.DefaultApiInterface)

		// 优先显式 --config flag，其次已保存的配置路径（重载时），否则首次初始化不传。
		currentState := configService.GetState()
		configPath := configFlag
		if configPath == "" && currentState.ConfigPath != nil {
			configPath = *currentState.ConfigPath
		}
		var configPathPtr *string
		if configPath != "" {
			configPathPtr = &configPath
		}
		headless := initOptions.Headless
		if configInitializeHook != nil {
			configInitializeHook()
		}
		return configService.Initialize(coreservices.ConfigServiceInit{
			ConfigPath:            configPathPtr,
			APIClient:             apiClient,
			AgentFileState:        agentFileState,
			InjectedConfigOptions: commandOptions,
			IsHeadless:            &headless,
		})
	}, coreservices.ServiceNameAPIClient, coreservices.ServiceNameAgentFile)

	registerService(coreservices.ServiceNameModel, func() (any, error) {
		configValue, err := ServiceContainer.Get(coreservices.ServiceNameConfig)
		if err != nil {
			return nil, err
		}
		configState, _ := configValue.(coreservices.ConfigServiceState)
		agentFileValue, err := ServiceContainer.Get(coreservices.ServiceNameAgentFile)
		if err != nil {
			return nil, err
		}
		agentFileState, _ := agentFileValue.(coreservices.AgentFileServiceState)
		if configState.Config == nil {
			return nil, errors.New(i18n.T("services.configUnavailable", nil))
		}
		return modelService.Initialize(*configState.Config, &agentFileState, configState.SelectedModel)
	}, coreservices.ServiceNameConfig, coreservices.ServiceNameAgentFile)

	registerService(coreservices.ServiceNameMCP, func() (any, error) {
		configValue, err := ServiceContainer.Get(coreservices.ServiceNameConfig)
		if err != nil {
			return nil, err
		}
		configState, _ := configValue.(coreservices.ConfigServiceState)
		if configState.Config == nil {
			return nil, errors.New(i18n.T("services.configUnavailableForMcp", nil))
		}
		headless := initOptions.Headless
		// shortcut: Go 的 ConfigServiceState 只暴露 AssistantUnrolled（无 mcpServers map），
		// 这里传空 assistant；mcp.json 层仍由 MCPService 自行加载。
		return mcpService.Initialize(map[string]any{}, commandAgent != "", &headless)
	}, coreservices.ServiceNameConfig)

	registerService(coreservices.ServiceNameFileIndex, func() (any, error) {
		return fileIndexService.Initialize(), nil
	})

	registerService(coreservices.ServiceNameResourceMonitoring, func() (any, error) {
		resourceMonitoringService.Initialize()
		return resourceMonitoringService.GetCurrentResourceUsage(), nil
	})

	registerService(coreservices.ServiceNameStorageSync, func() (any, error) {
		return storageSyncService.Initialize(), nil
	})

	registerService(coreservices.ServiceNameChatHistory, func() (any, error) {
		return chatHistoryService.Initialize(nil, false), nil
	})

	registerService(coreservices.ServiceNameGitAIIntegration, func() (any, error) {
		return gitAiIntegrationService.Initialize()
	})

	registerService(coreservices.ServiceNameQuiz, func() (any, error) {
		return coreservices.QuizServiceInstance.Initialize(), nil
	})

	registerService(coreservices.ServiceNameHooks, func() (any, error) {
		return hookService.Initialize(), nil
	})

	// headless 运行（-p、ACP worker、review worker）从不开文件搜索 UI、不问 quiz、
	// 也无需在首次编辑前探测 git-ai，启动延迟对用户可见；这些服务在首次请求时才加载。
	// 交互 TUI 保留预加载集合，使首帧渲染前所有状态都已订阅。
	if initOptions.Headless {
		for _, name := range []string{
			coreservices.ServiceNameAPIClient,
			coreservices.ServiceNameAgentFile,
			coreservices.ServiceNameConfig,
			coreservices.ServiceNameModel,
			coreservices.ServiceNameMCP,
			coreservices.ServiceNameToolPermissions,
			coreservices.ServiceNameSystemMessage,
			coreservices.ServiceNameChatHistory,
			coreservices.ServiceNameHooks,
		} {
			if _, err := ServiceContainer.Load(name); err != nil {
				util.SessionLog.Debug("Failed to initialize service "+name, map[string]any{"error": err})
			}
		}
	} else {
		// 预初始化全部服务，避免竞态与“服务未就绪”错误。
		ServiceContainer.InitializeAll()
	}

	// 索引器首次被要求搜索时才遍历工作区，会把一次仓库规模的遍历塞进首个提问的轮次。
	// 在这里启动把工作移到会话打开、用户还在输入时。只有选择 codebase provider 的配置
	// 才会真正构建；测试套件不启动（它们会开几百个临时工作区会话）。
	if !testing.Testing() {
		go func() {
			cwd, _ := os.Getwd()
			retrieval.WarmRetrieval(context.Background(), cwd)
		}()
	}

	util.SessionLog.Debug("Service registry initialized", nil)

	StartAutomationScheduler()
	return nil
}

var (
	lazyServicesMu      sync.Mutex
	lazyServicesRunning bool
	lazyServicesDone    chan struct{}
	lazyServicesErr     error
)

// EnsureServicesInitialized 是未启动注册表的宿主的共享懒入口（serve daemon、app-server）。
// 就绪的 CONFIG 证明本进程已经初始化过（即使没有选中模型）；再次初始化会重跑每个工厂
// 并把 CONFIG 留在错误状态。并发调用共享同一次尝试，出错后重置以便下次重试。
func EnsureServicesInitialized(initOptions ...coreservices.ServiceInitOptions) error {
	opts := coreservices.ServiceInitOptions{Headless: true}
	if len(initOptions) > 0 {
		opts = initOptions[0]
	}

	if ServiceContainer.Has(coreservices.ServiceNameConfig) {
		configState := ServiceContainer.GetSync(coreservices.ServiceNameConfig)
		if configState.State == coreservices.ServiceStateReady {
			return nil
		}
		if configState.State == coreservices.ServiceStateLoading {
			if _, err := ServiceContainer.Get(coreservices.ServiceNameConfig); err != nil {
				return err
			}
			return nil
		}
	}
	if ServiceContainer.Has(coreservices.ServiceNameModel) {
		modelState := ServiceContainer.GetSync(coreservices.ServiceNameModel)
		if modelState.State == coreservices.ServiceStateReady {
			if current, ok := modelState.Value.(coreservices.ModelServiceState); ok &&
				current.LlmApi != nil && current.Model != nil {
				return nil
			}
		}
	}

	lazyServicesMu.Lock()
	if lazyServicesRunning {
		done := lazyServicesDone
		lazyServicesMu.Unlock()
		<-done
		lazyServicesMu.Lock()
		defer lazyServicesMu.Unlock()
		return lazyServicesErr
	}
	lazyServicesRunning = true
	done := make(chan struct{})
	lazyServicesDone = done
	lazyServicesErr = nil
	lazyServicesMu.Unlock()

	err := initializeServicesFn(opts)

	lazyServicesMu.Lock()
	lazyServicesErr = err
	lazyServicesRunning = false
	close(done)
	lazyServicesMu.Unlock()
	return err
}

// 自动化调度器：每 30 秒一次，把到期的定时 prompt 送入与浏览器消息相同的管线
// （排进消息队列、由轮次仲裁排空），使 cron prompt 以相同权限流出现在实时记录里。
// 测试不拥有轮次管线，跳过调度。
const automationEventWindowMs int64 = 10 * 60_000

var (
	automationSchedulerMu    sync.Mutex
	automationSchedulerTimer *time.Ticker
	automationListenerBound  bool
	pendingAutomations       []pendingAutomation
)

type pendingAutomation struct {
	ID      string
	FiredAt int64
}

func bindAutomationTurnEvents() {
	automationSchedulerMu.Lock()
	if automationListenerBound {
		automationSchedulerMu.Unlock()
		return
	}
	automationListenerBound = true
	automationSchedulerMu.Unlock()

	protocol.SubscribeAgentEvents(func(event protocol.AgentEvent) {
		now := time.Now().UnixMilli()
		automationSchedulerMu.Lock()
		kept := pendingAutomations[:0]
		for _, entry := range pendingAutomations {
			if now-entry.FiredAt <= automationEventWindowMs {
				kept = append(kept, entry)
			}
		}
		pendingAutomations = kept
		if len(pendingAutomations) == 0 {
			automationSchedulerMu.Unlock()
			return
		}
		pending := pendingAutomations[0]
		outcome := coreservices.AutomationOutcomeForTurnEvent(event.Type)
		if outcome == "" {
			automationSchedulerMu.Unlock()
			return
		}
		pendingAutomations = pendingAutomations[1:]
		automationSchedulerMu.Unlock()

		switch outcome {
		case "succeeded":
			coreservices.MarkAutomationSucceeded(pending.ID)
		case "failed":
			coreservices.MarkAutomationFailed(pending.ID, now)
		}
	}, "")
}

// StartAutomationScheduler 启动 30 秒刻度的自动化调度（幂等）。
// ZCode 的失败退避需要轮次结果：轮次按触发顺序排空，因此待定自动化按队列跟踪，
// 窗口内的结果归属最老的未完成触发。
func StartAutomationScheduler() {
	automationSchedulerMu.Lock()
	if automationSchedulerTimer != nil || os.Getenv("VITEST") != "" {
		automationSchedulerMu.Unlock()
		return
	}
	automationSchedulerMu.Unlock()

	bindAutomationTurnEvents()

	ticker := time.NewTicker(30 * time.Second)
	automationSchedulerMu.Lock()
	automationSchedulerTimer = ticker
	automationSchedulerMu.Unlock()

	go func() {
		for range ticker.C {
			func() {
				defer func() {
					if r := recover(); r != nil {
						util.SessionLog.Warn("Automation scheduler tick failed", map[string]any{"error": r})
					}
				}()
				due := coreservices.RunDueAutomations(time.Now().UnixMilli())
				if len(due) == 0 {
					return
				}
				dispatchAutomations(due)
			}()
		}
	}()
}

func dispatchAutomations(due []coreservices.FiredAutomation) {
	defer func() {
		if r := recover(); r != nil {
			util.SessionLog.Warn("Automation dispatch failed", map[string]any{"error": r})
		}
	}()
	for _, automation := range due {
		util.SessionLog.Info("Automation fired: "+automation.Title, nil)
		automationSchedulerMu.Lock()
		pendingAutomations = append(pendingAutomations, pendingAutomation{
			ID:      automation.ID,
			FiredAt: time.Now().UnixMilli(),
		})
		automationSchedulerMu.Unlock()
		stream.MessageQueueInstance.EnqueueMessage(automation.Prompt, nil, nil, stream.EnqueueOptions{
			Origin:       "scheduled",
			AutomationID: automation.ID,
		})
	}
	TurnRunnerInstance.StartDraining(context.Background(), nil)
}

// GetService 从容器异步获取并类型断言服务（对应 getService<T>）。
func GetService[T any](serviceName string) (T, error) {
	var zero T
	value, err := ServiceContainer.Get(serviceName)
	if err != nil {
		return zero, err
	}
	if typed, ok := value.(T); ok {
		return typed, nil
	}
	return zero, errors.New("unexpected service value for " + serviceName)
}

// GetServiceSync 同步读取服务状态（对应 getServiceSync<T>）。
func GetServiceSync(serviceName string) coreservices.ServiceResult[any] {
	return ServiceContainer.GetSync(serviceName)
}

// ReloadService 重载指定服务（对应 reloadService）。
func ReloadService(serviceName string) (any, error) {
	return ServiceContainer.Reload(serviceName)
}

// AreServicesReady 报告全部服务是否就绪（对应 areServicesReady）。
func AreServicesReady() bool {
	for _, name := range []string{
		coreservices.ServiceNameAuth,
		coreservices.ServiceNameConfig,
		coreservices.ServiceNameModel,
		coreservices.ServiceNameMCP,
		coreservices.ServiceNameAPIClient,
		coreservices.ServiceNameToolPermissions,
		coreservices.ServiceNameFileIndex,
		coreservices.ServiceNameResourceMonitoring,
		coreservices.ServiceNameSystemMessage,
		coreservices.ServiceNameChatHistory,
		coreservices.ServiceNameUpdate,
		coreservices.ServiceNameStorageSync,
		coreservices.ServiceNameAgentFile,
		coreservices.ServiceNameGitAIIntegration,
		coreservices.ServiceNameBackgroundJobs,
		coreservices.ServiceNameQuiz,
		coreservices.ServiceNameHooks,
		coreservices.ServiceNameTeam,
	} {
		if !ServiceContainer.IsReady(name) {
			return false
		}
	}
	return true
}

// GetServiceStates 返回全部服务状态，供调试使用。
func GetServiceStates() map[string]coreservices.ServiceState {
	return ServiceContainer.GetServiceStates()
}
