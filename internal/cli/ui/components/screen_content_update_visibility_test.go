// hideScreenContent 可见性测试：版本检查不隐藏停靠区，替换进行中才隐藏。
// 来源：extensions/cli/src/ui/components/ScreenContent.updateVisibility.test.ts
package components

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/services"
)

func TestHideScreenContent(t *testing.T) {
	base := func(status services.UpdateStatus, isAutoUpdate bool) *services.UpdateServiceState {
		return &services.UpdateServiceState{
			AutoUpdate:     true,
			IsAutoUpdate:   isAutoUpdate,
			Status:         status,
			CurrentVersion: "1.0.6",
		}
	}
	cases := []struct {
		name string
		in   *services.UpdateServiceState
		want bool
	}{
		{"checking stays visible", base(services.UpdateStatusChecking, false), false},
		{"checking with auto stays visible", base(services.UpdateStatusChecking, true), false},
		{"updating auto hides", base(services.UpdateStatusUpdating, true), true},
		{"updated auto hides", base(services.UpdateStatusUpdated, true), true},
		{"updating manual does not hide", base(services.UpdateStatusUpdating, false), false},
		{"nil state visible", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := HideScreenContent(tc.in); got != tc.want {
				t.Fatalf("HideScreenContent = %v, want %v", got, tc.want)
			}
		})
	}
}
