// 把终端转义序列转换为内联样式 HTML，用于工具输出、diff 与日志。
// 只保留读者需要的东西（颜色、粗体、弱化、斜体、下划线、反显、OSC 8 链接），
// 其余光标移动、窗口标题等一律丢弃，避免导出页面出现乱码。
//
// 来源：extensions/cli/src/export/ansi.ts
package export

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// AnsiColors 是十六个系统色，按深色终端的渲染值。
var AnsiColors = []string{
	"#000000",
	"#cd3131",
	"#0dbc79",
	"#e5e510",
	"#2472c8",
	"#bc3fbc",
	"#11a8cd",
	"#e5e5e5",
	"#666666",
	"#f14c4c",
	"#23d18b",
	"#f5f543",
	"#3b8eea",
	"#d670d6",
	"#29b8db",
	"#ffffff",
}

type ansiStyle struct {
	fg        string
	bg        string
	hasFg     bool
	hasBg     bool
	bold      bool
	dim       bool
	italic    bool
	underline bool
	inverse   bool
}

// escapeRead 是一次转义序列读取结果。
// linkSet=false 保持当前链接；linkSet=true 且 link="" 表示关闭链接。
type escapeRead struct {
	consumed int
	linkSet  bool
	link     string
}

const (
	escChar  = "\x1b"
	bellChar = "\a"
)

// ansiRegex 等价于 ansi-regex 的全局模式。
var ansiRegex = regexp.MustCompile(`[\x1b\x9b][[\]()#;?]*(?:(?:(?:(?:;[-a-zA-Z\d/#&.:=?%@~_]+)*|[a-zA-Z\d]+(?:;[-a-zA-Z\d/#&.:=?%@~_]*)*)?\x07)|(?:(?:\d{1,4}(?:;\d{0,4})*)?[\dA-PR-TZcf-ntqry=><~]))`)

// Color256ToHex 把 256 色调色板索引转成 CSS 颜色。
func Color256ToHex(index int) string {
	if index < 0 {
		return AnsiColors[0]
	}
	if index < 16 {
		return AnsiColors[index]
	}
	if index < 232 {
		cube := index - 16
		component := func(value int) int {
			if value == 0 {
				return 0
			}
			return 55 + value*40
		}
		toHex := func(value int) string {
			return fmt.Sprintf("%02x", component(value))
		}
		return "#" + toHex(cube/36) + toHex((cube%36)/6) + toHex(cube%6)
	}
	if index > 255 {
		return AnsiColors[15]
	}
	gray := 8 + (index-232)*10
	hex := fmt.Sprintf("%02x", gray)
	return "#" + hex + hex + hex
}

func (s *ansiStyle) reset() {
	*s = ansiStyle{}
}

func readExtendedColor(params []int, index int) (string, bool, int) {
	if index+1 >= len(params) {
		return "", false, 0
	}
	mode := params[index+1]
	if mode == 5 && len(params) > index+2 {
		return Color256ToHex(params[index+2]), true, 2
	}
	if mode == 2 && len(params) > index+4 {
		clamp := func(value int) int {
			if value < 0 {
				return 0
			}
			if value > 255 {
				return 255
			}
			return value
		}
		return fmt.Sprintf("rgb(%d,%d,%d)",
			clamp(params[index+2]), clamp(params[index+3]), clamp(params[index+4])), true, 4
	}
	return "", false, 0
}

// parseSGRInt 对应 JS 的 Number.parseInt(part, 10)：取前导整数，否则 0。
func parseSGRInt(part string) int {
	part = strings.TrimSpace(part)
	end := 0
	for end < len(part) {
		c := part[end]
		if c >= '0' && c <= '9' {
			end++
			continue
		}
		if end == 0 && (c == '-' || c == '+') {
			end++
			continue
		}
		break
	}
	if end == 0 {
		return 0
	}
	value, err := strconv.Atoi(part[:end])
	if err != nil {
		return 0
	}
	return value
}

func applySGR(params string, style *ansiStyle) {
	var codes []int
	if params == "" {
		codes = []int{0}
	} else {
		parts := strings.Split(params, ";")
		codes = make([]int, len(parts))
		for i, part := range parts {
			codes[i] = parseSGRInt(part)
		}
	}
	for index := 0; index < len(codes); index++ {
		code := codes[index]
		switch {
		case code == 0:
			style.reset()
		case code == 1:
			style.bold = true
		case code == 2:
			style.dim = true
		case code == 3:
			style.italic = true
		case code == 4:
			style.underline = true
		case code == 7:
			style.inverse = true
		case code == 21 || code == 22:
			style.bold = false
			style.dim = false
		case code == 23:
			style.italic = false
		case code == 24:
			style.underline = false
		case code == 27:
			style.inverse = false
		case code >= 30 && code <= 37:
			style.fg = AnsiColors[code-30]
			style.hasFg = true
		case code == 38:
			color, ok, consumed := readExtendedColor(codes, index)
			style.fg = color
			style.hasFg = ok
			index += consumed
		case code == 39:
			style.fg = ""
			style.hasFg = false
		case code >= 40 && code <= 47:
			style.bg = AnsiColors[code-40]
			style.hasBg = true
		case code == 48:
			color, ok, consumed := readExtendedColor(codes, index)
			style.bg = color
			style.hasBg = ok
			index += consumed
		case code == 49:
			style.bg = ""
			style.hasBg = false
		case code >= 90 && code <= 97:
			style.fg = AnsiColors[code-90+8]
			style.hasFg = true
		case code >= 100 && code <= 107:
			style.bg = AnsiColors[code-100+8]
			style.hasBg = true
		}
	}
}

func styleDeclaration(style *ansiStyle) string {
	var declarations []string
	fg := ""
	if style.hasFg {
		fg = style.fg
	}
	bg := ""
	if style.hasBg {
		bg = style.bg
	}
	if style.inverse {
		if bg == "" {
			bg = "var(--surface)"
		}
		fg, bg = bg, fg
		if !style.hasFg {
			bg = "var(--text)"
		}
	}
	if fg != "" {
		declarations = append(declarations, "color:"+fg)
	}
	if bg != "" {
		declarations = append(declarations, "background-color:"+bg)
	}
	if style.bold {
		declarations = append(declarations, "font-weight:600")
	}
	if style.dim {
		declarations = append(declarations, "opacity:0.65")
	}
	if style.italic {
		declarations = append(declarations, "font-style:italic")
	}
	if style.underline {
		declarations = append(declarations, "text-decoration:underline")
	}
	return strings.Join(declarations, ";")
}

func safeLink(url string) string {
	href, ok := coreutil.SafeLinkHref(url)
	if !ok {
		return ""
	}
	return href
}

func oscLink(body string) (bool, string) {
	if !strings.HasPrefix(body, "8;") {
		return false, ""
	}
	rest := body[2:]
	separator := strings.Index(rest, ";")
	url := ""
	if separator >= 0 {
		url = rest[separator+1:]
	}
	if url == "" {
		return true, ""
	}
	return true, safeLink(url)
}

func readOSC(text string, start int) escapeRead {
	index := start + 2
	var body strings.Builder
	for index < len(text) {
		character := text[index]
		if character == '\a' {
			linkSet, link := oscLink(body.String())
			return escapeRead{consumed: index - start + 1, linkSet: linkSet, link: link}
		}
		if character == 0x1b && index+1 < len(text) && text[index+1] == '\\' {
			linkSet, link := oscLink(body.String())
			return escapeRead{consumed: index - start + 2, linkSet: linkSet, link: link}
		}
		body.WriteByte(character)
		index++
	}
	return escapeRead{consumed: len(text) - start}
}

func readCSI(text string, start int, style *ansiStyle) escapeRead {
	index := start + 2
	paramsStart := index
	for index < len(text) {
		code := text[index]
		if code >= 0x40 && code <= 0x7e {
			if code == 'm' {
				applySGR(text[paramsStart:index], style)
			}
			return escapeRead{consumed: index - start + 1}
		}
		index++
	}
	return escapeRead{consumed: len(text) - start}
}

func readEscape(text string, start int, style *ansiStyle) escapeRead {
	if start+1 >= len(text) {
		return escapeRead{consumed: 1}
	}
	next := text[start+1]
	if next == '[' {
		return readCSI(text, start, style)
	}
	if next == ']' {
		return readOSC(text, start)
	}
	return escapeRead{consumed: 2}
}

func isDroppedControl(code rune) bool {
	return (code < 0x20 && code != 0x09 && code != 0x0a) || code == 0x7f
}

func renderRun(raw string, style *ansiStyle, link string, hasLink bool) string {
	escaped := EscapeHTML(raw)
	declaration := styleDeclaration(style)
	inner := escaped
	if declaration != "" {
		inner = `<span style="` + declaration + `">` + escaped + `</span>`
	}
	if hasLink && link != "" {
		return `<a href="` + EscapeHTML(link) + `" rel="noreferrer noopener">` + inner + `</a>`
	}
	return inner
}

// StripAnsi 删除所有转义序列，只留下可预览的文本。
func StripAnsi(text string) string {
	return ansiRegex.ReplaceAllString(text, "")
}

// AnsiToHTML 把终端转义序列转换为内联样式 HTML。
func AnsiToHTML(text string) string {
	if text == "" {
		return ""
	}
	style := &ansiStyle{}
	var chunks []string
	link := ""
	hasLink := false
	runStart := 0
	index := 0

	flush := func(end int) {
		if end > runStart {
			chunks = append(chunks, renderRun(text[runStart:end], style, link, hasLink))
		}
	}

	for index < len(text) {
		if text[index] == 0x1b {
			flush(index)
			read := readEscape(text, index, style)
			if read.linkSet {
				link = read.link
				hasLink = link != ""
			}
			index += read.consumed
			runStart = index
			continue
		}
		r := rune(text[index])
		size := 1
		if r >= 0x80 {
			r, size = decodeRune(text[index:])
		}
		if isDroppedControl(r) {
			flush(index)
			index += size
			runStart = index
			continue
		}
		index += size
	}
	flush(len(text))
	return strings.Join(chunks, "")
}

func decodeRune(text string) (rune, int) {
	for _, r := range text {
		return r, len(string(r))
	}
	return 0, 1
}
