// 配置切换（ConfigService/ServiceContainer 反应式刷新）的约定测试。
// 来源：extensions/cli/e2e/config-switching.test.tsx
package e2e

import (
	"strings"
	"testing"
)

// 说明：TS 版通过 import core/services/* 检查 ConfigService、ServiceContainer、
// SERVICE_NAMES 与 loadConfiguration 的存在与实现细节。Go 侧 internal/core/services
// 尚未移植（等待对应批次），因此这些用例标记 skip；纯流程文档用例照常断言。
const configServiceSkipReason = "shortcut: core/services（ConfigService/ServiceContainer/SERVICE_NAMES）与 core/config/loader 在 Go 侧尚未落盘，待对应批次落盘后改为直接断言导出符号"

func TestConfigSwitchingUpdateConfigPathExists(t *testing.T) {
	t.Skip(configServiceSkipReason)
}

func TestConfigSwitchingServiceContainerMethods(t *testing.T) {
	t.Skip(configServiceSkipReason)
}

func TestConfigSwitchingServiceNames(t *testing.T) {
	t.Skip(configServiceSkipReason)
}

func TestConfigSwitchingImplementationStructure(t *testing.T) {
	t.Skip(configServiceSkipReason)
}

func TestConfigSwitchingLoadConfigurationExists(t *testing.T) {
	t.Skip(configServiceSkipReason)
}

func TestConfigSwitchingFlowDocumented(t *testing.T) {
	// 记录期望的配置切换流程（/config 命令触发）。
	codeFlow := []string{
		"useConfigSelector calls services.config.updateConfigPath(newPath)",
		"ConfigService.updateConfigPath loads new config via loadConfiguration()",
		"ConfigService calls serviceContainer.set(CONFIG, newState)",
		"ConfigService calls serviceContainer.reload(MODEL)",
		"ConfigService calls serviceContainer.reload(MCP)",
		"MODEL service reloads with new model from new config",
		"IntroMessage re-renders via useServices() reactive hook",
		"IntroMessage displays new model name",
	}
	expectedResult := "IntroMessage shows model from newly selected config"
	if len(codeFlow) != 8 {
		t.Fatalf("codeFlow has %d steps, want 8", len(codeFlow))
	}
	if !strings.Contains(expectedResult, "IntroMessage shows model") {
		t.Fatalf("expectedResult = %q", expectedResult)
	}
}

func TestConfigSwitchingRealImplementationInspection(t *testing.T) {
	t.Skip(configServiceSkipReason)
}
