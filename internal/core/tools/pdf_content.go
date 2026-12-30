// PDF 内容流分词与文本抽取：识别文本显示操作符并维护空格/换行状态。
// 来源：core/tools/pdfContent.ts
package tools

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// ContentToken 是内容流里的一个词法单元。
type ContentToken struct {
	Kind   string // string | name | number | array | operator | other
	Bytes  []byte
	Name   string
	Number float64
	Array  []ContentToken
}

type tokenResult struct {
	token ContentToken
	pos   int
}

func skipContentWhitespace(text string, start int) int {
	pos := start
	for pos < len(text) {
		code := text[pos]
		if PDFWhitespace[code] {
			pos++
			continue
		}
		if code == 0x25 {
			for pos < len(text) && text[pos] != 0x0a && text[pos] != 0x0d {
				pos++
			}
			continue
		}
		break
	}
	return pos
}

func readDictToken(text string, start int) tokenResult {
	pos := start + 2
	depth := 1
	for pos < len(text) && depth > 0 {
		if strings.HasPrefix(text[pos:], "<<") {
			depth++
			pos += 2
		} else if strings.HasPrefix(text[pos:], ">>") {
			depth--
			pos += 2
		} else if text[pos] == '(' {
			parser := NewValueParser(text, pos)
			parser.ParseLiteralString()
			pos = parser.Pos
		} else {
			pos++
		}
	}
	return tokenResult{token: ContentToken{Kind: "other"}, pos: pos}
}

func readArrayToken(text string, start int) tokenResult {
	pos := start + 1
	items := []ContentToken{}
	for {
		pos = skipContentWhitespace(text, pos)
		if pos >= len(text) {
			break
		}
		if text[pos] == ']' {
			pos++
			break
		}
		item := readContentToken(text, pos)
		items = append(items, item.token)
		pos = item.pos
	}
	return tokenResult{token: ContentToken{Kind: "array", Array: items}, pos: pos}
}

func readContentToken(text string, start int) tokenResult {
	pos := skipContentWhitespace(text, start)
	if pos >= len(text) {
		return tokenResult{token: ContentToken{Kind: "other"}, pos: pos}
	}
	ch := text[pos]
	switch ch {
	case '(':
		parser := NewValueParser(text, pos)
		value := parser.ParseLiteralString()
		return tokenResult{token: ContentToken{Kind: "string", Bytes: value}, pos: parser.Pos}
	case '<':
		if pos+1 < len(text) && text[pos+1] == '<' {
			return readDictToken(text, pos)
		}
		parser := NewValueParser(text, pos)
		value := parser.ParseHexString()
		return tokenResult{token: ContentToken{Kind: "string", Bytes: value}, pos: parser.Pos}
	case '[':
		return readArrayToken(text, pos)
	case '/':
		end := pos + 1
		for end < len(text) && !PDFWhitespace[text[end]] && !PDFDelimiters[text[end]] {
			end++
		}
		return tokenResult{token: ContentToken{Kind: "name", Name: text[pos+1 : end]}, pos: end}
	}
	if PDFDelimiters[ch] {
		return tokenResult{token: ContentToken{Kind: "other"}, pos: pos + 1}
	}
	return readContentWord(text, pos)
}

var contentNumberRe = regexp.MustCompile(`^[+-]?(?:\d+\.?\d*|\.\d+)$`)

func readContentWord(text string, start int) tokenResult {
	pos := start
	for pos < len(text) && !PDFWhitespace[text[pos]] && !PDFDelimiters[text[pos]] {
		pos++
	}
	word := text[start:pos]
	if word == "" {
		return tokenResult{token: ContentToken{Kind: "other"}, pos: pos + 1}
	}
	if contentNumberRe.MatchString(word) {
		n, _ := strconv.ParseFloat(word, 64)
		return tokenResult{token: ContentToken{Kind: "number", Number: n}, pos: pos}
	}
	return tokenResult{token: ContentToken{Kind: "operator", Name: word}, pos: pos}
}

func tokenizeContent(text string) []ContentToken {
	tokens := []ContentToken{}
	pos := 0
	for pos < len(text) {
		next := readContentToken(text, pos)
		tokens = append(tokens, next.token)
		pos = next.pos
	}
	return tokens
}

type textState struct {
	out      strings.Builder
	pending  string // "", " ", "\n"
	font     FontDecoder
	fontSize float64
	lastX    float64
	lastY    float64
	hasLastX bool
	hasLastY bool
}

func emitText(state *textState, value string) {
	if value == "" {
		return
	}
	current := state.out.String()
	if state.pending == "\n" {
		if len(current) > 0 && !strings.HasSuffix(current, "\n") {
			state.out.WriteByte('\n')
		}
	} else if state.pending == " " && len(current) > 0 && !strings.HasSuffix(current, " ") && !strings.HasSuffix(current, "\n") {
		state.out.WriteByte(' ')
	}
	state.pending = ""
	state.out.WriteString(value)
}

func showBytes(state *textState, data []byte) {
	emitText(state, state.font.Decode(data))
}

func handleFont(state *textState, stack []ContentToken, fonts map[string]FontDecoder) {
	if len(stack) >= 1 {
		sizeToken := stack[len(stack)-1]
		if sizeToken.Kind == "number" {
			state.fontSize = math.Abs(sizeToken.Number)
		}
	}
	if len(stack) >= 2 {
		nameToken := stack[len(stack)-2]
		if nameToken.Kind == "name" {
			if font, ok := fonts[nameToken.Name]; ok {
				state.font = font
			}
		}
	}
}

func handleTJ(state *textState, stack []ContentToken) {
	if len(stack) == 0 {
		return
	}
	operand := stack[len(stack)-1]
	if operand.Kind != "array" {
		return
	}
	for _, item := range operand.Array {
		if item.Kind == "string" {
			showBytes(state, item.Bytes)
		} else if item.Kind == "number" && item.Number <= -120 {
			if state.pending == "" {
				state.pending = " "
			}
		}
	}
}

func handleMove(position string, state *textState, stack []ContentToken) {
	if position == "td" {
		if len(stack) < 2 {
			return
		}
		tx := stack[len(stack)-2]
		ty := stack[len(stack)-1]
		if tx.Kind != "number" || ty.Kind != "number" {
			return
		}
		if math.Abs(ty.Number) > 0.01 {
			state.pending = "\n"
		} else if tx.Number > state.fontSize*0.6 && state.pending == "" {
			state.pending = " "
		}
		return
	}
	var f, e ContentToken
	hasF := len(stack) >= 1
	hasE := len(stack) >= 2
	if hasF {
		f = stack[len(stack)-1]
	}
	if hasE {
		e = stack[len(stack)-2]
	}
	if hasF && f.Kind == "number" {
		if state.hasLastY && math.Abs(f.Number-state.lastY) > 0.01 {
			state.pending = "\n"
		} else if hasE && e.Kind == "number" && state.hasLastX && e.Number-state.lastX > state.fontSize*0.6 && state.pending == "" {
			state.pending = " "
		}
		state.lastY = f.Number
		state.hasLastY = true
	}
	if hasE && e.Kind == "number" {
		state.lastX = e.Number
		state.hasLastX = true
	}
}

func dispatchOperator(state *textState, operator string, stack []ContentToken, fonts map[string]FontDecoder) {
	switch operator {
	case "Tf":
		handleFont(state, stack, fonts)
	case "Tj":
		if len(stack) > 0 {
			operand := stack[len(stack)-1]
			if operand.Kind == "string" {
				showBytes(state, operand.Bytes)
			}
		}
	case "'", `"`:
		state.pending = "\n"
		if len(stack) > 0 {
			operand := stack[len(stack)-1]
			if operand.Kind == "string" {
				showBytes(state, operand.Bytes)
			}
		}
	case "TJ":
		handleTJ(state, stack)
	case "Td", "TD":
		handleMove("td", state, stack)
	case "Tm":
		handleMove("tm", state, stack)
	case "T*":
		state.pending = "\n"
	}
}

var (
	crlfRe       = regexp.MustCompile(`\r\n?`)
	spaceTabRe   = regexp.MustCompile(`[ \t]+`)
	multiNewline = regexp.MustCompile(`\n{3,}`)
)

func cleanExtractedText(out string) string {
	out = crlfRe.ReplaceAllString(out, "\n")
	lines := strings.Split(out, "\n")
	for i, line := range lines {
		line = spaceTabRe.ReplaceAllString(line, " ")
		lines[i] = strings.TrimSpace(line)
	}
	out = strings.Join(lines, "\n")
	// Go 的 RE2 不支持 lookahead，按捕获组后向前看手动实现同样的 CJK 间空格消除。
	out = collapseCJKSpaces(out)
	out = multiNewline.ReplaceAllString(out, "\n\n")
	return strings.TrimSpace(out)
}

func isCJK(r rune) bool {
	return (r >= 0x2e80 && r <= 0x9fff) || (r >= 0xf900 && r <= 0xfaff) || (r >= 0xff00 && r <= 0xffef)
}

func collapseCJKSpaces(text string) string {
	runes := []rune(text)
	out := make([]rune, 0, len(runes))
	for i, r := range runes {
		if r == ' ' && len(out) > 0 && i+1 < len(runes) && isCJK(out[len(out)-1]) && isCJK(runes[i+1]) {
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

// ExtractStreamText 从页面内容流中抽取文本。
func ExtractStreamText(content []byte, fonts map[string]FontDecoder) string {
	text := latin1String(content)
	state := &textState{
		font:     LATIN1_FALLBACK,
		fontSize: 12,
	}
	stack := []ContentToken{}
	for _, token := range tokenizeContent(text) {
		if token.Kind != "operator" {
			stack = append(stack, token)
			continue
		}
		if token.Name == "true" || token.Name == "false" || token.Name == "null" {
			stack = append(stack, ContentToken{Kind: "other"})
			continue
		}
		dispatchOperator(state, token.Name, stack, fonts)
		stack = stack[:0]
	}
	return cleanExtractedText(state.out.String())
}
