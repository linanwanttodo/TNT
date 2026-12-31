// 把鼠标滚轮事件换算成滚动行数：终端自身不加速滚轮时按速度加速。
// 来源：extensions/cli/src/ui/utils/wheelScroll.ts
package utils

import (
	"math"
	"os"
	"runtime"
)

// WheelScrollLines 对应 TS 的 number | "auto"。
type WheelScrollLines struct {
	// Auto 为 true 时按速度加速；否则固定为 Lines 行（至少 1 行）。
	Auto  bool
	Lines float64
}

// WheelScrollAuto 返回 "auto" 配置。
func WheelScrollAuto() WheelScrollLines { return WheelScrollLines{Auto: true} }

// WheelScrollFixed 返回固定行数配置。
func WheelScrollFixed(lines float64) WheelScrollLines {
	return WheelScrollLines{Auto: false, Lines: lines}
}

// 间隔小于此值属于同一物理档位的高分辨率输入：每次一行，不加速。
const burstGapMs = 5

// 超过此值的停顿结束一次滚动手势。
const gestureGapMs = 200

// 平均间隔等于此值时映射为每次一行。
const referenceGapMs = 100
const maxAutoLines = 6

// terminalAcceleratesWheel 判断终端是否已经自行加速滚轮（本地 macOS 终端如此）。
func terminalAcceleratesWheel() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		if _, ok := os.LookupEnv(key); ok {
			return false
		}
	}
	return true
}

// WheelScrollAccelerator 按事件间隔与方向把滚轮事件换算成行数。
type WheelScrollAccelerator struct {
	lines         WheelScrollLines
	lastTime      float64
	lastDirection int
	averageGap    float64
	carry         float64
	accelerate    bool
	hasAverageGap bool
}

// NewWheelScrollAccelerator 创建加速器；lines 省略时为 auto，
// accelerate 省略时按终端能力决定（终端已加速则不再加速）。
func NewWheelScrollAccelerator(lines WheelScrollLines, accelerate ...bool) *WheelScrollAccelerator {
	acc := !terminalAcceleratesWheel()
	if len(accelerate) > 0 {
		acc = accelerate[0]
	}
	return &WheelScrollAccelerator{
		lines:      lines,
		accelerate: acc,
		lastTime:   math.Inf(-1),
	}
}

// SetLines 修改行数配置并重置加速状态。
func (w *WheelScrollAccelerator) SetLines(lines WheelScrollLines) {
	w.lines = lines
	w.reset()
}

// Next 返回 direction（-1 向上，1 向下）在 now（毫秒）时刻这次事件应滚动的行数，至少 1 行。
func (w *WheelScrollAccelerator) Next(direction int, now float64) int {
	if !w.lines.Auto {
		if math.IsNaN(w.lines.Lines) || math.IsInf(w.lines.Lines, 0) {
			return 1
		}
		return int(math.Max(1, math.Floor(w.lines.Lines)))
	}

	if !w.accelerate {
		return 1
	}

	gap := now - w.lastTime
	sameGesture := direction == w.lastDirection && gap <= gestureGapMs
	w.lastTime = now
	w.lastDirection = direction

	if !sameGesture {
		w.hasAverageGap = false
		w.carry = 0
		return 1
	}

	if gap < burstGapMs {
		return 1
	}

	if !w.hasAverageGap {
		w.averageGap = gap
		w.hasAverageGap = true
	} else {
		w.averageGap = (w.averageGap + gap) / 2
	}
	rows := math.Min(maxAutoLines, math.Max(1, referenceGapMs/w.averageGap)) + w.carry
	whole := math.Floor(rows)
	w.carry = rows - whole
	return int(whole)
}

func (w *WheelScrollAccelerator) reset() {
	w.lastTime = math.Inf(-1)
	w.lastDirection = 0
	w.hasAverageGap = false
	w.averageGap = 0
	w.carry = 0
}
