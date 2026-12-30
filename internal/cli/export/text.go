// 会话 HTML 导出的文本工具：HTML 转义、终端列宽、按列截断与行拆分。
// 导出内容全部来自转录（助手文本可能带标记、shell 输出可能带转义序列），
// 因此一律按不可信文本处理，并按终端单元格而不是码点计算宽度。
//
// 来源：extensions/cli/src/export/text.ts
package export

import (
	"strings"
	"unicode"

	"golang.org/x/text/width"
)

var htmlEscapes = map[rune]string{
	'&':  "&amp;",
	'<':  "&lt;",
	'>':  "&gt;",
	'"':  "&quot;",
	'\'': "&#39;",
}

// EscapeHTML 转义会打开标记的五个字符。
func EscapeHTML(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, r := range text {
		if escaped, ok := htmlEscapes[r]; ok {
			b.WriteString(escaped)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// DisplayWidth 返回文本在终端占用的列数，CJK 字符按两列计。
// 对齐 string-width 的默认选项：控制符与组合符不计宽，歧义宽度按窄字符计。
func DisplayWidth(text string) int {
	stripped := StripAnsi(text)
	if stripped == "" {
		return 0
	}
	widthTotal := 0
	for _, r := range stripped {
		if r <= 0x1f || (r >= 0x7f && r <= 0x9f) {
			continue
		}
		if r >= 0x300 && r <= 0x36f {
			continue
		}
		if isEmojiWidth(r) {
			widthTotal += 2
			continue
		}
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			widthTotal += 2
		default:
			// ambiguousIsNarrow: true 时光是 1 列。
			widthTotal += 1
		}
	}
	return widthTotal
}

// isEmojiWidth 近似 emoji-regex：常见 emoji 区块按两列计。
func isEmojiWidth(r rune) bool {
	if unicode.Is(unicode.So, r) {
		return r >= 0x2190
	}
	return false
}

// TruncateToWidth 把文本截到 columns 个终端单元格，并追加 "..." 标记截断。
func TruncateToWidth(text string, columns int) string {
	if columns <= 0 {
		return ""
	}
	if DisplayWidth(text) <= columns {
		return text
	}
	marker := ""
	if columns > 3 {
		marker = "..."
	}
	budget := columns - len(marker)
	used := 0
	var cut strings.Builder
	for _, r := range text {
		w := DisplayWidth(string(r))
		if used+w > budget {
			break
		}
		cut.WriteRune(r)
		used += w
	}
	return cut.String() + marker
}

// SplitLines 按任意换行约定拆分，并丢掉一个末尾空行。
func SplitLines(text string) []string {
	replacer := strings.NewReplacer("\r\n", "\n", "\r", "\n")
	lines := strings.Split(replacer.Replace(text), "\n")
	if len(lines) > 1 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// SingleLine 把一段文本压成单行，折叠空白并去掉首尾空白。
func SingleLine(text string) string {
	return strings.Join(strings.Fields(text), " ")
}
