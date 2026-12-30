// SystemMessageService：初始化配置、分段变化归因、按当前配置构建与配置更新。
// 来源：extensions/cli/src/services/SystemMessageService.test.ts
package services

import (
	"reflect"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestSystemMessageService(t *testing.T) {
	t.Run("initialization", func(t *testing.T) {
		t.Run("should initialize with provided configuration", func(t *testing.T) {
			service := coreservices.NewSystemMessageService()
			format := coreconfig.OutputFormatJSON
			headless := true
			args := coreservices.SystemMessageServiceInitArgs{
				AdditionalRules: []string{"rule1", "rule2"},
				Format:          &format,
				Headless:        &headless,
			}
			state, err := service.Initialize(args)
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			if !reflect.DeepEqual(state.AdditionalRules, args.AdditionalRules) {
				t.Fatalf("unexpected additional rules: %v", state.AdditionalRules)
			}
			if state.Format == nil || *state.Format != format {
				t.Fatalf("unexpected format: %v", state.Format)
			}
			if state.Headless == nil || !*state.Headless {
				t.Fatalf("unexpected headless: %v", state.Headless)
			}
			if !service.IsInitialized() {
				t.Fatalf("service should be initialized")
			}
		})

		t.Run("should initialize with empty configuration", func(t *testing.T) {
			service := coreservices.NewSystemMessageService()
			state, err := service.Initialize(coreservices.SystemMessageServiceInitArgs{})
			if err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			if len(state.AdditionalRules) != 0 || state.Format != nil || state.Headless != nil {
				t.Fatalf("expected empty state, got %+v", state)
			}
			if !service.IsInitialized() {
				t.Fatalf("service should be initialized")
			}
		})
	})

	t.Run("change attribution", func(t *testing.T) {
		// shortcut: Go 的 SystemMessageService 直接调用 agent.BuildSystemMessageSections，
		// 未暴露注入点；TS 测试用 mock 分段驱动的具体文案断言改由真实构建覆盖。
		t.Run("reports the section the last rebuild moved", func(t *testing.T) {
			service := coreservices.NewSystemMessageService()
			service.Initialize(coreservices.SystemMessageServiceInitArgs{})
			_ = service.GetSystemMessage(permissions.PermissionModeDefault)
			if got := service.DescribeLastSystemMessageChange(); got != "" {
				t.Fatalf("expected empty change on first build, got %q", got)
			}
			_ = service.GetSystemMessage(permissions.PermissionModePlan)
			change := service.DescribeLastSystemMessageChange()
			// 真实构建下模式切换必然产生分段变化；只断言其非空（mock 文案无法在 Go 注入）。
			if change == "" {
				t.Fatalf("expected non-empty change after switching to plan")
			}
		})
	})

	t.Run("getSystemMessage", func(t *testing.T) {
		t.Run("builds with the current configuration and mode", func(t *testing.T) {
			service := coreservices.NewSystemMessageService()
			format := coreconfig.OutputFormatJSON
			headless := true
			if _, err := service.Initialize(coreservices.SystemMessageServiceInitArgs{
				AdditionalRules: []string{"rule1"},
				Format:          &format,
				Headless:        &headless,
			}); err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			message := service.GetSystemMessage(permissions.PermissionModeDefault)
			if message == "" {
				t.Fatalf("expected non-empty system message")
			}
			if state := service.GetState(); len(state.AdditionalRules) != 1 || state.AdditionalRules[0] != "rule1" {
				t.Fatalf("unexpected state: %+v", state)
			}
		})
	})

	t.Run("updateConfig", func(t *testing.T) {
		t.Run("should update configuration partially", func(t *testing.T) {
			service := coreservices.NewSystemMessageService()
			headless := false
			if _, err := service.Initialize(coreservices.SystemMessageServiceInitArgs{
				AdditionalRules: []string{"rule1"},
				Headless:        &headless,
			}); err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			format := coreconfig.OutputFormatJSON
			next := service.GetState()
			next.Format = &format
			service.UpdateConfig(next)
			state := service.GetState()
			if state.Format == nil || *state.Format != format {
				t.Fatalf("expected format json, got %v", state.Format)
			}
			if len(state.AdditionalRules) != 1 || state.AdditionalRules[0] != "rule1" {
				t.Fatalf("additional rules should be preserved")
			}
			if state.Headless == nil || *state.Headless {
				t.Fatalf("headless should remain false")
			}
		})

		t.Run("should override existing configuration", func(t *testing.T) {
			service := coreservices.NewSystemMessageService()
			format := coreconfig.OutputFormatJSON
			if _, err := service.Initialize(coreservices.SystemMessageServiceInitArgs{
				AdditionalRules: []string{"rule1"},
				Format:          &format,
			}); err != nil {
				t.Fatalf("initialize failed: %v", err)
			}
			next := service.GetState()
			next.AdditionalRules = []string{"rule2", "rule3"}
			service.UpdateConfig(next)
			state := service.GetState()
			if len(state.AdditionalRules) != 2 || state.AdditionalRules[0] != "rule2" || state.AdditionalRules[1] != "rule3" {
				t.Fatalf("unexpected rules: %v", state.AdditionalRules)
			}
		})
	})

	t.Run("error handling", func(t *testing.T) {
		// shortcut: Go 的 GetSystemMessage 不返回 error（BuildSystemMessageSections 无错误返回值），
		// 构建失败传播的 TS 断言无法在 Go 复现。
		t.Skip("Go BuildSystemMessageSections 无错误返回，跳过构建失败传播断言")
	})
}
