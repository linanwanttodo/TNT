// initializeServices 的模式转换：只把对应模式的覆盖项与 headless 传给工具权限服务。
// 来源：extensions/cli/src/services/index.test.ts
package services

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

const minimalConfig = `name: Test
version: 1.0.0
schema: v1
models:
  - name: test-model
    provider: openai
    model: gpt-4
    apiKey: test-key
`

// writeMinimalConfig 写入一份完整 config.yaml，供不测试配置加载的服务初始化使用。
func writeMinimalConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), []byte(minimalConfig), 0o644); err != nil {
		t.Fatalf("write minimal config: %v", err)
	}
}

func swapServiceContainer(t *testing.T) *coreservices.ServiceContainer {
	t.Helper()
	originalContainer := ServiceContainer
	originalConfig := configService
	originalModel := modelService
	originalAPIClient := apiClientService
	originalMCP := mcpService
	originalFileIndex := fileIndexService
	originalResourceMonitoring := resourceMonitoringService
	originalChatHistory := chatHistoryService
	originalUpdate := updateService
	originalStorageSync := storageSyncService
	originalAgentFile := agentFileService
	originalToolPermissions := toolPermissionService
	originalSystemMessage := systemMessageService
	originalGitAI := gitAiIntegrationService
	originalHooks := hookService
	originalServices := *Services

	ServiceContainer = coreservices.NewServiceContainer()
	configService = coreservices.NewConfigService()
	modelService = coreservices.NewModelService()
	apiClientService = coreservices.NewApiClientService()
	mcpService = coreservices.NewMCPService()
	fileIndexService = coreservices.NewFileIndexService()
	resourceMonitoringService = coreservices.NewResourceMonitoringService()
	chatHistoryService = coreservices.NewChatHistoryService()
	updateService = coreservices.NewUpdateService()
	storageSyncService = coreservices.NewStorageSyncService()
	agentFileService = coreservices.NewAgentFileService()
	toolPermissionService = coreservices.NewToolPermissionService()
	systemMessageService = coreservices.NewSystemMessageService()
	gitAiIntegrationService = coreservices.NewGitAiIntegrationService()
	hookService = hooks.NewHookService()
	Services.Config = configService
	Services.Model = modelService
	Services.APIClient = apiClientService
	Services.MCP = mcpService
	Services.FileIndex = fileIndexService
	Services.ResourceMonitoring = resourceMonitoringService
	Services.ChatHistory = chatHistoryService
	Services.UpdateService = updateService
	Services.StorageSync = storageSyncService
	Services.AgentFile = agentFileService
	Services.ToolPermissions = toolPermissionService
	Services.SystemMessage = systemMessageService
	Services.GitAIIntegration = gitAiIntegrationService
	Services.Hooks = hookService

	t.Cleanup(func() {
		ServiceContainer = originalContainer
		configService = originalConfig
		modelService = originalModel
		apiClientService = originalAPIClient
		mcpService = originalMCP
		fileIndexService = originalFileIndex
		resourceMonitoringService = originalResourceMonitoring
		chatHistoryService = originalChatHistory
		updateService = originalUpdate
		storageSyncService = originalStorageSync
		agentFileService = originalAgentFile
		toolPermissionService = originalToolPermissions
		systemMessageService = originalSystemMessage
		gitAiIntegrationService = originalGitAI
		hookService = originalHooks
		*Services = originalServices
	})
	return ServiceContainer
}

func TestInitializeServicesPassesToolPermissionOverrides(t *testing.T) {
	writeMinimalConfig(t)
	swapServiceContainer(t)

	opts := coreservices.ServiceInitOptions{Headless: true}
	opts.ToolPermissionOverrides.Allow = []string{"tool1"}
	opts.ToolPermissionOverrides.Ask = []string{"tool2"}
	opts.ToolPermissionOverrides.Exclude = []string{"tool3"}
	opts.ToolPermissionOverrides.Mode = permissions.PermissionModeBypassPermissions

	if err := InitializeServices(opts); err != nil {
		t.Fatalf("initialize services failed: %v", err)
	}

	value, err := ServiceContainer.Get(coreservices.ServiceNameToolPermissions)
	if err != nil {
		t.Fatalf("get tool permissions failed: %v", err)
	}
	state, ok := value.(coreservices.ToolPermissionServiceState)
	if !ok {
		t.Fatalf("unexpected state type %T", value)
	}
	if state.CurrentMode != permissions.PermissionModeBypassPermissions {
		t.Fatalf("expected bypassPermissions, got %s", state.CurrentMode)
	}
	if !state.IsHeadless {
		t.Fatalf("expected isHeadless true")
	}
	policies := state.Permissions.Policies
	// TS core/permissions/engine.ts 的 isAbsolutePolicyMode 分支：bypassPermissions 只保留
	// deny/exclude 与模式策略表，allow/ask 覆盖项不进入策略表；参数透传由构造时的
	// setFlagOverrides 完成（对应 extensions/cli/src/services/index.test.ts 的 spy 断言）。
	if !hasPolicy(policies, "tool3", permissions.PermissionExclude) {
		t.Fatalf("expected tool3 exclude in %+v", policies)
	}
}
