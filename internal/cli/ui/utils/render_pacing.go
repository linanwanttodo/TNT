// 流式文本帧的自适应节流：内容帧间隔取最近几次渲染耗时中位数的两倍，长回答时不占用 CPU。
// 来源：extensions/cli/src/ui/utils/renderPacing.ts
package utils

import (
	"math"
	"sort"
	"sync"
)

const sampleLimit = 5

// StreamRenderMinIntervalMs / StreamRenderMaxIntervalMs 是帧间隔的下界与上界（毫秒）。
const (
	StreamRenderMinIntervalMs = 60
	StreamRenderMaxIntervalMs = 250
)

var (
	renderPacingMu    sync.Mutex
	renderSamples     []float64
	streamingRenderOn bool
)

// SetStreamingRenderActive 切换流式渲染状态；停止时清空采样，避免上一轮的慢帧影响下一轮。
func SetStreamingRenderActive(active bool) {
	renderPacingMu.Lock()
	defer renderPacingMu.Unlock()
	if streamingRenderOn == active {
		return
	}
	streamingRenderOn = active
	if !active {
		renderSamples = nil
	}
}

// RecordRenderTime 记录一次内容帧渲染耗时（毫秒）；只在流式渲染期间、有限且非负时采样。
func RecordRenderTime(ms float64) {
	renderPacingMu.Lock()
	defer renderPacingMu.Unlock()
	if !streamingRenderOn || math.IsNaN(ms) || math.IsInf(ms, 0) || ms < 0 {
		return
	}
	renderSamples = append(renderSamples, ms)
	if len(renderSamples) > sampleLimit {
		renderSamples = renderSamples[1:]
	}
}

// StreamRenderIntervalMs 返回当前帧间隔；样本不足 3 个时保持基准间隔。
func StreamRenderIntervalMs(base ...float64) float64 {
	baseInterval := float64(StreamRenderMinIntervalMs)
	if len(base) > 0 {
		baseInterval = base[0]
	}

	renderPacingMu.Lock()
	defer renderPacingMu.Unlock()
	if len(renderSamples) < 3 {
		return baseInterval
	}
	sorted := append([]float64(nil), renderSamples...)
	sort.Float64s(sorted)
	median := sorted[len(sorted)/2]
	interval := math.Ceil(median * 2)
	if interval > StreamRenderMaxIntervalMs {
		interval = StreamRenderMaxIntervalMs
	}
	return math.Max(baseInterval, interval)
}

// ResetRenderPacing 清空采样并关闭流式渲染状态（测试与卸载时使用）。
func ResetRenderPacing() {
	renderPacingMu.Lock()
	defer renderPacingMu.Unlock()
	renderSamples = nil
	streamingRenderOn = false
}
