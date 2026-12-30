// 计时器文本：每秒刷新一次已用时长并格式化为 mm:ss。
// TS 版是 Ink 组件，Go 版把时间计算与渲染拆开，便于测试。
//
// 来源：extensions/cli/src/ui/Timer.tsx
package ui

import (
	"fmt"
	"time"
)

// Timer 保存开始时间与文字颜色。
type Timer struct {
	StartTime time.Time
	Color     string
}

// NewTimer 创建计时器，颜色默认 "dim"（与 TS 默认值一致）。
func NewTimer(startTime time.Time, color ...string) *Timer {
	c := "dim"
	if len(color) > 0 && color[0] != "" {
		c = color[0]
	}
	return &Timer{StartTime: startTime, Color: c}
}

// Elapsed 返回已过去的整秒数。
func (t *Timer) Elapsed(now time.Time) int {
	elapsedMs := now.Sub(t.StartTime).Milliseconds()
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	return int(elapsedMs / 1000)
}

// Render 返回当前应展示的时长文本。
func (t *Timer) Render(now time.Time) string {
	return formatDuration(t.Elapsed(now) * 1000)
}

// formatDuration 把毫秒格式化为可读时长：一分钟内 `0.1s`，然后 `1m 30s`、`1h 2m 3s`。
func formatDuration(ms int) string {
	if ms < 0 {
		ms = 0
	}
	seconds := float64(ms) / 1000
	if seconds < 60 {
		return fmt.Sprintf("%.1fs", seconds)
	}
	totalSeconds := int(seconds)
	minutes := totalSeconds / 60
	remainder := totalSeconds % 60
	if minutes < 60 {
		return fmt.Sprintf("%dm %ds", minutes, remainder)
	}
	return fmt.Sprintf("%dh %dm %ds", minutes/60, minutes%60, remainder)
}
