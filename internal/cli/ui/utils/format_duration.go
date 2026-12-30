// 时长格式化：一分钟内显示 `0.1s`，随后 `1m 30s`，再长 `1h 2m 3s`。
//
// 来源：extensions/cli/src/ui/utils/formatDuration.ts
package utils

import (
	"fmt"
	"math"
)

// FormatDuration 把毫秒数格式化为人类可读时长。
func FormatDuration(ms float64) string {
	seconds := math.Max(0, ms) / 1000
	if seconds < 60 {
		return fmt.Sprintf("%.1fs", seconds)
	}

	totalSeconds := math.Floor(seconds)
	minutes := math.Floor(totalSeconds / 60)
	remainder := int(totalSeconds) % 60
	if minutes < 60 {
		return fmt.Sprintf("%dm %ds", int(minutes), remainder)
	}

	return fmt.Sprintf("%dh %dm %ds", int(math.Floor(minutes/60)), int(minutes)%60, remainder)
}
