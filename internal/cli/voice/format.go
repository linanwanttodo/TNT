// 语音输入界面的文本格式化：实时音量条与录音计时。
//
// 来源：extensions/cli/src/voice/format.ts
package voice

import (
	"fmt"
	"math"
	"strings"
)

const waveGlyphs = " .:-=+*#@"

// WaveformBars 把最近的输入电平映射成一段短 ASCII 电平条。
func WaveformBars(levels []float64, width ...int) string {
	barWidth := 12
	if len(width) > 0 {
		barWidth = width[0]
	}
	recent := levels
	if len(recent) > barWidth {
		recent = recent[len(recent)-barWidth:]
	}
	padded := make([]float64, 0, barWidth)
	for i := len(recent); i < barWidth; i++ {
		padded = append(padded, 0)
	}
	padded = append(padded, recent...)
	var builder strings.Builder
	for _, level := range padded {
		clamped := math.Max(0, math.Min(1, level))
		index := int(math.Floor(clamped * float64(len(waveGlyphs))))
		if index > len(waveGlyphs)-1 {
			index = len(waveGlyphs) - 1
		}
		builder.WriteByte(waveGlyphs[index])
	}
	return builder.String()
}

// FormatVoiceElapsed 把录音秒数格式化为 0:07 形式。
func FormatVoiceElapsed(seconds float64) string {
	whole := int(math.Max(0, math.Floor(seconds)))
	minutes := whole / 60
	return fmt.Sprintf("%d:%02d", minutes, whole%60)
}
