// 启动页更新横幅测试：有更新时在横幅下方显示可用版本并居中、无更新时保持干净。
//
// 来源：extensions/cli/src/ui/IntroMessage.update.test.tsx
package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func tnt250UpdateState(patch func(*coreservices.UpdateServiceState)) *coreservices.UpdateServiceState {
	state := &coreservices.UpdateServiceState{
		Status:         coreservices.UpdateStatusIdle,
		Message:        "TNT v0.0.5",
		CurrentVersion: "0.0.5",
	}
	if patch != nil {
		patch(state)
	}
	return state
}

func TestTNT250IntroMessageUpdateLine(t *testing.T) {
	t.Run("renders the available update under the startup banner", func(t *testing.T) {
		latest := "0.1.0"
		state := tnt250UpdateState(func(s *coreservices.UpdateServiceState) {
			s.IsUpdateAvailable = true
			s.LatestVersion = &latest
		})
		frame := RenderIntroMessage(IntroMessageOptions{Version: "0.0.5", Columns: 80, NoColor: true, Update: state})
		bannerAt := strings.Index(frame, "TNT CLI v0.0.5")
		updateAt := strings.Index(frame, "Update available: v0.0.5 -> v0.1.0")
		if bannerAt < 0 || updateAt <= bannerAt {
			t.Fatalf("bannerAt=%d updateAt=%d\n%s", bannerAt, updateAt, frame)
		}
	})

	t.Run("centers the update line under the banner", func(t *testing.T) {
		latest := "0.1.0"
		state := tnt250UpdateState(func(s *coreservices.UpdateServiceState) {
			s.IsUpdateAvailable = true
			s.LatestVersion = &latest
		})
		frame := RenderIntroMessage(IntroMessageOptions{Version: "0.0.5", Columns: 60, NoColor: true, Update: state})
		lines := strings.Split(frame, "\n")
		updateLine := tnt250IntroFindLine(lines, "Update available")
		if updateLine == "" {
			t.Fatalf("missing update line:\n%s", frame)
		}
		if diff := tnt250IntroCenterOf(updateLine) - 30; diff > 1 || diff < -1 {
			t.Fatalf("update center = %.1f, want 30±1", tnt250IntroCenterOf(updateLine))
		}
		for _, line := range lines {
			if w := ansi.StringWidth(strings.TrimRight(line, " ")); w > 60 {
				t.Fatalf("line exceeds 60 columns (%d): %q", w, line)
			}
		}
	})

	t.Run("leaves the banner clean when no update is available", func(t *testing.T) {
		frame := RenderIntroMessage(IntroMessageOptions{Version: "0.0.5", Columns: 80, NoColor: true, Update: tnt250UpdateState(nil)})
		if strings.Contains(frame, "Update available") {
			t.Fatalf("frame should not show update line:\n%s", frame)
		}
	})
}
