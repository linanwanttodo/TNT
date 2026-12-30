// 状态行：思考/响应进行中的单行状态、括号内的耗时与轮次用量、停滞检测。
//
// 来源：extensions/cli/src/ui/components/ActionStatus.tsx
package components

import (
	"fmt"
	"math"
	"os"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// The counter stays hidden until a turn has run this long.
const ShowTokenCountAfterMs = 30_000

// No new output for this long turns the spinner and message red.
const StallThresholdMs = 3_000

// How often the stall clock samples; the spinner paints independently.
const statusClockMs = 500

// TurnProgress 是一次用户回合到目前为止的进度（对应 useTurnProgress 的返回值）。
type TurnProgress struct {
	ToolCalls    int
	Steps        int
	InputTokens  int
	OutputTokens int
	CacheRate    *float64
	Cost         float64
}

// ShouldShowTokenCount 判断是否展示 token 计数。
//
// A short turn is still finding its shape; the token count would only be noise.
// 当前实现只要流产出过 token 就展示（与 TS 一致）。
func ShouldShowTokenCount(elapsedMs int64, verbose bool, tokenCount *int) bool {
	return tokenCount != nil && *tokenCount > 0
}

// IsOutputStalled 判断输出是否停滞；有活动工具时不判停滞。
func IsOutputStalled(now, lastOutputAt int64, tokenCount *int, hasActiveTools bool) bool {
	if hasActiveTools || tokenCount == nil {
		return false
	}
	return now-lastOutputAt >= StallThresholdMs
}

// StatusColors 返回停滞时变红的 message/spinner 颜色；否则保持调用方颜色。
func StatusColors(stalled bool, messageColor, loadingColor string) (string, string) {
	if stalled {
		return "red", "red"
	}
	return messageColor, loadingColor
}

// TurnConsumptionLabel 是本轮消耗组：输入、输出与缓存命中率。
// A narrow terminal keeps only the output count, because the row cannot wrap
// without moving the composer.
func TurnConsumptionLabel(progress *TurnProgress, compact bool, cacheLabel string) string {
	if progress == nil {
		return ""
	}
	parts := make([]string, 0, 3)
	if !compact && progress.InputTokens > 0 {
		parts = append(parts, "↑"+CompactTokenCount(progress.InputTokens))
	}
	if progress.OutputTokens > 0 {
		parts = append(parts, "↓"+CompactTokenCount(progress.OutputTokens))
	}
	if progress.CacheRate != nil && *progress.CacheRate > 0 {
		parts = append(parts, fmt.Sprintf("%s %.0f%%", cacheLabel, *progress.CacheRate*100))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " ")
}

// ActionStatusProps 是状态行渲染的全部输入。
type ActionStatusProps struct {
	Visible        bool
	StartTime      int64
	Message        string
	ShowSpinner    bool
	Color          string
	LoadingColor   string
	CancelHint     string
	AdditionalHint string
	TokenCount     *int
	TokenRate      float64
	TurnProgress   *TurnProgress
	Verbose        bool
	HasActiveTools bool
	// LastOutputAt 是最近一次输出时间（毫秒）；nil 时按开始时间算。
	LastOutputAt *int64
	Columns      int
}

// RenderActionStatus 渲染状态行；不可见时返回空串。
func RenderActionStatus(props ActionStatusProps, now int64) string {
	if !props.Visible {
		return ""
	}
	color := props.Color
	if color == "" {
		color = "dim"
	}
	lastOutputAt := props.StartTime
	if props.LastOutputAt != nil {
		lastOutputAt = *props.LastOutputAt
	}
	stalled := IsOutputStalled(now, lastOutputAt, props.TokenCount, props.HasActiveTools)
	// The status row keeps the theme's calm accent while it thinks. A long
	// round is reported by the timer in the bracket, not by painting the row
	// red: red reads as an error where nothing has failed.
	messageColor := compDefaultTheme.Accent
	spinnerColor := compDefaultTheme.Accent
	if stalled {
		messageColor = color
	}

	tokenLabel := ""
	if ShouldShowTokenCount(now-props.StartTime, props.Verbose, props.TokenCount) {
		count := 0
		if props.TokenCount != nil {
			count = *props.TokenCount
		}
		tokenLabel = fmt.Sprintf("↓ %s tokens", CompactTokenCount(count))
	}
	speedLabel := ""
	if props.TokenRate > 0 {
		speedLabel = fmt.Sprintf("~%.0f tok/s", math.Round(props.TokenRate))
	}
	consumptionLabel := TurnConsumptionLabel(props.TurnProgress, props.Columns < 100, i18n.T("status.cache", nil))
	toolLabel := ""
	if props.TurnProgress != nil && props.TurnProgress.ToolCalls > 0 {
		toolLabel = fmt.Sprintf("%d %s", props.TurnProgress.ToolCalls, i18n.T("status.tools", nil))
	}
	stepLabel := ""
	if props.TurnProgress != nil && props.TurnProgress.Steps > 0 {
		stepLabel = fmt.Sprintf("%d %s", props.TurnProgress.Steps, i18n.T("status.steps", nil))
	}
	tokenGroup := consumptionLabel
	if tokenGroup == "" {
		tokenGroup = tokenLabel
	}

	parts := make([]string, 0, 3)
	if props.ShowSpinner {
		frames := compSymbols().Spinner
		frame := "⠋"
		if len(frames) > 0 {
			frame = frames[0]
		}
		parts = append(parts, compStyle(frame, spinnerColor, "", false, false, false, false, false))
	}
	parts = append(parts, compStyle(compSanitizeTerminalText(props.Message), messageColor, "", false, true, false, false, false))
	if props.CancelHint != "" || tokenGroup != "" || props.AdditionalHint != "" {
		inner := make([]string, 0, 8)
		if props.CancelHint != "" {
			inner = append(inner, compSanitizeTerminalText(props.CancelHint)+",")
		}
		if props.StartTime > 0 || now > 0 {
			elapsed := now - props.StartTime
			if elapsed < 0 {
				elapsed = 0
			}
			inner = append(inner, compFormatDuration(elapsed))
		}
		if speedLabel != "" {
			inner = append(inner, "·", speedLabel)
		}
		if toolLabel != "" {
			inner = append(inner, "·", toolLabel)
		}
		if stepLabel != "" {
			inner = append(inner, "·", stepLabel)
		}
		if tokenGroup != "" {
			inner = append(inner, "·", tokenGroup)
		}
		if props.AdditionalHint != "" {
			inner = append(inner, "·", compSanitizeTerminalText(props.AdditionalHint))
		}
		parts = append(parts, compStyle("( "+strings.Join(inner, " ")+" )", "dim", "", false, false, false, false, false))
	}
	return " " + strings.Join(parts, " ")
}

// ===== 本子批次共享的轻量主题与渲染辅助 =====
// theme/tokens、symbols、terminalTextSafety 等 19 批公共文件尚未落盘；
// 先在本包内保留与 TS 语义一致的最小实现，公共文件落盘后可整体替换。

type compTheme = Theme

var compDefaultTheme = DarkTheme

type compSymbolSet struct {
	Selected string
	Bullet   string
	Ring     string
	Check    string
	Thinking string
	Spinner  []string
}

func compSymbols() compSymbolSet {
	unicode := compSymbolSet{
		Selected: "\u276F",
		Bullet:   "\u25CF",
		Ring:     "\u25CB",
		Check:    "\u2713",
		Thinking: "\u25D0",
		Spinner: []string{
			"\u280B", "\u2819", "\u2839", "\u2838", "\u283C",
			"\u2834", "\u2826", "\u2827", "\u2807", "\u280F",
		},
	}
	switch strings.ToLower(strings.TrimSpace(compEnv("TNT_SYMBOLS"))) {
	case "ascii":
		return compSymbolSet{Selected: ">", Bullet: "*", Ring: "o", Check: "v", Thinking: "~", Spinner: []string{"|", "/", "-", "\\"}}
	case "nerd":
		return compSymbolSet{
			Selected: "\uF054",
			Bullet:   "\uF111",
			Ring:     "\uF10C",
			Check:    "\uF00C",
			Thinking: "\uF042",
			Spinner:  unicode.Spinner,
		}
	default:
		return unicode
	}
}

// compFilledDot 与 claudeFilledDot 一致：macOS 用直纹圆，其余平台用实心圆。
func compFilledDot() string {
	return "\u25CF"
}

// compStyle 把 Ink 的 Text 属性映射到 lipgloss 样式。
func compStyle(text, fg, bg string, bold, italic, underline, strikethrough, dim bool) string {
	if text == "" {
		return ""
	}
	if fg == "" && bg == "" && !bold && !italic && !underline && !strikethrough && !dim {
		return text
	}
	style := lipgloss.NewStyle()
	if fg != "" {
		style = style.Foreground(lipgloss.Color(fg))
	}
	if bg != "" {
		style = style.Background(lipgloss.Color(bg))
	}
	if bold {
		style = style.Bold(true)
	}
	if italic {
		style = style.Italic(true)
	}
	if underline {
		style = style.Underline(true)
	}
	if strikethrough {
		style = style.Strikethrough(true)
	}
	if dim {
		style = style.Faint(true)
	}
	return style.Render(text)
}

// compSanitizeTerminalText 去掉会操纵终端的控制序列（使用 ui/utils 的公共实现）。
func compSanitizeTerminalText(text string) string {
	return uiutils.SanitizeTerminalText(text)
}

// compFormatDuration 与 utils/formatDuration.ts 一致（使用 ui/utils 的公共实现）。
func compFormatDuration(ms int64) string {
	return uiutils.FormatDuration(float64(ms))
}

// CompactTokenCount：`18200` → `18.2k`，`200000` → `200k`（使用 ui/utils 的公共实现）。
func CompactTokenCount(count int) string {
	return uiutils.CompactTokenCount(count)
}

// FormatCostAmount：`$0.31` 两位起，低于一分时四位（使用 ui/utils 的公共实现）。
func FormatCostAmount(cost float64) string {
	return uiutils.FormatCostAmount(cost)
}

func compRunewidth(text string) int {
	return runewidth.StringWidth(text)
}

// compTruncateWidth 把文本按显示宽度截断，超出时补 “...” 或直接截断。
func compTruncateWidth(text string, width int) string {
	if width <= 0 {
		return ""
	}
	if compRunewidth(text) <= width {
		return text
	}
	var out strings.Builder
	used := 0
	for _, r := range text {
		rw := runewidth.RuneWidth(r)
		if used+rw > width {
			break
		}
		out.WriteRune(r)
		used += rw
	}
	return out.String()
}

func compRuneLen(text string) int { return utf8.RuneCountInString(text) }

func compEnv(name string) string {
	return os.Getenv(name)
}
