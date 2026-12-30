// 启动横幅下的更新状态行：可用版本、安装进度、完成结果或失败原因。
//
// 来源：extensions/cli/src/ui/components/UpdateBanner.tsx
package components

import (
	"fmt"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/services"
)

// updateBarCells 是进度条格数。
const updateBarCells = 18

// RenderUpdateBanner 返回更新横幅的文本行；无需展示时返回 nil。
func RenderUpdateBanner(state *services.UpdateServiceState) []string {
	if state == nil {
		return nil
	}

	current := state.CurrentVersion
	latest := current
	if state.LatestVersion != nil {
		latest = *state.LatestVersion
	}

	if state.Status == services.UpdateStatusIdle && state.IsUpdateAvailable &&
		state.LatestVersion != nil && *state.LatestVersion != "" {
		return []string{i18n.T("update.bannerAvailable", map[string]any{
			"current": current,
			"latest":  latest,
		})}
	}

	if state.Status == services.UpdateStatusUpdating {
		percent := 0
		if state.Progress != nil {
			percent = *state.Progress
		}
		if percent < 0 {
			percent = 0
		}
		if percent > 100 {
			percent = 100
		}
		filled := int(math.Round(float64(percent) / 100 * updateBarCells))
		bar := strings.Repeat("█", filled) + strings.Repeat("░", updateBarCells-filled)
		line := fmt.Sprintf("%s %s · %d%%", bar, i18n.T("update.bannerUpdating", map[string]any{
			"current": current,
			"latest":  latest,
		}), percent)
		return []string{line, i18n.T("update.restartingWhenDone", nil)}
	}

	if state.Status == services.UpdateStatusUpdated {
		return []string{i18n.T("update.bannerUpdated", map[string]any{
			"current": current,
			"latest":  latest,
		})}
	}

	if state.Status == services.UpdateStatusError {
		reason := ""
		if state.Error != nil {
			reason = state.Error.Error()
		}
		if reason == "" {
			reason = state.Message
		}
		if reason == "" {
			reason = i18n.T("update.failed", nil)
		}
		return []string{i18n.T("update.bannerFailed", map[string]any{"reason": reason})}
	}

	return nil
}
