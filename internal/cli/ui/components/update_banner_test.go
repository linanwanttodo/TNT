// UpdateBanner 渲染测试：静默、可用更新、进度条、完成、失败与中文本地化。
// 来源：extensions/cli/src/ui/components/UpdateBanner.test.tsx
package components

import (
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/services"
)

func updateStrPtr(s string) *string { return &s }
func updateIntPtr(v int) *int       { return &v }

func updateTestState(patch services.UpdateServiceState) *services.UpdateServiceState {
	state := services.UpdateServiceState{
		AutoUpdate:        false,
		IsAutoUpdate:      false,
		Status:            services.UpdateStatusIdle,
		Message:           "TNT v0.0.5",
		Progress:          nil,
		Error:             nil,
		IsUpdateAvailable: false,
		LatestVersion:     nil,
		CurrentVersion:    "0.0.5",
	}
	if patch.Status != "" {
		state.Status = patch.Status
	}
	state.Message = patch.Message
	state.Progress = patch.Progress
	state.Error = patch.Error
	state.IsUpdateAvailable = patch.IsUpdateAvailable
	state.LatestVersion = patch.LatestVersion
	if patch.CurrentVersion != "" {
		state.CurrentVersion = patch.CurrentVersion
	}
	return &state
}

func updateFrame(state *services.UpdateServiceState) string {
	return strings.Join(RenderUpdateBanner(state), "\n")
}

func TestUpdateBannerSilentWhenCurrent(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	frame := updateFrame(updateTestState(services.UpdateServiceState{Status: services.UpdateStatusIdle}))
	if strings.TrimSpace(frame) != "" {
		t.Fatalf("frame = %q, want empty", frame)
	}
}

func TestUpdateBannerAvailable(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	frame := updateFrame(updateTestState(services.UpdateServiceState{
		IsUpdateAvailable: true,
		LatestVersion:     updateStrPtr("0.1.0"),
		Message:           "Update available: v0.1.0",
	}))
	if !strings.Contains(frame, "Update available: v0.0.5 -> v0.1.0") {
		t.Fatalf("frame = %q", frame)
	}
}

func TestUpdateBannerUpdating(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	frame := updateFrame(updateTestState(services.UpdateServiceState{
		Status:        services.UpdateStatusUpdating,
		Progress:      updateIntPtr(42),
		LatestVersion: updateStrPtr("0.1.0"),
		Message:       "Updating to v0.1.0",
	}))
	for _, want := range []string{"Updating v0.0.5 -> v0.1.0", "42%", "█", "░", "restarting when it finishes"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame = %q, missing %q", frame, want)
		}
	}
}

func TestUpdateBannerUpdated(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	frame := updateFrame(updateTestState(services.UpdateServiceState{
		Status:        services.UpdateStatusUpdated,
		Progress:      updateIntPtr(100),
		LatestVersion: updateStrPtr("0.1.0"),
		Message:       "Updated to v0.1.0",
	}))
	for _, want := range []string{"Updated v0.0.5 -> v0.1.0", "exit and reopen tnt"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame = %q, missing %q", frame, want)
		}
	}
}

func TestUpdateBannerError(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	frame := updateFrame(updateTestState(services.UpdateServiceState{
		Status:        services.UpdateStatusError,
		LatestVersion: updateStrPtr("0.1.0"),
		Message:       "Update failed",
		Error:         errors.New("network unreachable"),
	}))
	if !strings.Contains(frame, "Update failed: network unreachable") {
		t.Fatalf("frame = %q", frame)
	}
}

func TestUpdateBannerChinese(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleZhCN)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	frame := updateFrame(updateTestState(services.UpdateServiceState{
		IsUpdateAvailable: true,
		LatestVersion:     updateStrPtr("0.1.0"),
	}))
	if !strings.Contains(frame, "有可用更新：v0.0.5 -> v0.1.0") {
		t.Fatalf("available frame = %q", frame)
	}
	frame = updateFrame(updateTestState(services.UpdateServiceState{
		Status:        services.UpdateStatusUpdated,
		LatestVersion: updateStrPtr("0.1.0"),
	}))
	if !strings.Contains(frame, "重启后生效") {
		t.Fatalf("updated frame = %q", frame)
	}
}
