// 在散文里找出数学片段并渲染（一次从左到右扫描）。
//
// Finds the math in prose and renders it.
//
// Every span the parser cannot render completely is copied back with its
// dollars, and code - fenced blocks, inline spans, escaped dollars - is never
// examined. The scan is one left-to-right pass, so a long narration costs one
// pass over its bytes and nothing more.
//
// 来源：extensions/cli/src/ui/latexText.ts
package ui

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type mathSpan struct {
	value string
	end   int
}

var (
	inlineMathOperators = regexp.MustCompile(`[\\^_{}=+\-*/<>|()\[\]]`)
	numericOnlyMath     = regexp.MustCompile(`^[\d\s.,+\-*/=<>|()]+$`)
	spacesOnlyLine      = regexp.MustCompile(`^[ \t]*$`)
)

// isInlineMathCandidate 判断行内片段是否值得转换：
// 纯 `$5`、`$HOME`、`$x$` 更多是散文或 shell，所以保留美元符；
// 只有带 LaTeX 构造或数学运算符时才转换。`
func isInlineMathCandidate(content string) bool {
	if strings.Contains(content, "`") {
		return false
	}
	if !inlineMathOperators.MatchString(content) {
		return false
	}
	if numericOnlyMath.MatchString(content) {
		return false
	}
	return true
}

type fence struct {
	run   int
	start int
}

// fenceAt 返回 `index` 处反引号开启的围栏（若该处是代码行开头）。
func fenceAt(text string, index int) (fence, bool) {
	start := index
	indentation := 0
	for start > 0 && text[start-1] == ' ' && indentation < 4 {
		start--
		indentation++
	}
	if indentation > 3 {
		return fence{}, false
	}
	if start != 0 && text[start-1] != '\n' {
		return fence{}, false
	}
	run := 0
	for index+run < len(text) && text[index+run] == '`' {
		run++
	}
	if run < 3 {
		return fence{}, false
	}
	return fence{run: run, start: start}, true
}

// skipFencedCode 复制开围栏、正文与闭合围栏，未闭合则复制到文本末尾。
func skipFencedCode(text string, start int) int {
	opening, ok := fenceAt(text, start)
	if !ok {
		return start + 1
	}
	openingEnd := strings.IndexByte(text[start:], '\n')
	if openingEnd < 0 {
		return len(text)
	}
	openingEnd += start
	position := openingEnd + 1
	for position < len(text) {
		line := position
		for line < len(text) && text[line] == ' ' {
			line++
		}
		var closing fence
		hasClosing := false
		if line < len(text) && text[line] == '`' {
			closing, hasClosing = fenceAt(text, line)
		}
		lineEnd := strings.IndexByte(text[position:], '\n')
		if lineEnd >= 0 {
			lineEnd += position
		}
		if hasClosing && closing.run >= opening.run {
			restEnd := len(text)
			if lineEnd >= 0 {
				restEnd = lineEnd
			}
			rest := text[closing.start+closing.run : restEnd]
			if spacesOnlyLine.MatchString(rest) {
				if lineEnd < 0 {
					return len(text)
				}
				return lineEnd + 1
			}
		}
		if lineEnd < 0 {
			return len(text)
		}
		position = lineEnd + 1
	}
	return len(text)
}

// skipInlineCode 复制一段反引号及其在同一行的闭合围栏之间的内容；未配对时按普通文本处理。
func skipInlineCode(text string, start int) int {
	run := 0
	for start+run < len(text) && text[start+run] == '`' {
		run++
	}
	position := start + run
	for position < len(text) {
		character := text[position]
		if character == '\n' {
			return start + run
		}
		if character == '`' {
			closing := 0
			for position+closing < len(text) && text[position+closing] == '`' {
				closing++
			}
			if closing == run {
				return position + closing
			}
			position += closing
			continue
		}
		position++
	}
	return start + run
}

func isSpaceAt(text string, index int) bool {
	if index < 0 || index >= len(text) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(text[index:])
	return unicode.IsSpace(r)
}

func renderMathSpan(text string, start int) (mathSpan, bool) {
	display := start+1 < len(text) && text[start+1] == '$'
	openLength := 1
	if display {
		openLength = 2
	}
	contentStart := start + openLength
	if contentStart >= len(text) {
		return mathSpan{}, false
	}
	if !display {
		first := text[contentStart]
		if first == '$' || first == ' ' || first == '\t' || first == '\n' || first == '\r' || isSpaceAt(text, contentStart) {
			return mathSpan{}, false
		}
	}

	var end int
	if display {
		closing := strings.Index(text[contentStart:], "$$")
		if closing < 0 {
			return mathSpan{}, false
		}
		end = contentStart + closing
	} else {
		position := contentStart
		for position < len(text) && text[position] != '$' && text[position] != '\n' {
			position++
		}
		if position >= len(text) || text[position] != '$' {
			return mathSpan{}, false
		}
		end = position
	}

	if end == contentStart {
		return mathSpan{}, false
	}
	if !display {
		last, _ := utf8.DecodeLastRuneInString(text[:end])
		if unicode.IsSpace(last) {
			return mathSpan{}, false
		}
	}

	content := text[contentStart:end]
	if !display && !isInlineMathCandidate(content) {
		return mathSpan{}, false
	}
	value, ok := RenderLatex(content)
	if !ok {
		return mathSpan{}, false
	}
	return mathSpan{value: value, end: end + openLength}, true
}

// RenderLatexInText 渲染散文里的数学片段，其余原样保留：
// 围栏代码、行内代码、转义美元符、货币金额以及子集外的表达式逐字节复制。
func RenderLatexInText(text string) string {
	if !strings.Contains(text, "$") {
		return text
	}

	var out strings.Builder
	out.Grow(len(text))
	index := 0
	for index < len(text) {
		character := text[index]
		if character == '`' {
			if _, ok := fenceAt(text, index); ok {
				end := skipFencedCode(text, index)
				out.WriteString(text[index:end])
				index = end
				continue
			}
			end := skipInlineCode(text, index)
			out.WriteString(text[index:end])
			index = end
			continue
		}
		if character == '\\' && index+1 < len(text) && text[index+1] == '$' {
			out.WriteString("\\$")
			index += 2
			continue
		}
		if character == '$' {
			if span, ok := renderMathSpan(text, index); ok {
				out.WriteString(span.value)
				index = span.end
				continue
			}
		}
		out.WriteByte(character)
		index++
	}
	return out.String()
}
