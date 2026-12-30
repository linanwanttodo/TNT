// 供 HTML 导出使用的小型 Markdown 阅读器：围栏代码、标题、列表、引用、分隔线与段落，
// 以及行内代码、强调、删除线和 http(s) 链接。所有输入先转义，只输出自己构造的标签。
//
// 来源：extensions/cli/src/export/markdown.ts
package export

import (
	"regexp"
	"strings"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// codeToken 在强调与链接处理期间占位代码段。
const codeToken = "\x01"

var (
	fencePattern   = regexp.MustCompile("^\\s{0,3}(`{3,}|~{3,})\\s*([\\w+.-]*)\\s*$")
	headingPattern = regexp.MustCompile(`^\s{0,3}(#{1,6})\s+(.*?)\s*#*\s*$`)
	quotePattern   = regexp.MustCompile(`^\s{0,3}>\s?`)
	bulletPattern  = regexp.MustCompile(`^\s{0,3}[-*+]\s+`)
	orderedPattern = regexp.MustCompile(`^\s{0,3}\d+[.)]\s+`)
	inlineCodePtn  = regexp.MustCompile("`([^`\\n]+)`")
	boldPattern    = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	italicPattern  = regexp.MustCompile(`(^|[^*])\*([^*\n]+)\*`)
	strikePattern  = regexp.MustCompile(`~~([^~\n]+)~~`)
	linkPattern    = regexp.MustCompile(`\[([^\]\n]+)\]\(((?:https?://|mailto:)[^\s)]+)\)`)
	codeSlotPtn    = regexp.MustCompile(codeToken + `(\d+)` + codeToken)
	controlsPtn    = regexp.MustCompile("[\x00-\x08]")
	fenceClosePtn  = regexp.MustCompile("^(`{3,}|~{3,})\\s*$")
)

// RenderInline 渲染一个已解析块里的行内 Markdown。
func RenderInline(raw string) string {
	var codes []string
	withoutControls := controlsPtn.ReplaceAllString(raw, "")
	withTokens := inlineCodePtn.ReplaceAllStringFunc(withoutControls, func(match string) string {
		sub := inlineCodePtn.FindStringSubmatch(match)
		codes = append(codes, "<code>"+EscapeHTML(sub[1])+"</code>")
		return codeToken + itoa(len(codes)-1) + codeToken
	})

	text := EscapeHTML(withTokens)
	text = boldPattern.ReplaceAllString(text, "<strong>$1</strong>")
	text = italicPattern.ReplaceAllString(text, "$1<em>$2</em>")
	text = strikePattern.ReplaceAllString(text, "<del>$1</del>")
	text = linkPattern.ReplaceAllStringFunc(text, func(match string) string {
		sub := linkPattern.FindStringSubmatch(match)
		href, ok := coreutil.SafeLinkHref(sub[2])
		if !ok {
			return match
		}
		return `<a href="` + href + `" rel="noreferrer noopener" target="_blank">` + sub[1] + `</a>`
	})
	text = codeSlotPtn.ReplaceAllStringFunc(text, func(match string) string {
		sub := codeSlotPtn.FindStringSubmatch(match)
		if slot := atoi(sub[1]); slot >= 0 && slot < len(codes) {
			return codes[slot]
		}
		return ""
	})
	return text
}

// RenderDiffLines 逐行给一个 diff 着色。
func RenderDiffLines(code string) string {
	lines := strings.Split(code, "\n")
	out := make([]string, len(lines))
	for i, line := range lines {
		lineClass := DiffLineClass(line)
		escaped := EscapeHTML(StripAnsi(line))
		if lineClass != "" {
			out[i] = `<span class="` + lineClass + `">` + escaped + `</span>`
		} else {
			out[i] = escaped
		}
	}
	return strings.Join(out, "\n")
}

func renderCodeBlock(code string, language string) string {
	name := strings.ToLower(language)
	if name == "diff" || name == "patch" || LooksLikeDiff(code) {
		return `<pre class="code diff"><code>` + RenderDiffLines(code) + `</code></pre>`
	}
	attribute := ""
	if name != "" {
		attribute = ` class="language-` + EscapeHTML(name) + `"`
	}
	return `<pre class="code"><code` + attribute + `>` + EscapeHTML(code) + `</code></pre>`
}

// isRule 对应 TS 的 /^\s{0,3}([-*_])(?:\s*\1){2,}\s*$/（RE2 不支持反向引用）。
func isRule(line string) bool {
	index := 0
	spaces := 0
	for index < len(line) && line[index] == ' ' && spaces < 4 {
		index++
		spaces++
	}
	if spaces > 3 || index >= len(line) {
		return false
	}
	marker := line[index]
	if marker != '-' && marker != '*' && marker != '_' {
		return false
	}
	count := 1
	index++
	for index < len(line) {
		for index < len(line) && (line[index] == ' ' || line[index] == '\t') {
			index++
		}
		if index >= len(line) {
			break
		}
		if line[index] != marker {
			return false
		}
		count++
		index++
	}
	return count >= 3
}

func startsBlock(line string) bool {
	return fencePattern.MatchString(line) ||
		headingPattern.MatchString(line) ||
		isRule(line) ||
		quotePattern.MatchString(line) ||
		bulletPattern.MatchString(line) ||
		orderedPattern.MatchString(line)
}

func isFenceClose(line, marker string) bool {
	trimmed := strings.TrimSpace(line)
	if len(trimmed) < len(marker) || !strings.HasPrefix(trimmed, marker[:1]) {
		return false
	}
	return fenceClosePtn.MatchString(trimmed)
}

func readFence(lines []string, start int, marker, language string) (string, int) {
	var body []string
	index := start + 1
	for index < len(lines) {
		line := lines[index]
		if isFenceClose(line, marker) {
			index++
			break
		}
		body = append(body, line)
		index++
	}
	return renderCodeBlock(strings.Join(body, "\n"), language), index
}

func readQuote(lines []string, start int) (string, int) {
	var body []string
	index := start
	for index < len(lines) && quotePattern.MatchString(lines[index]) {
		body = append(body, quotePattern.ReplaceAllString(lines[index], ""))
		index++
	}
	return "<blockquote>" + RenderMarkdown(strings.Join(body, "\n")) + "</blockquote>", index
}

func readList(lines []string, start int, tag string) (string, int) {
	pattern := bulletPattern
	if tag != "ul" {
		pattern = orderedPattern
	}
	var items []string
	index := start
	for index < len(lines) {
		line := lines[index]
		loc := pattern.FindStringIndex(line)
		if loc != nil {
			items = append(items, "<li>"+RenderInline(line[loc[1]:])+"</li>")
			index++
			continue
		}
		// 续行接在上一项里；新块开始则结束列表。
		if strings.TrimSpace(line) != "" && !startsBlock(line) && len(items) > 0 {
			last := len(items) - 1
			if strings.HasSuffix(items[last], "</li>") {
				items[last] = items[last][:len(items[last])-len("</li>")] + " " + RenderInline(strings.TrimSpace(line)) + "</li>"
			}
			index++
			continue
		}
		break
	}
	return "<" + tag + ">" + strings.Join(items, "") + "</" + tag + ">", index
}

func readParagraph(lines []string, start int) (string, int) {
	var body []string
	index := start
	for index < len(lines) {
		line := lines[index]
		if strings.TrimSpace(line) == "" || (len(body) > 0 && startsBlock(line)) {
			break
		}
		body = append(body, strings.TrimSpace(line))
		index++
	}
	return "<p>" + RenderInline(strings.Join(body, " ")) + "</p>", index
}

// RenderMarkdown 把 Markdown 文本渲染为转义后的 HTML 块。
func RenderMarkdown(text string) string {
	lines := SplitLines(text)
	var blocks []string
	index := 0
	for index < len(lines) {
		line := lines[index]
		if strings.TrimSpace(line) == "" {
			index++
			continue
		}
		if fence := fencePattern.FindStringSubmatch(line); fence != nil {
			html, next := readFence(lines, index, fence[1], fence[2])
			blocks = append(blocks, html)
			index = next
			continue
		}
		if heading := headingPattern.FindStringSubmatch(line); heading != nil {
			level := len(heading[1])
			blocks = append(blocks, "<h"+itoa(level)+">"+RenderInline(heading[2])+"</h"+itoa(level)+">")
			index++
			continue
		}
		if isRule(line) {
			blocks = append(blocks, "<hr>")
			index++
			continue
		}
		if quotePattern.MatchString(line) {
			html, next := readQuote(lines, index)
			blocks = append(blocks, html)
			index = next
			continue
		}
		if bulletPattern.MatchString(line) || orderedPattern.MatchString(line) {
			tag := "ol"
			if bulletPattern.MatchString(line) {
				tag = "ul"
			}
			html, next := readList(lines, index, tag)
			blocks = append(blocks, html)
			index = next
			continue
		}
		html, next := readParagraph(lines, index)
		blocks = append(blocks, html)
		index = next
	}
	return strings.Join(blocks, "\n")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

func atoi(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n = n*10 + int(s[i]-'0')
	}
	return n
}
