// 启动页头部：左对齐品牌字标 + 版本、当前模型、帮助提示与更新横幅；模型缺失时提示 /model。
//
// 来源：extensions/cli/src/ui/IntroMessage.tsx
package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/mattn/go-runewidth"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/startup"
)

var introLogoRows = []string{
	"███████  ██   ██  ███████",
	" █████   ███  ██   █████ ",
	"  ███    ██ █ ██    ███  ",
	"  ███    ██  ███    ███  ",
}

var introCompactLogoRows = []string{
	"▀██▀ █▄ █ ▀██▀",
	" ██  █ ▀█  ██ ",
}

const (
	introWideLogoMinColumns    = 30
	introCompactLogoMinColumns = 20
)

// IntroMessageOptions 是启动页渲染所需的全部外部状态（对应 TS 里几个 hook 的返回值）。
type IntroMessageOptions struct {
	Version    string
	Columns    int
	ModelState coreservices.ServiceResult[coreservices.ModelServiceState]
	Update     *coreservices.UpdateServiceState
	// NoColor 为 true 时不给字标着色（TS 读 process.env.NO_COLOR）。
	NoColor bool
}

func uiDisplayWidth(text string) int {
	return runewidth.StringWidth(text)
}

// uiWrapText 按显示宽度折行（单词优先，超长词硬截），与 Ink 的自动换行效果对齐。
func uiWrapText(text string, width int) []string {
	if width <= 0 {
		return []string{text}
	}
	if uiDisplayWidth(text) <= width {
		return []string{text}
	}
	words := strings.Split(text, " ")
	lines := make([]string, 0)
	current := ""
	flush := func() {
		if current != "" {
			lines = append(lines, current)
			current = ""
		}
	}
	for _, word := range words {
		candidate := word
		if current != "" {
			candidate = current + " " + word
		}
		if uiDisplayWidth(candidate) <= width {
			current = candidate
			continue
		}
		flush()
		for uiDisplayWidth(word) > width {
			var piece strings.Builder
			used := 0
			for _, r := range word {
				rw := runewidth.RuneWidth(r)
				if used+rw > width {
					break
				}
				piece.WriteRune(r)
				used += rw
			}
			if piece.Len() == 0 {
				break
			}
			lines = append(lines, piece.String())
			word = word[len(piece.String()):]
		}
		current = word
	}
	flush()
	if len(lines) == 0 {
		return []string{""}
	}
	return lines
}

// uiLeftLines 按显示宽度折行后左对齐输出，不做居中补齐。
func uiLeftLines(text string, width int, style func(string) string) []string {
	wrapped := uiWrapText(text, width)
	out := make([]string, 0, len(wrapped))
	for _, line := range wrapped {
		out = append(out, style(line))
	}
	return out
}

func uiCenteredLines(text string, width int, style func(string) string) []string {
	if width <= 0 {
		return []string{style(text)}
	}
	wrapped := uiWrapText(text, width)
	out := make([]string, 0, len(wrapped))
	for _, line := range wrapped {
		padding := (width - uiDisplayWidth(line)) / 2
		if padding < 0 {
			padding = 0
		}
		out = append(out, strings.Repeat(" ", padding)+style(line))
	}
	return out
}

// introThinkingDepth 读取 /think 覆盖或模型默认推理配置（对应 TS getThinkingDepth）。
func introThinkingDepth(model *coreconfig.ModelConfig) string {
	if override := session.GetReasoningOverride(); override != nil && string(*override) != "default" {
		return string(*override)
	}
	if model == nil {
		return ""
	}
	if options := model.DefaultCompletionOptions; options != nil {
		if options.Reasoning != nil && !*options.Reasoning {
			return "off"
		}
		if options.ReasoningEffort != "" {
			return options.ReasoningEffort
		}
	}
	return "default"
}

func introModelName(model *coreconfig.ModelConfig) string {
	if model == nil {
		return "—"
	}
	if model.Name != "" {
		return model.Name
	}
	if model.Model != "" {
		return model.Model
	}
	return "—"
}

// RenderIntroMessage 渲染启动页头部文本。
func RenderIntroMessage(opts IntroMessageOptions) string {
	columns := opts.Columns
	if columns <= 0 {
		columns = 80
	}
	version := opts.Version
	if version == "" {
		version = startup.GetVersion("")
	}
	theme := uiDefaultTheme
	lines := make([]string, 0, 16)

	logo := []string(nil)
	if columns >= introWideLogoMinColumns {
		logo = introLogoRows
	} else if columns >= introCompactLogoMinColumns {
		logo = introCompactLogoRows
	}
	logoStyle := func(text string) string {
		if opts.NoColor {
			return text
		}
		return uiStyle(text, theme.ClaudeShimmer, "", false, false, false, false, false)
	}
	if len(logo) > 0 {
		for _, row := range logo {
			lines = append(lines, logoStyle(row))
		}
		lines = append(lines, "")
	}

	model := opts.ModelState.Value.Model
	modelLine := introModelName(model)
	if thinking := introThinkingDepth(model); thinking != "" {
		modelLine += " · " + thinking
	}
	lines = append(lines,
		uiLeftLines("TNT CLI v"+version, columns, func(text string) string {
			return uiStyle(text, "", "", true, false, false, false, false)
		})...,
	)
	lines = append(lines, uiLeftLines(modelLine, columns, func(text string) string {
		return uiStyle(text, theme.TextSecondary, "", false, false, false, false, false)
	})...)
	lines = append(lines, uiLeftLines(i18n.T("intro.helpHint", nil), columns, func(text string) string {
		return uiStyle(text, theme.TextSecondary, "", false, false, false, false, false)
	})...)

	if opts.Update != nil {
		updateLines := uiUpdateBannerLines(opts.Update, columns, opts.NoColor)
		if len(updateLines) > 0 {
			lines = append(lines, "")
			lines = append(lines, updateLines...)
		}
	}

	modelMissing := opts.ModelState.State == coreservices.ServiceStateError ||
		(opts.ModelState.State == coreservices.ServiceStateReady && opts.ModelState.Value.Model == nil)
	if modelMissing {
		lines = append(lines, "")
		lines = append(lines, uiCenteredLines(i18n.T("intro.noModel", nil), columns, func(text string) string {
			return uiStyle(text, theme.Accent, "", false, false, false, false, false)
		})...)
	}
	return strings.Join(lines, "\n")
}

const updateBannerBarCells = 18

func uiUpdateBannerLines(state *coreservices.UpdateServiceState, columns int, noColor bool) []string {
	if state == nil {
		return nil
	}
	theme := uiDefaultTheme
	current := state.CurrentVersion
	latest := current
	if state.LatestVersion != nil {
		latest = *state.LatestVersion
	}
	color := func(text, fg string) string {
		return uiStyle(text, fg, "", false, false, false, false, false)
	}
	if state.Status == coreservices.UpdateStatusIdle && state.IsUpdateAvailable && state.LatestVersion != nil {
		return uiCenteredLines(i18n.T("update.bannerAvailable", map[string]any{"current": current, "latest": latest}), columns, func(text string) string {
			return color(text, theme.ClaudeShimmer)
		})
	}
	if state.Status == coreservices.UpdateStatusUpdating {
		percent := 0
		if state.Progress != nil {
			percent = *state.Progress
		}
		if percent < 0 {
			percent = 0
		}
		if percent > 100 {
			percent = 100
		}
		filled := int(math.Round(float64(percent) / 100 * updateBannerBarCells))
		bar := strings.Repeat("█", filled) + strings.Repeat("░", updateBannerBarCells-filled)
		text := fmt.Sprintf("%s %s · %d%%", bar, i18n.T("update.bannerUpdating", map[string]any{"current": current, "latest": latest}), percent)
		lines := uiCenteredLines(text, columns, func(text string) string { return color(text, theme.ClaudeShimmer) })
		lines = append(lines, uiCenteredLines(i18n.T("update.restartingWhenDone", nil), columns, func(text string) string {
			return color(text, theme.TextSubtle)
		})...)
		return lines
	}
	if state.Status == coreservices.UpdateStatusUpdated {
		return uiCenteredLines(i18n.T("update.bannerUpdated", map[string]any{"current": current, "latest": latest}), columns, func(text string) string {
			return color(text, theme.StatusSuccess)
		})
	}
	if state.Status == coreservices.UpdateStatusError {
		reason := state.Message
		if state.Error != nil && state.Error.Error() != "" {
			reason = state.Error.Error()
		}
		if reason == "" {
			reason = i18n.T("update.failed", nil)
		}
		return uiCenteredLines(i18n.T("update.bannerFailed", map[string]any{"reason": reason}), columns, func(text string) string {
			return color(text, theme.StatusError)
		})
	}
	return nil
}
