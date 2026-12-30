// 流式回答逐字揭示：默认关闭，仅在 TNT_STREAM_REVEAL=1 时启用；
// 每次揭示的步长随模型领先量增长，避免固定单字符在快速流下变成新的延迟。
//
// 来源：extensions/cli/src/ui/streamReveal.ts
package ui

import "os"

// RevealTickMs 是揭示节拍（毫秒）。
const RevealTickMs = 33

// RevealMaxChars 超过该字符数后不再逐拍切片重绘。
const RevealMaxChars = 8000

// RevealEnabled 报告是否启用了流式揭示；env 为 nil 时读取进程环境。
func RevealEnabled(env map[string]string) bool {
	if env == nil {
		return os.Getenv("TNT_STREAM_REVEAL") == "1"
	}
	return env["TNT_STREAM_REVEAL"] == "1"
}

// NextRevealLength 计算下一帧应显示的长度。
func NextRevealLength(shown, available, elapsedMs int) int {
	if available <= shown {
		return available
	}
	pending := available - shown
	perTick := (pending + 7) / 8
	if perTick < 1 {
		perTick = 1
	}
	ticks := (elapsedMs + RevealTickMs - 1) / RevealTickMs
	if ticks < 1 {
		ticks = 1
	}
	next := shown + perTick*ticks
	if next > available {
		next = available
	}
	return next
}

// RevealedText 是 useRevealedText 的纯函数部分：本帧应绘制的文本。
// text 为 nil 时返回 nil；关闭或超长时整段返回。
func RevealedText(text *string, shown int, enabled bool) *string {
	if text == nil {
		return nil
	}
	if !enabled || len([]rune(*text)) > RevealMaxChars {
		return text
	}
	runes := []rune(*text)
	if shown > len(runes) {
		shown = len(runes)
	}
	out := string(runes[:shown])
	return &out
}
