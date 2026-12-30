// 代码渲染器：把代码块高亮成 HTML 并转换成 SVG data URI。
//
// 来源：core/codeRenderer/CodeRenderer.ts
//
// TS 侧依赖 shiki + jsdom；Go 侧用 chroma 做语法高亮并直接生成等价形状的
// HTML（<pre><code><span class="line">…），因此无需 DOM 解析库。
package coderenderer

import (
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"regexp"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
	"github.com/alecthomas/chroma/v2/styles"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// CodeRendererOptions 是构造参数（保持与 TS 相同的字段名）。
type CodeRendererOptions struct {
	ThemesDir string
	Theme     string
}

// HTMLOptions 是 HTML 渲染选项。
type HTMLOptions struct {
	Theme          string
	CustomCSS      string
	ContainerClass string
}

// Dimensions 是 SVG 尺寸。
type Dimensions struct {
	Width  int
	Height int
}

// ConversionOptions 是转换到图片的选项。
type ConversionOptions struct {
	HTMLOptions
	Transparent bool
	ImageType   string
	FontSize    int
	FontFamily  string
	Dimensions  Dimensions
	LineHeight  int
}

// CodeRenderer 是进程内单例渲染器。
type CodeRenderer struct {
	mu                  sync.Mutex
	currentTheme        string
	editorBackground    string
	editorForeground    string
	editorLineHighlight string
	style               *chroma.Style
}

var (
	codeRendererOnce     sync.Once
	codeRendererInstance *CodeRenderer
)

// GetCodeRendererInstance 返回单例。
func GetCodeRendererInstance() *CodeRenderer {
	codeRendererOnce.Do(func() {
		codeRendererInstance = &CodeRenderer{
			currentTheme:        "dark-plus",
			editorBackground:    "#000000",
			editorForeground:    "#FFFFFF",
			editorLineHighlight: "#000000",
		}
	})
	return codeRendererInstance
}

var bundledThemes = []string{
	"andromeeda", "aurora-x", "ayu-dark", "catppuccin-frappe", "catppuccin-latte",
	"catppuccin-macchiato", "catppuccin-mocha", "dark-plus", "dracula", "dracula-soft",
	"everforest-dark", "everforest-light", "github-dark", "github-dark-default",
	"github-dark-dimmed", "github-dark-high-contrast", "github-light",
	"github-light-default", "github-light-high-contrast", "gruvbox-dark-hard",
	"gruvbox-dark-medium", "gruvbox-dark-soft", "gruvbox-light-hard",
	"gruvbox-light-medium", "gruvbox-light-soft", "houston", "kanagawa-dragon",
	"kanagawa-lotus", "kanagawa-wave", "laserwave", "light-plus", "material-theme",
	"material-theme-darker", "material-theme-lighter", "material-theme-ocean",
	"material-theme-palenight", "min-dark", "min-light", "monokai", "night-owl",
	"nord", "one-dark-pro", "one-light", "plastic", "poimandres", "red", "rose-pine",
	"rose-pine-dawn", "rose-pine-moon", "slack-dark", "slack-ochin", "snazzy-light",
	"solarized-dark", "solarized-light", "synthwave-84", "tokyo-night", "vesper",
	"vitesse-black", "vitesse-dark", "vitesse-light",
}

// ThemeExists 判断 kebab 形式的主题名是否在随附主题表中。
func (r *CodeRenderer) ThemeExists(themeNameKebab string) bool {
	for _, theme := range bundledThemes {
		if theme == themeNameKebab {
			return true
		}
	}
	return false
}

// SetTheme 切换主题并初始化高亮样式；不支持的主题回退到 dark-plus。
func (r *CodeRenderer) SetTheme(themeName string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	kebab := util.KebabOfThemeStr(themeName)
	if r.ThemeExists(kebab) || themeName == "Default Dark Modern" {
		if themeName == "Default Dark Modern" {
			r.currentTheme = "dark-plus"
		} else {
			r.currentTheme = kebab
		}
	} else {
		r.currentTheme = "dark-plus"
	}

	// chroma 主题名与 shiki 不完全一致：未知名字会回退到 chroma 默认样式
	r.style = styles.Get(r.currentTheme)
	if r.style == nil {
		r.style = styles.Fallback
	}
	background := r.style.Get(chroma.Background).Background
	if background.IsSet() {
		r.editorBackground = background.String()
	} else {
		r.editorBackground = "#000000"
	}
	foreground := r.style.Get(chroma.Text).Colour
	if foreground.IsSet() {
		r.editorForeground = foreground.String()
	} else {
		r.editorForeground = "#FFFFFF"
	}
	// shortcut: chroma 样式里没有 editor.lineHighlightBackground，保持默认黑色
	r.editorLineHighlight = "#000000"
	return nil
}

// Init 预留初始化钩子，保持 TS 接口。
func (r *CodeRenderer) Init() error { return nil }

// Close 预留关闭钩子，保持 TS 接口。
func (r *CodeRenderer) Close() error { return nil }

type highlightedLine struct {
	text        string
	highlighted bool
}

// applyNotationTransformers 复刻 shiki 的 highlight/diff 注释转换：
// 去掉魔法注释行，并把高亮/差异标记移到目标行上。
func applyNotationTransformers(annotatedLines []string) []highlightedLine {
	result := make([]highlightedLine, 0, len(annotatedLines))
	pendingHighlight := false
	pendingDiff := false
	for _, line := range annotatedLines {
		if line == "// [!code highlight:1]" {
			pendingHighlight = true
			continue
		}
		if line == "// [!code ++]" {
			pendingDiff = true
			continue
		}
		highlighted := pendingHighlight || pendingDiff
		pendingHighlight = false
		pendingDiff = false
		if strings.HasSuffix(line, "// [!code ++]") {
			line = strings.TrimSuffix(line, "// [!code ++]")
			highlighted = true
		}
		result = append(result, highlightedLine{text: line, highlighted: highlighted})
	}
	return result
}

// HighlightCode 把代码高亮成 shiki 形状的 HTML；newDiffLines 里的新行会带 ++ 标记。
func (r *CodeRenderer) HighlightCode(
	code string,
	language string,
	currLineOffsetFromTop int,
	newDiffLines []core.DiffLine,
) (string, error) {
	if language == "" {
		language = "javascript"
	}
	lines := strings.Split(code, "\n")
	newDiffLineMap := map[string]bool{}
	for _, diffLine := range newDiffLines {
		if diffLine.Type == "new" {
			newDiffLineMap[diffLine.Line] = true
		}
	}

	annotatedLines := make([]string, 0, len(lines))
	for i, line := range lines {
		// 高亮注释必须放在目标行之前
		if i+1 == currLineOffsetFromTop && currLineOffsetFromTop >= 0 {
			annotatedLines = append(annotatedLines, "// [!code highlight:1]")
		}
		if newDiffLineMap[line] {
			if strings.TrimSpace(line) == "" {
				annotatedLines = append(annotatedLines, "// [!code ++]")
				annotatedLines = append(annotatedLines, line)
			} else {
				annotatedLines = append(annotatedLines, line+"// [!code ++]")
			}
			delete(newDiffLineMap, line)
		} else {
			annotatedLines = append(annotatedLines, line)
		}
	}

	processed := applyNotationTransformers(annotatedLines)
	plainLines := make([]string, len(processed))
	for i, line := range processed {
		plainLines[i] = line.text
	}
	tokenLines := tokenizeLines(strings.Join(plainLines, "\n"), language, r.currentStyle())

	var builder strings.Builder
	builder.WriteString(fmt.Sprintf(
		`<pre class="shiki" style="background-color:%s;color:%s" tabindex="0"><code>`,
		r.editorBackground, r.editorForeground,
	))
	for i := range tokenLines {
		if i > 0 {
			builder.WriteString("\n")
		}
		lineClass := "line"
		if i < len(processed) && processed[i].highlighted {
			lineClass = "line highlighted"
		}
		builder.WriteString(`<span class="` + lineClass + `">`)
		for _, token := range tokenLines[i] {
			if token.text == "" {
				continue
			}
			if token.color != "" {
				builder.WriteString(`<span style="color:` + token.color + `">`)
				builder.WriteString(html.EscapeString(token.text))
				builder.WriteString(`</span>`)
			} else {
				builder.WriteString(`<span>` + html.EscapeString(token.text) + `</span>`)
			}
		}
		builder.WriteString(`</span>`)
	}
	builder.WriteString(`</code></pre>`)
	return builder.String(), nil
}

func (r *CodeRenderer) currentStyle() *chroma.Style {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.style == nil {
		r.style = styles.Get(r.currentTheme)
		if r.style == nil {
			r.style = styles.Fallback
		}
	}
	return r.style
}

type colorToken struct {
	text  string
	color string
}

func tokenizeLines(code, language string, style *chroma.Style) [][]colorToken {
	lexer := lexers.Get(language)
	if lexer == nil {
		lexer = lexers.Fallback
	}
	lexer = chroma.Coalesce(lexer)
	iterator, err := lexer.Tokenise(nil, code)
	if err != nil {
		return [][]colorToken{{}}
	}

	lines := [][]colorToken{{}}
	appendText := func(text, color string) {
		parts := strings.Split(text, "\n")
		for i, part := range parts {
			if i > 0 {
				lines = append(lines, []colorToken{})
			}
			if part != "" {
				lines[len(lines)-1] = append(lines[len(lines)-1], colorToken{text: part, color: color})
			}
		}
	}
	for _, token := range iterator.Tokens() {
		entry := style.Get(token.Type)
		color := ""
		if entry.Colour.IsSet() {
			color = entry.Colour.String()
		}
		appendText(token.Value, color)
	}
	return lines
}

var (
	backgroundRe = regexp.MustCompile(`background-color:\s*(#[0-9a-fA-F]{6})`)
	colorRe      = regexp.MustCompile(`color:\s*(#[0-9a-fA-F]{6})`)
	lineOpenRe   = regexp.MustCompile(`<span class="line[^"]*"`)
	classRe      = regexp.MustCompile(`class="([^"]*)"`)
	styleAttrRe  = regexp.MustCompile(`style="([^"]*)"`)
)

type parsedSpan struct {
	color      string
	class      string
	content    string
	isTextNode bool
}

type parsedLine struct {
	class string
	spans []parsedSpan
}

// parseShikiHTML 解析本包生成的 shiki 形状 HTML（以及等价的简单 shiki 输出）。
func parseShikiHTML(input string) []parsedLine {
	lines := make([]parsedLine, 0)
	cursor := 0
	for {
		loc := lineOpenRe.FindStringIndex(input[cursor:])
		if loc == nil {
			break
		}
		openStart := cursor + loc[0]
		openEnd := cursor + loc[1]
		tag := input[openStart:openEnd]
		class := "line"
		if match := classRe.FindStringSubmatch(tag); match != nil {
			class = match[1]
		}
		innerStart := openEnd + 1 // skip '>'
		innerEnd := findClosingSpan(input, innerStart)
		if innerEnd < 0 {
			break
		}
		inner := input[innerStart:innerEnd]
		lines = append(lines, parsedLine{class: class, spans: parseSpans(inner)})
		cursor = innerEnd + len("</span>")
	}
	return lines
}

func findClosingSpan(input string, start int) int {
	depth := 1
	pos := start
	for pos < len(input) {
		nextOpen := strings.Index(input[pos:], "<span")
		nextClose := strings.Index(input[pos:], "</span>")
		if nextClose < 0 {
			return -1
		}
		if nextOpen >= 0 && nextOpen < nextClose {
			depth++
			pos += nextOpen + len("<span")
			continue
		}
		depth--
		if depth == 0 {
			return pos + nextClose
		}
		pos += nextClose + len("</span>")
	}
	return -1
}

func parseSpans(inner string) []parsedSpan {
	spans := make([]parsedSpan, 0)
	cursor := 0
	for cursor < len(inner) {
		openRel := strings.Index(inner[cursor:], "<span")
		if openRel < 0 {
			text := inner[cursor:]
			if text != "" {
				spans = append(spans, parsedSpan{content: html.UnescapeString(text), isTextNode: true})
			}
			break
		}
		if openRel > 0 {
			text := inner[cursor : cursor+openRel]
			spans = append(spans, parsedSpan{content: html.UnescapeString(text), isTextNode: true})
		}
		openStart := cursor + openRel
		openEndRel := strings.Index(inner[openStart:], ">")
		if openEndRel < 0 {
			break
		}
		tag := inner[openStart : openStart+openEndRel]
		innerStart := openStart + openEndRel + 1
		innerEnd := findClosingSpan(inner, innerStart)
		if innerEnd < 0 {
			break
		}
		class := ""
		if match := classRe.FindStringSubmatch(tag); match != nil {
			class = match[1]
		}
		color := ""
		if match := styleAttrRe.FindStringSubmatch(tag); match != nil {
			if colorMatch := colorRe.FindStringSubmatch(match[1]); colorMatch != nil {
				color = colorMatch[1]
			}
		}
		content := html.UnescapeString(inner[innerStart:innerEnd])
		spans = append(spans, parsedSpan{color: color, class: class, content: content})
		cursor = innerEnd + len("</span>")
	}
	return spans
}

// ConvertShikiHtmlToSvgGut 把高亮 HTML 转换成 SVG 文本节点与行背景矩形。
func (r *CodeRenderer) ConvertShikiHtmlToSvgGut(
	shikiHtml string,
	options ConversionOptions,
	diffChars []core.DiffChar,
) (string, string) {
	lines := parseShikiHTML(shikiHtml)

	type segment struct{ start, end int }
	additionSegmentsByLine := map[int][]segment{}
	for _, diff := range diffChars {
		if diff.Type != "new" || diff.NewLineIndex == nil || diff.NewCharIndexInLine == nil {
			continue
		}
		if strings.Contains(diff.Char, "\n") {
			continue
		}
		start := *diff.NewCharIndexInLine
		end := start + len([]rune(diff.Char))
		additionSegmentsByLine[*diff.NewLineIndex] = append(additionSegmentsByLine[*diff.NewLineIndex], segment{start: start, end: end})
	}
	for lineIndex, segments := range additionSegmentsByLine {
		// 插入排序保持小切片简单；段数通常很少
		for i := 1; i < len(segments); i++ {
			for j := i; j > 0 && segments[j].start < segments[j-1].start; j-- {
				segments[j], segments[j-1] = segments[j-1], segments[j]
			}
		}
		merged := make([]segment, 0, len(segments))
		for _, seg := range segments {
			if len(merged) == 0 {
				merged = append(merged, seg)
				continue
			}
			last := &merged[len(merged)-1]
			if seg.start <= last.end {
				if seg.end > last.end {
					last.end = seg.end
				}
			} else {
				merged = append(merged, seg)
			}
		}
		additionSegmentsByLine[lineIndex] = merged
	}

	svgLines := make([]string, 0, len(lines))
	for index, line := range lines {
		var spansBuilder strings.Builder
		for _, span := range line.spans {
			if span.isTextNode {
				spansBuilder.WriteString(`<tspan xml:space="preserve">` + util.EscapeForSVG(span.content) + `</tspan>`)
				continue
			}
			fill := ""
			if span.color != "" {
				fill = ` fill="` + span.color + `"`
			}
			if strings.Contains(span.class, "highlighted") {
				fill = ` fill="` + r.editorLineHighlight + `"`
			}
			spansBuilder.WriteString(`<tspan xml:space="preserve"` + fill + `>` + util.EscapeForSVG(span.content) + `</tspan>`)
		}
		y := float64(index*options.LineHeight) + float64(options.LineHeight)/2
		svgLines = append(svgLines, fmt.Sprintf(
			`<text x="0" y="%g" font-family="%s" font-size="%d" xml:space="preserve" dominant-baseline="central" shape-rendering="crispEdges">%s</text>`,
			y, options.FontFamily, options.FontSize, spansBuilder.String(),
		))
	}

	estimatedCharWidth := float64(options.FontSize) * 0.6
	additionFill := "rgba(40, 167, 69, 0.25)"
	lineBackgroundsParts := make([]string, 0, len(lines))
	for index, line := range lines {
		y := index * options.LineHeight
		segments := additionSegmentsByLine[index]
		backgrounds := make([]string, 0)
		if strings.Contains(line.class, "highlighted") {
			backgrounds = append(backgrounds, fmt.Sprintf(
				`<rect x="0" y="%d" width="100%%" height="%d" fill="%s" shape-rendering="crispEdges" />`,
				y, options.LineHeight, r.editorLineHighlight,
			))
		}
		for _, seg := range segments {
			widthInChars := seg.end - seg.start
			if widthInChars <= 0 {
				continue
			}
			x := float64(seg.start) * estimatedCharWidth
			segmentWidth := float64(widthInChars) * estimatedCharWidth
			backgrounds = append(backgrounds, fmt.Sprintf(
				`<rect x="%g" y="%d" width="%g" height="%d" fill="%s" shape-rendering="crispEdges" />`,
				x, y, segmentWidth, options.LineHeight, additionFill,
			))
		}
		if len(backgrounds) > 0 {
			lineBackgroundsParts = append(lineBackgroundsParts, strings.Join(backgrounds, "\n"))
		}
	}

	return strings.Join(svgLines, "\n"), strings.Join(lineBackgroundsParts, "\n")
}

// GetBackgroundColor 从 <pre style="background-color:..."> 提取背景色；缺省 #333333。
func (r *CodeRenderer) GetBackgroundColor(shikiHtml string) string {
	backgroundColor := "#333333"
	preStart := strings.Index(shikiHtml, "<pre")
	if preStart < 0 {
		return backgroundColor
	}
	preEnd := strings.Index(shikiHtml[preStart:], ">")
	if preEnd < 0 {
		return backgroundColor
	}
	tag := shikiHtml[preStart : preStart+preEnd]
	if match := styleAttrRe.FindStringSubmatch(tag); match != nil {
		if colorMatch := backgroundRe.FindStringSubmatch(match[1]); colorMatch != nil {
			backgroundColor = colorMatch[1]
		}
	}
	return backgroundColor
}

// ConvertToSVG 把代码渲染成 SVG 字节。
func (r *CodeRenderer) ConvertToSVG(
	code string,
	language string,
	options ConversionOptions,
	currLineOffsetFromTop int,
	newDiffLines []core.DiffLine,
	newDiffChars []core.DiffChar,
) ([]byte, error) {
	if language == "" {
		language = "javascript"
	}
	if options.ImageType != "" && options.ImageType != "svg" {
		return nil, errors.New("only svg imageType is supported")
	}
	strokeWidth := 1
	highlightedCodeHTML, err := r.HighlightCode(code, language, currLineOffsetFromTop, newDiffLines)
	if err != nil {
		return nil, err
	}
	guts, lineBackgrounds := r.ConvertShikiHtmlToSvgGut(highlightedCodeHTML, options, newDiffChars)
	backgroundColor := r.GetBackgroundColor(highlightedCodeHTML)
	borderColor := "#6b6b6b"
	lines := strings.Split(code, "\n")
	actualHeight := len(lines) * options.LineHeight

	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%d" height="%d" shape-rendering="crispEdges">
    <style>
      :root {
        --purple: rgb(112, 114, 209);
        --green: rgb(136, 194, 163);
        --blue: rgb(107, 166, 205);
      }
    </style>
    <g>
    <rect x="0" y="0" rx="2" ry="2" width="%d" height="%d" fill="%s" stroke="%s" stroke-width="%d" shape-rendering="crispEdges" />
      %s
      %s
    </g>
  </svg>`,
		options.Dimensions.Width, actualHeight,
		options.Dimensions.Width, actualHeight, backgroundColor, borderColor, strokeWidth,
		lineBackgrounds, guts,
	)
	return []byte(svg), nil
}

// GetDataURI 返回 svg base64 data URI。
func (r *CodeRenderer) GetDataURI(
	code string,
	language string,
	options ConversionOptions,
	currLineOffsetFromTop int,
	newDiffLines []core.DiffLine,
	newDiffChars []core.DiffChar,
) (string, error) {
	if language == "" {
		language = "javascript"
	}
	switch options.ImageType {
	case "svg", "":
		svgBuffer, err := r.ConvertToSVG(code, language, options, currLineOffsetFromTop, newDiffLines, newDiffChars)
		if err != nil {
			return "", err
		}
		return "data:image/svg+xml;base64," + base64.StdEncoding.EncodeToString(svgBuffer), nil
	default:
		return "", errors.New("unsupported image type")
	}
}
