// 资源调试条：verbose 模式下展示内存、堆、CPU、事件循环滞后与运行时长；
// 详情视图展示当前/峰值/平均占用。
//
// 来源：extensions/cli/src/ui/components/ResourceDebugBar.tsx
package components

import (
	"fmt"
	"math"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// DebugFormatBytes 按 MB/KB 格式化字节数。
func DebugFormatBytes(bytes float64) string {
	mb := bytes / 1024 / 1024
	if mb >= 1 {
		return fmt.Sprintf("%.1fMB", mb)
	}
	return fmt.Sprintf("%.1fKB", bytes/1024)
}

// DebugFormatPercent 四舍五入为整数百分比。
func DebugFormatPercent(percent float64) string {
	return fmt.Sprintf("%.0f%%", math.Round(percent))
}

// DebugFormatTime 毫秒小于 1s 显示 ms，否则显示一位小数的秒。
func DebugFormatTime(ms float64) string {
	if ms < 1000 {
		return fmt.Sprintf("%.0fms", math.Round(ms))
	}
	return fmt.Sprintf("%.1fs", ms/1000)
}

func debugColor(percent float64) string {
	if percent > 80 {
		return "red"
	}
	if percent > 60 {
		return compDefaultTheme.Status.Warning
	}
	return "green"
}

// ResourceDebugBarProps 是资源调试条的渲染属性。
type ResourceDebugBarProps struct {
	Usage   *coreservices.ResourceUsage
	Visible bool
	IsError bool
}

// RenderResourceDebugBar 渲染资源调试条；不可见时返回空串。
func RenderResourceDebugBar(props ResourceDebugBarProps) string {
	if !props.Visible {
		return ""
	}
	theme := compDefaultTheme
	if props.IsError {
		return " " + compStyle(i18n.T("debug.resourceError", nil), "red", "", false, false, false, false, false) + " "
	}
	if props.Usage == nil {
		return ""
	}
	usage := props.Usage
	memoryPercent := 0.0
	if usage.System.TotalMemory > 0 {
		memoryPercent = float64(usage.Memory.RSS) / float64(usage.System.TotalMemory) * 100
	}
	cpuPercent := 0.0
	if usage.CPU.Percent != nil {
		cpuPercent = *usage.CPU.Percent
	}
	heapPercent := 0.0
	if usage.Memory.HeapTotal > 0 {
		heapPercent = float64(usage.Memory.HeapUsed) / float64(usage.Memory.HeapTotal) * 100
	}
	eventLoopColor := "green"
	if usage.EventLoop.Lag > 100 {
		eventLoopColor = "red"
	} else if usage.EventLoop.Lag > 50 {
		eventLoopColor = theme.Status.Warning
	}

	parts := make([]string, 0, 12)
	gray := func(text string) string { return compStyle(text, "gray", "", false, false, false, false, false) }
	sep := gray(" | ")
	parts = append(parts, gray(i18n.T("debug.label", nil)))
	parts = append(parts, compStyle("MEM: "+DebugFormatBytes(float64(usage.Memory.RSS)), debugColor(memoryPercent), "", false, false, false, false, false))
	parts = append(parts, sep)
	parts = append(parts, gray(i18n.T("debug.heap", map[string]any{"percent": DebugFormatPercent(heapPercent)})))
	parts = append(parts, sep)
	parts = append(parts, compStyle("CPU: "+DebugFormatPercent(cpuPercent), debugColor(cpuPercent), "", false, false, false, false, false))
	parts = append(parts, sep)
	parts = append(parts, compStyle("LAG: "+DebugFormatTime(usage.EventLoop.Lag), eventLoopColor, "", false, false, false, false, false))
	if usage.FileDescriptors != nil {
		parts = append(parts, sep)
		parts = append(parts, gray(fmt.Sprintf("FD: %d", *usage.FileDescriptors)))
	}
	parts = append(parts, sep)
	parts = append(parts, gray("UP: "+DebugFormatTime(usage.System.Uptime*1000)))
	return " " + strings.Join(parts, "") + " "
}

// ResourceDebugDetailsProps 是资源详情视图属性。
type ResourceDebugDetailsProps struct {
	Visible bool
	Summary *coreservices.ResourceSummary
}

// RenderResourceDebugDetails 渲染资源使用汇总框。
func RenderResourceDebugDetails(props ResourceDebugDetailsProps) string {
	if !props.Visible || props.Summary == nil {
		return ""
	}
	summary := props.Summary
	currentCPU := 0.0
	if summary.Current.CPU.Percent != nil {
		currentCPU = *summary.Current.CPU.Percent
	}
	lines := []string{
		compStyle(i18n.T("debug.resourceUsageSummary", nil), "cyan", "", true, false, false, false, false),
		"",
		compStyle(i18n.T("debug.current", nil), "gray", "", false, false, false, false, false) +
			fmt.Sprintf("%s mem, %s cpu", DebugFormatBytes(float64(summary.Current.Memory.RSS)), DebugFormatPercent(currentCPU)),
		compStyle(i18n.T("debug.peak", nil), "gray", "", false, false, false, false, false) +
			fmt.Sprintf("%s mem, %s cpu", DebugFormatBytes(float64(summary.Peak.Memory)), DebugFormatPercent(summary.Peak.CPU)),
		compStyle(i18n.T("debug.average", nil), "gray", "", false, false, false, false, false) +
			fmt.Sprintf("%s mem, %s cpu", DebugFormatBytes(summary.Average.Memory), DebugFormatPercent(summary.Average.CPU)),
	}
	return strings.Join(lines, "\n")
}
