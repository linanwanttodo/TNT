// ModeIndicator 测试：各模式徽标、配色，以及服务模式与显式 prop 的优先级。
//
// 来源：extensions/cli/src/ui/components/ModeIndicator.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func setServiceMode(mode permissions.PermissionMode) {
	coreservices.ServiceContainerInstance.Set(coreservices.ServiceNameToolPermissions, coreservices.ToolPermissionServiceState{CurrentMode: mode})
}

func TestModeIndicator(t *testing.T) {
	t191SetLocaleEn(t)

	t.Run("mode display", func(t *testing.T) {
		setServiceMode(permissions.PermissionModeAuto)

		t.Run("shows Auto for the startup mode", func(t *testing.T) {
			setServiceMode(permissions.PermissionModeAuto)
			frame := RenderModeIndicator(ModeIndicatorProps{Columns: 40})
			if !strings.Contains(frame, "[Auto]") {
				t.Fatalf("frame = %q", frame)
			}
		})

		t.Run("labels every menu mode", func(t *testing.T) {
			cases := map[permissions.PermissionMode]string{
				permissions.PermissionModeDefault:           "Ask",
				permissions.PermissionModePlan:              "Plan",
				permissions.PermissionModeAuto:              "Auto",
				permissions.PermissionModeBypassPermissions: "YOLO",
			}
			for mode, want := range cases {
				if badge := ModeBadge(mode); badge.Label != want {
					t.Fatalf("ModeBadge(%q).Label = %q, want %q", mode, badge.Label, want)
				}
			}
		})

		t.Run("gives each badge its mode colour for the border", func(t *testing.T) {
			cases := map[permissions.PermissionMode]string{
				permissions.PermissionModeDefault:           DarkTheme.Text.Primary,
				permissions.PermissionModePlan:              DarkTheme.Accent,
				permissions.PermissionModeAuto:              DarkTheme.Status.Success,
				permissions.PermissionModeBypassPermissions: DarkTheme.Status.Error,
			}
			for mode, want := range cases {
				if got := ModeBorderColor(mode); got != want {
					t.Fatalf("ModeBorderColor(%q) = %q, want %q", mode, got, want)
				}
			}
		})

		t.Run("displays plan mode", func(t *testing.T) {
			frame := RenderModeIndicator(ModeIndicatorProps{Mode: permissions.PermissionModePlan, Columns: 40})
			if !strings.Contains(frame, "[Plan]") {
				t.Fatalf("frame = %q", frame)
			}
		})

		t.Run("displays bypass mode", func(t *testing.T) {
			frame := RenderModeIndicator(ModeIndicatorProps{Mode: permissions.PermissionModeBypassPermissions, Columns: 40})
			if !strings.Contains(frame, "[YOLO]") {
				t.Fatalf("frame = %q", frame)
			}
		})

		t.Run("uses service mode when no mode prop is provided", func(t *testing.T) {
			setServiceMode(permissions.PermissionModePlan)
			frame := RenderModeIndicator(ModeIndicatorProps{Columns: 40})
			if !strings.Contains(frame, "[Plan]") {
				t.Fatalf("frame = %q", frame)
			}
		})

		t.Run("prioritizes the mode prop over service mode", func(t *testing.T) {
			setServiceMode(permissions.PermissionModePlan)
			frame := RenderModeIndicator(ModeIndicatorProps{Mode: permissions.PermissionModeBypassPermissions, Columns: 40})
			if !strings.Contains(frame, "[YOLO]") {
				t.Fatalf("frame = %q", frame)
			}
		})
	})

	t.Run("mode changes", func(t *testing.T) {
		setServiceMode(permissions.PermissionModeAuto)
		if frame := RenderModeIndicator(ModeIndicatorProps{Columns: 40}); !strings.Contains(frame, "[Auto]") {
			t.Fatalf("frame = %q", frame)
		}
		setServiceMode(permissions.PermissionModePlan)
		if frame := RenderModeIndicator(ModeIndicatorProps{Columns: 40}); !strings.Contains(frame, "[Plan]") {
			t.Fatalf("frame = %q", frame)
		}
		setServiceMode(permissions.PermissionModeBypassPermissions)
		if frame := RenderModeIndicator(ModeIndicatorProps{Columns: 40}); !strings.Contains(frame, "[YOLO]") {
			t.Fatalf("frame = %q", frame)
		}
		setServiceMode(permissions.PermissionModeDefault)
		if frame := RenderModeIndicator(ModeIndicatorProps{Columns: 40}); !strings.Contains(frame, "[Ask]") {
			t.Fatalf("frame = %q", frame)
		}
	})
}
