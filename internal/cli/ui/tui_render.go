// 主屏渲染层：主题令牌、消息块过滤与输入区的 ANSI 样式。
// 所有颜色都从主题 token 取，颜色在非终端输出（测试）里由 lipgloss 自动降级为纯文本。
//
// 来源：extensions/cli/src/ui/TUIChat.tsx、components/MemoizedMessage.tsx、
// components/ThinkingMessage.tsx、components/ComposerFooter（UserInput.tsx）、
// components/TextInput.tsx 与 utils/borderLine.ts
package ui

import (
	"os"
	"regexp"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/ui/selection"
	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

var tuiReminderBlockRe = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>\s*`)

// tuiTheme 读取当前主题：实时预览 > TNT_THEME > 持久化的设置 > config.yaml 的 theme，
// 都未设置时按终端深浅探测走 auto。每帧渲染会调用多次，按输入版本缓存结果。
var (
	tuiThemeMu       sync.Mutex
	tuiThemeCached   theme.Theme
	tuiThemeKey      tuiThemeCacheKey
	tuiThemeReady    bool
	tuiThemePreview  string
	tuiThemePreviewM sync.Mutex
)

type tuiThemeCacheKey struct {
	env        string
	preview    string
	version    uint64
	config     string
	detected   bool
	detectedOK bool
}

// SetThemePreview 设置主题选择器的实时预览主题名；空串表示清除预览。
func SetThemePreview(name string) {
	tuiThemePreviewM.Lock()
	tuiThemePreview = name
	tuiThemePreviewM.Unlock()
}

func tuiThemePreviewValue() string {
	tuiThemePreviewM.Lock()
	defer tuiThemePreviewM.Unlock()
	return tuiThemePreview
}

// tuiPersistedTheme 按设置写入版本缓存持久化主题，避免每帧多次读盘解析设置文件。
var (
	tuiPersistedThemeMu  sync.Mutex
	tuiPersistedThemeRev uint64
	tuiPersistedThemeVal string
	tuiPersistedThemeSet bool
)

func tuiPersistedTheme() string {
	rev := settings.Revision()
	tuiPersistedThemeMu.Lock()
	defer tuiPersistedThemeMu.Unlock()
	if !tuiPersistedThemeSet || tuiPersistedThemeRev != rev {
		tuiPersistedThemeVal = strings.TrimSpace(ReadPersistedTheme())
		tuiPersistedThemeRev = rev
		tuiPersistedThemeSet = true
	}
	return tuiPersistedThemeVal
}

func tuiThemeConfigured() string {
	name := strings.TrimSpace(os.Getenv("TNT_THEME"))
	if name == "" {
		name = tuiPersistedTheme()
	}
	if name == "" {
		if state := services.Services.Config.GetState(); state.Config != nil {
			name = strings.TrimSpace(state.Config.Theme)
		}
	}
	return name
}

func tuiTheme() theme.Theme {
	preview := tuiThemePreviewValue()
	detected, detectedOK := theme.DetectedTerminalIsDark()
	configured := tuiThemeConfigured()
	key := tuiThemeCacheKey{
		env:        configured,
		preview:    preview,
		version:    settings.Revision(),
		config:     configured,
		detected:   detected,
		detectedOK: detectedOK,
	}
	tuiThemeMu.Lock()
	defer tuiThemeMu.Unlock()
	if tuiThemeReady && tuiThemeKey == key {
		return tuiThemeCached
	}
	active := preview
	if active == "" {
		active = configured
	}
	tuiThemeCached = resolveTUITheme(active)
	tuiThemeKey = key
	tuiThemeReady = true
	return tuiThemeCached
}

// tuiBaseTheme 读取忽略实时预览的已生效主题；选择器自身用它着色，
// 避免预览浅色主题时整套文字在深色终端上变成不可读的深色。
func tuiBaseTheme() theme.Theme {
	return resolveTUITheme(tuiThemeConfigured())
}

func resolveTUITheme(name string) theme.Theme {
	choice := theme.NormalizeThemeChoice(name)
	if choice == "auto" {
		choice = theme.ResolveThemeName("auto")
	}
	return theme.GetTheme(choice)
}

// markdownSyntaxTheme 把主题里的语法配色转成 Markdown 渲染器使用的结构。
// currentUIThemeTokens 把当前主题投影成旧组件使用的轻量令牌结构。
func currentUIThemeTokens() uiThemeTokens {
	th := tuiBaseTheme()
	return uiThemeTokens{
		TextPrimary:   th.Text.Primary,
		TextSecondary: th.Text.Secondary,
		TextSubtle:    th.Text.Subtle,
		StatusSuccess: th.Status.Success,
		StatusError:   th.Status.Error,
		StatusWarning: th.Status.Warning,
		BorderDefault: th.Border.Default,
		BorderFocus:   th.Border.Focus,
		Accent:        th.Accent,
		ClaudeShimmer: th.ClaudeShimmer,
		DiffAddBg:     th.Diff.AddBackground,
		DiffAddText:   th.Diff.AddText,
		DiffDelBg:     th.Diff.DelBackground,
		DiffDelText:   th.Diff.DelText,
		DiffContext:   th.Diff.ContextText,
		DiffGutter:    th.Diff.GutterText,
		DiffHunkBg:    th.Diff.HunkBackground,
		DiffHunkText:  th.Diff.HunkText,
		SyntaxDefault: th.Syntax.Default,
	}
}

func markdownSyntaxTheme(th theme.Theme) *MarkdownSyntaxTheme {
	syntax := SyntaxHighlighterTheme(th.Syntax)
	return &syntax
}

// tuiStripReminders 去掉 harness 注入的 <system-reminder> 块；这些内容只属于模型上下文。
func tuiStripReminders(text string) string {
	if !strings.Contains(text, "<system-reminder>") {
		return text
	}
	return tuiReminderBlockRe.ReplaceAllString(text, "")
}

// tuiStyle 按 Ink Text 属性渲染一段文本；非终端环境下退化为纯文本。
func tuiStyle(text, color string, bold, italic, dim bool) string {
	return uiStyle(text, color, "", bold, italic, false, false, dim)
}

// tuiReverse 渲染终端光标格（反显）。
func tuiReverse(text string) string {
	if text == "" || !uiColorsEnabled {
		return text
	}
	return lipgloss.NewStyle().Reverse(true).Render(text)
}

// tuiPadBetween 把左右两组文本铺满一行，中间留出弹性空白（对应 TS 的 space-between）。
func tuiPadBetween(left, right string, width int) string {
	if width <= 0 {
		return left + "  " + right
	}
	gap := width - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return left + " " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

// tuiCenterStyled 居中渲染带样式的单行文本，宽度按纯文本计算。
func tuiCenterStyled(text, color string, width int, bold bool) string {
	padding := (width - lipgloss.Width(text)) / 2
	if padding < 0 {
		padding = 0
	}
	return strings.Repeat(" ", padding) + tuiStyle(text, color, bold, false, false)
}

// tuiComposerRule 是输入框上下两条横线；聚焦时用 accent，失焦用静边框色。
func tuiComposerRule(th theme.Theme, width int, focused bool) string {
	if width < 1 {
		width = 1
	}
	color := th.Border.Default
	if focused {
		color = th.Accent
	}
	return tuiStyle(strings.Repeat("─", width), color, false, false, false)
}

// tuiFullComposerRule 在全量模式下把 "Full" 徽标居中嵌进输入框顶部规则线。
func tuiFullComposerRule(th theme.Theme, width int, focused bool) string {
	if width < 1 {
		width = 1
	}
	color := th.Border.Default
	if focused {
		color = th.Accent
	}
	label := " " + i18n.T("mode.full", nil) + " "
	labelWidth := compRunewidth(label)
	if labelWidth >= width {
		return tuiStyle(strings.Repeat("─", width), color, false, false, false)
	}
	left := (width - labelWidth) / 2
	right := width - labelWidth - left
	return tuiStyle(strings.Repeat("─", left), color, false, false, false) +
		tuiStyle(label, th.Accent, true, false, false) +
		tuiStyle(strings.Repeat("─", right), color, false, false, false)
}

// tuiPlaceholder 是输入框的幽灵文字：暗色 secondary，不带高亮。
func tuiPlaceholder(th theme.Theme, text string) string {
	return tuiStyle(text, th.Text.Secondary, false, false, true)
}

// tuiInputLine 渲染一行带光标的输入文本；光标用反显格表示。
func tuiInputLine(th theme.Theme, text string, cursor int) string {
	runes := []rune(text)
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(runes) {
		cursor = len(runes)
	}
	before := string(runes[:cursor])
	if cursor < len(runes) {
		return before + tuiReverse(string(runes[cursor])) + string(runes[cursor+1:])
	}
	return before + tuiReverse(" ")
}

// tuiInputLineStyled 渲染一行输入文本：光标反显，选中的字符使用选区配色。
func tuiInputLineStyled(th theme.Theme, text string, cursor int, showCursor bool, sel *selection.VisualLineSelection, colors selection.SelectionColors) string {
	runes := []rune(text)
	if cursor < 0 {
		cursor = 0
	}
	// 以 / 开头的命令 token 用主题强调色（淡蓝），和普通输入文字区分开。
	commandEnd := -1
	if len(runes) > 0 && runes[0] == '/' {
		commandEnd = 0
		for commandEnd < len(runes) && runes[commandEnd] != ' ' && runes[commandEnd] != '\t' {
			commandEnd++
		}
	}
	var out strings.Builder
	for index, r := range runes {
		selected := sel != nil && index >= sel.Start && index < sel.End
		chunk := string(r)
		switch {
		case showCursor && index == cursor:
			if !uiColorsEnabled {
				out.WriteString(chunk)
				break
			}
			style := lipgloss.NewStyle().Reverse(true)
			if selected {
				style = style.Foreground(lipgloss.Color(colors.Foreground)).Background(lipgloss.Color(colors.Background))
			}
			out.WriteString(style.Render(chunk))
		case selected:
			out.WriteString(uiStyle(chunk, colors.Foreground, colors.Background, false, false, false, false, false))
		default:
			color := th.Text.Primary
			if index < commandEnd {
				color = th.Accent
			}
			out.WriteString(tuiStyle(chunk, color, false, false, false))
		}
	}
	if showCursor && cursor >= len(runes) {
		out.WriteString(tuiReverse(" "))
	}
	return out.String()
}

// tuiFoldedReasoningLabel 返回思考块折叠时的提示文案。
func tuiFoldedReasoningLabel(streaming bool) string {
	if streaming {
		return i18n.T("ui.reasoningFolded", nil)
	}
	return i18n.T("ui.reasoningFoldedHint", nil)
}
