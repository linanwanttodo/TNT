// 启动页品牌横幅：字标在上（留 2 列左边距），版本、模型与帮助指向三行紧随其下并整体右移。
// 宽屏用八行大字标，窄屏退回四行/两行紧凑字标；终端够宽时 TNT 全称以半块艺术字排在字标右侧，
// 艺术字与字标共用同一网格，带竖向蓝色渐变与循环的斜向流光动画（启动页可见时才跑 tick）。
//
// 来源：extensions/cli/src/ui/components/BrandBanner.tsx
package ui

import (
	"fmt"
	"math"
	"os"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/linanwanttodo/TNT/internal/cli/ui/theme"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

var brandLargeLogoRows = []string{
	"████████████  ███      ███  ████████████",
	"████████████  ████    ████  ████████████",
	"████████████  █████   ████  ████████████",
	"    ████      ██ ███  ████      ████    ",
	"    ████      ██  ███ ████      ████    ",
	"    ████      ██   ███████      ████    ",
	"    ████      ██    ██████      ████    ",
	"    ████      ██     █████      ████    ",
}

var brandLogoRows = []string{
	"█████████  ███   ███  █████████",
	"█████████  ████  ███  █████████",
	"   ███     ██ ██ ███     ███   ",
	"   ███     ██  █████     ███   ",
}

var brandCompactLogoRows = []string{"▀██▀ █▄ █ ▀██▀", " ██  █ ▀█  ██ "}

// brandTaglineArtRows 是 TNT 全称的半块像素艺术字：TREE-SITTER 与 NODE TRANSFORMER
// 各三行、中间空一行，总高小于八行大字标。
var brandTaglineArtRows = []string{
	"▀█▀ █▀▄ █▀▀ █▀▀     ▄▀▀ ▀█▀ ▀█▀ ▀█▀ █▀▀ █▀▄",
	" █  █▀▄ █▀  █▀  ▀▀▀  ▀▄  █   █   █  █▀  █▀▄",
	" ▀  ▀ ▀ ▀▀▀ ▀▀▀     ▀▀  ▀▀▀  ▀   ▀  ▀▀▀ ▀ ▀",
	"",
	"█▄▀ ▄▀▄ █▀▄ █▀▀     ▀█▀ █▀▄ ▄▀▄ █▄▀ ▄▀▀ █▀▀ ▄▀▄ █▀▄ █▄█ █▀▀ █▀▄",
	"█ █ █ █ █ █ █▀       █  █▀▄ █▀█ █ █  ▀▄ █▀  █ █ █▀▄ █▀█ █▀  █▀▄",
	"▀ ▀  ▀  ▀▀  ▀▀▀      ▀  ▀ ▀ ▀ ▀ ▀ ▀ ▀▀  ▀    ▀  ▀ ▀ ▀ ▀ ▀▀▀ ▀ ▀",
}

// brandTaglineText 是窄屏放不下艺术字时替代的单行普通文字。
const brandTaglineText = "Tree-sitter Node Transformer"

const (
	brandLargeLogoMinColumns   = 72
	brandWideLogoMinColumns    = 36
	brandCompactLogoMinColumns = 20
	brandLogoLeftMargin        = 2
	brandInfoLeftMargin        = 3
	brandShimmerHalfWidth      = 3
	brandTaglineGap            = 4
)

// BrandAnimationFrames 是字标流光动画每轮的总帧数；第 1..Frames-1 帧循环播放。
const BrandAnimationFrames = 20

// BrandAnimationIntervalMs 是字标动画每帧间隔（毫秒）。
const BrandAnimationIntervalMs = 90

func brandLogoFor(columns int) []string {
	switch {
	case columns >= brandLargeLogoMinColumns:
		return brandLargeLogoRows
	case columns >= brandWideLogoMinColumns:
		return brandLogoRows
	case columns >= brandCompactLogoMinColumns:
		return brandCompactLogoRows
	}
	return nil
}

// brandLogoRowCount 返回字标块占用的行数（只含字形行）。
func brandLogoRowCount(columns int) int {
	return len(brandLogoFor(columns))
}

// brandRuneWidth 返回一组行里最宽一行的字符数。
func brandRuneWidth(rows []string) int {
	width := 0
	for _, row := range rows {
		if n := len([]rune(row)); n > width {
			width = n
		}
	}
	return width
}

// brandTaglineFits 判断全称艺术字能否排在字标右侧。
func brandTaglineFits(columns int) bool {
	logo := brandLogoFor(columns)
	if len(logo) == 0 {
		return false
	}
	return brandLogoLeftMargin+brandRuneWidth(logo)+brandTaglineGap+brandRuneWidth(brandTaglineArtRows) <= columns
}

// brandBannerGrid 把字标与全称艺术字合成同一网格；终端够宽时全称排在右侧并垂直居中，
// 所有行等宽，交由 renderBrandWordmark 一次上色，渐变与流光天然同步。
func brandBannerGrid(columns int) []string {
	logo := brandLogoFor(columns)
	if len(logo) == 0 || !brandTaglineFits(columns) {
		return logo
	}
	logoWidth := brandRuneWidth(logo)
	tagWidth := brandRuneWidth(brandTaglineArtRows)
	offset := (len(logo) - len(brandTaglineArtRows)) / 2
	if offset < 0 {
		offset = 0
	}
	rows := make([]string, len(logo))
	for r, row := range logo {
		cells := []rune(row)
		for len(cells) < logoWidth {
			cells = append(cells, ' ')
		}
		var b strings.Builder
		b.WriteString(string(cells))
		b.WriteString(strings.Repeat(" ", brandTaglineGap))
		if i := r - offset; i >= 0 && i < len(brandTaglineArtRows) {
			b.WriteString(brandTaglineArtRows[i])
		} else {
			b.WriteString(strings.Repeat(" ", tagWidth))
		}
		rows[r] = b.String()
	}
	return rows
}

// BrandBannerProps 是品牌横幅的输入。
type BrandBannerProps struct {
	Version string
	Columns int
	Model   *ModelStatus
	// NoColor 覆盖环境探测（nil 时读 NO_COLOR）。
	NoColor *bool
	// Frame 为 1..BrandAnimationFrames-1 时渲染流光动画帧；0 渲染静态终帧。
	Frame int
}

// RenderBrandBanner 渲染横幅文本：字标在上，版本/模型/帮助三行在下方左对齐并整体右移。
func RenderBrandBanner(props BrandBannerProps) string {
	columns := props.Columns
	if columns <= 0 {
		columns = 80
	}
	modelName := "—"
	if props.Model != nil {
		if name := props.Model.DisplayName(); name != "" {
			modelName = name
		}
	}
	thinking := GetThinkingDepth(props.Model)
	logo := brandBannerGrid(columns)
	noColor := os.Getenv("NO_COLOR") != ""
	if props.NoColor != nil {
		noColor = *props.NoColor
	}
	th := tuiTheme()
	color := uiColorsEnabled && !noColor
	logoLines := renderBrandWordmark(logo, props.Frame, color, th)
	// 全称艺术字最后一行留空处用普通白字再写一遍名字，对齐艺术字左边缘。
	if brandTaglineFits(columns) && len(logoLines) > 0 {
		last := len(logoLines) - 1
		logoWidth := brandRuneWidth(brandLogoFor(columns))
		start := brandLogoLeftMargin + logoWidth + brandTaglineGap
		totalWidth := ansi.StringWidth(logoLines[last])
		plainRow := logo[last]
		if logoWidth < len([]rune(plainRow)) {
			plainRow = string([]rune(plainRow)[:logoWidth])
		}
		row := renderBrandWordmark([]string{plainRow}, props.Frame, color, th)
		line := ""
		if len(row) == 1 {
			line = row[0]
		}
		if gap := start - ansi.StringWidth(line); gap > 0 {
			line += strings.Repeat(" ", gap)
		}
		line += compStyle(brandTaglineText, th.Text.Primary, "", false, false, false, false, false)
		if padding := totalWidth - ansi.StringWidth(line); padding > 0 {
			line += strings.Repeat(" ", padding)
		}
		logoLines[last] = line
	}

	modelLine := modelName
	if thinking != "" {
		modelLine += " · " + thinking
	}
	texts := []string{
		compStyle(fmt.Sprintf("TNT CLI v%s", props.Version), "", "", true, false, false, false, false),
		compStyle(modelLine, th.Text.Secondary, "", false, false, false, false, false),
		compStyle(i18n.T("intro.helpHint", nil), th.Text.Secondary, "", false, false, false, false, false),
	}
	if !brandTaglineFits(columns) && columns >= brandInfoLeftMargin+len([]rune(brandTaglineText)) {
		texts = append(texts, compStyle(brandTaglineText, th.Text.Secondary, "", false, false, false, false, false))
	}

	lines := make([]string, 0, len(logoLines)+len(texts)+1)
	lines = append(lines, logoLines...)
	if len(logoLines) > 0 {
		lines = append(lines, "")
	}
	indent := strings.Repeat(" ", brandInfoLeftMargin)
	for _, text := range texts {
		lines = append(lines, indent+text)
	}
	return strings.Join(lines, "\n")
}

// renderBrandWordmark 把字标网格渲染成带竖向蓝渐变与斜向流光的行（只画字形本身）。
func renderBrandWordmark(rows []string, frame int, color bool, th theme.Theme) []string {
	height := len(rows)
	if height == 0 {
		return nil
	}
	width := 0
	for _, row := range rows {
		if n := len([]rune(row)); n > width {
			width = n
		}
	}
	grid := make([][]rune, height)
	for r, row := range rows {
		cells := make([]rune, width)
		for i := range cells {
			cells[i] = ' '
		}
		for i, ch := range []rune(row) {
			cells[i] = ch
		}
		grid[r] = cells
	}
	light, deep := brandGradientColors(th)
	wavePos := brandShimmerPosition(frame, width, height)
	out := make([]string, 0, height)
	for r := 0; r < height; r++ {
		type cell struct {
			ch    rune
			token string
		}
		cells := make([]cell, 0, width)
		rowShare := 0.0
		if height > 1 {
			rowShare = float64(r) / float64(height-1)
		}
		base := brandMixRGB(light, deep, math.Max(0, math.Min(1, rowShare)))
		for c := 0; c < width; c++ {
			if grid[r][c] == ' ' {
				cells = append(cells, cell{ch: ' '})
				continue
			}
			glyph := brandGlyphColor(base, r, c, wavePos)
			cells = append(cells, cell{ch: grid[r][c], token: brandHexToken(glyph)})
		}
		var b strings.Builder
		b.WriteString(strings.Repeat(" ", brandLogoLeftMargin))
		for i := 0; i < len(cells); {
			j := i + 1
			for j < len(cells) && cells[j].token == cells[i].token {
				j++
			}
			run := make([]rune, 0, j-i)
			for _, c := range cells[i:j] {
				run = append(run, c.ch)
			}
			text := string(run)
			if color && cells[i].token != "" {
				text = uiStyle(text, cells[i].token, "", false, false, false, false, false)
			}
			b.WriteString(text)
			i = j
		}
		out = append(out, b.String())
	}
	return out
}

// brandGlyphColor 返回字标字形单元格的颜色：基色叠加上斜向高亮带内的提亮。
func brandGlyphColor(base [3]int, r, c, wavePos int) [3]int {
	if wavePos == -1 || r < 0 {
		return base
	}
	d := c - 2*r - wavePos
	if d < 0 {
		d = -d
	}
	if d > brandShimmerHalfWidth {
		return base
	}
	k := float64(brandShimmerHalfWidth-d) / float64(brandShimmerHalfWidth)
	return brandMixRGB(base, [3]int{255, 255, 255}, 0.7*k)
}

// brandShimmerPosition 返回当前帧斜向高亮带的位置（按 列-2*行 计）；静态帧返回 -1。
func brandShimmerPosition(frame, width, height int) int {
	if frame <= 0 || frame >= BrandAnimationFrames {
		return -1
	}
	start := -2*(height-1) - brandShimmerHalfWidth - 1
	end := width + brandShimmerHalfWidth
	t := float64(frame) / float64(BrandAnimationFrames)
	return int(math.Round(float64(start) + float64(end-start)*t))
}

func brandGradientColors(th theme.Theme) ([3]int, [3]int) {
	light := brandTokenRGB(th.ClaudeShimmer, [3]int{138, 217, 251})
	deep := brandMixRGB(brandTokenRGB(th.Accent, [3]int{90, 200, 250}), [3]int{4, 22, 70}, 0.55)
	return light, deep
}

func brandTokenRGB(token string, fallback [3]int) [3]int {
	hex := lipglossColor(token)
	if r, g, b, ok := brandParseHex(hex); ok {
		return [3]int{r, g, b}
	}
	named := map[string][3]int{
		"black": {0, 0, 0}, "red": {205, 49, 49}, "green": {13, 188, 121}, "yellow": {229, 229, 16},
		"blue": {36, 114, 200}, "magenta": {188, 63, 188}, "cyan": {17, 168, 205}, "white": {229, 229, 229},
		"gray": {140, 140, 140}, "grey": {140, 140, 140}, "blackbright": {102, 102, 102},
		"redbright": {241, 76, 76}, "greenbright": {35, 209, 139}, "yellowbright": {245, 245, 67},
		"bluebright": {59, 142, 234}, "magentabright": {214, 112, 214}, "cyanbright": {41, 184, 219},
		"whitebright": {255, 255, 255},
	}
	if rgb, ok := named[strings.ToLower(strings.TrimSpace(token))]; ok {
		return rgb
	}
	return fallback
}

func brandParseHex(value string) (int, int, int, bool) {
	if !strings.HasPrefix(value, "#") || len(value) != 7 {
		return 0, 0, 0, false
	}
	var rgb [3]int
	for i := 0; i < 3; i++ {
		n := 0
		for _, ch := range value[1+i*2 : 3+i*2] {
			n *= 16
			switch {
			case ch >= '0' && ch <= '9':
				n += int(ch - '0')
			case ch >= 'a' && ch <= 'f':
				n += int(ch-'a') + 10
			case ch >= 'A' && ch <= 'F':
				n += int(ch-'A') + 10
			default:
				return 0, 0, 0, false
			}
		}
		rgb[i] = n
	}
	return rgb[0], rgb[1], rgb[2], true
}

func brandHexToken(rgb [3]int) string {
	return fmt.Sprintf("#%02x%02x%02x", rgb[0], rgb[1], rgb[2])
}

func brandMixRGB(a, b [3]int, t float64) [3]int {
	var out [3]int
	for i := range out {
		out[i] = int(math.Round(float64(a[i]) + (float64(b[i])-float64(a[i]))*t))
	}
	return out
}
