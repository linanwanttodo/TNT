// 自动主题的终端外观探测：先用零 I/O 的 COLORFGBG，否则用 OSC 11 询问终端背景色；
// 两者都答不上来时回退深色主题。
//
// 来源：extensions/cli/src/ui/theme/terminalAppearance.ts
package theme

import (
	"io"
	"math"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	oscBackgroundQuery   = "\x1b]11;?\x1b\\"
	oscResponseTimeoutMs = 250
	osc11ColorPattern    = `\x1b\]11;rgb:([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})/([0-9a-fA-F]{1,4})`
)

var osc11ColorRegex = regexp.MustCompile(osc11ColorPattern)

// RGB 是一个颜色分量（0-255）。
type RGB struct {
	R int
	G int
	B int
}

// Rgb 是 TS 接口名 Rgb 的别名。
type Rgb = RGB

// ProbeStreams 是探测所需的最小流集合。
// TS 用 EventEmitter + isTTY/setRawMode；Go 侧用 io.Reader 与可选的原始终端钩子。
type ProbeStreams struct {
	Stdin      io.Reader
	Stdout     io.Writer
	IsTTY      bool
	IsRaw      bool
	SetRawMode func(mode bool) error
}

// ParseOsc11Color 解析 OSC 11 应答：ESC]11;rgb:rrrr/gggg/bbbb，由 ST 或 BEL 结束。
// 每个分量是 1-4 位十六进制。
func ParseOsc11Color(chunk string) (RGB, bool) {
	match := osc11ColorRegex.FindStringSubmatch(chunk)
	if match == nil {
		return RGB{}, false
	}
	channel := func(hex string) int {
		value, _ := strconv.ParseInt(hex, 16, 64)
		max := math.Pow(16, float64(len(hex))) - 1
		return int(math.Round((float64(value) / max) * 255))
	}
	return RGB{R: channel(match[1]), G: channel(match[2]), B: channel(match[3])}, true
}

// PerceivedBrightness 返回 0-255 的感知亮度，足以区分深色与浅色。
func PerceivedBrightness(rgb RGB) float64 {
	return 0.2126*float64(rgb.R) + 0.7152*float64(rgb.G) + 0.0722*float64(rgb.B)
}

// ColorfgbgIsDark 用 COLORFGBG（fg;bg）启发式判断深色背景：
// 槽位 0-6 与 8 为深色，7 与 9-15 为浅色。变量缺失或格式不对时 ok=false。
func ColorfgbgIsDark(value string) (bool, bool) {
	if value == "" {
		return false, false
	}
	parts := strings.Split(value, ";")
	bg, err := strconv.ParseFloat(strings.TrimSpace(parts[len(parts)-1]), 64)
	if err != nil || math.IsNaN(bg) || math.IsInf(bg, 0) {
		return false, false
	}
	return bg <= 6 || bg == 8, true
}

// ProbeTerminalIsDark 做一次性的终端背景深色探测：
// 有 COLORFGBG 就用它，否则通过 OSC 11 询问终端，超时回退深色。
func ProbeTerminalIsDark(streams ProbeStreams, timeoutMs int) bool {
	if fromEnv, ok := ColorfgbgIsDark(os.Getenv("COLORFGBG")); ok {
		return fromEnv
	}
	if timeoutMs <= 0 {
		timeoutMs = oscResponseTimeoutMs
	}
	wasRaw := streams.IsRaw
	if streams.IsTTY && streams.SetRawMode != nil {
		_ = streams.SetRawMode(true)
	}
	restoreRaw := func() {
		if streams.IsTTY && streams.SetRawMode != nil {
			_ = streams.SetRawMode(wasRaw)
		}
	}
	defer restoreRaw()

	if streams.Stdout != nil {
		if _, err := streams.Stdout.Write([]byte(oscBackgroundQuery)); err != nil {
			return true
		}
	}

	result := make(chan bool, 1)
	if streams.Stdin != nil {
		go func() {
			buf := make([]byte, 1024)
			for {
				n, err := streams.Stdin.Read(buf)
				if n > 0 {
					chunk := string(buf[:n])
					rgb, ok := ParseOsc11Color(chunk)
					util.GetLogger().Debug("OSC11 reply")
					if ok {
						result <- PerceivedBrightness(rgb) < 128
						return
					}
				}
				if err != nil {
					result <- true
					return
				}
			}
		}()
	}

	select {
	case dark := <-result:
		return dark
	case <-time.After(time.Duration(timeoutMs) * time.Millisecond):
		return true
	}
}

var detectedTerminalIsDark *bool

// DetectedTerminalIsDark 返回本次会话的探测结果（ok=false 表示尚未探测）。
func DetectedTerminalIsDark() (bool, bool) {
	if detectedTerminalIsDark == nil {
		return false, false
	}
	return *detectedTerminalIsDark, true
}

// SetDetectedTerminalIsDark 固定探测结果（测试接缝）。
func SetDetectedTerminalIsDark(value *bool) {
	detectedTerminalIsDark = value
}

// NormalizeThemeChoice 把配置值解析成选项："auto" 保留为选择项（后续探测仍可改变），
// 具体名字立即解析。
func NormalizeThemeChoice(name string) string {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" || normalized == "auto" {
		return "auto"
	}
	return ResolveThemeName(normalized)
}

// ResolveThemeName 把配置的主题设置解析成主题名。
// 显式名称原样通过；auto 或未设置跟随探测结果。
func ResolveThemeName(name string) string {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" {
		normalized = "auto"
	}
	if normalized != "auto" {
		switch normalized {
		case "dark", "light", "dark-colorblind", "light-colorblind",
			"dark-ansi", "light-ansi", "tnt-dark", "tnt-light", "claude":
			return normalized
		// 旧名兼容：把历史配置里的主题名映射到新名字。
		case "tencent-dark":
			return "tnt-dark"
		case "tencent-light":
			return "tnt-light"
		}
		if strings.Contains(normalized, "light") {
			return "tnt-light"
		}
		if strings.Contains(normalized, "tencent") {
			return "tnt-dark"
		}
		// 本构建没有配色但可能是用户放在 home 下的主题文件；getTheme 会读取它，否则回退 dark。
		if _, err := os.Stat(ThemeFileFor(normalized)); err == nil {
			return normalized
		}
		return "dark"
	}
	if detectedTerminalIsDark != nil && !*detectedTerminalIsDark {
		return "light"
	}
	return "dark"
}
