// LaTeX 数学公式的终端文本渲染（支持子集之外的输入原样返回）。
//
// LaTeX math, rendered as terminal text.
//
// A model writes math as `$...$` or `$$...$$`, and the terminal has no
// typesetting engine. This module maps a fixed, documented subset onto Unicode
// and passes everything else through untouched: a reader sees either a finished
// expression or the source they already had, never a half-converted one.
//
// `RenderLatex` answers for one expression and returns ok=false when the
// subset does not cover it, so a caller can keep the original bytes.
// `latex_text.go` is the prose side: it finds the spans and applies this.
//
// Nothing here consults terminal width, colour, locale or renderer state: the
// same input always produces the same string. Fractions are linear (`1/2`), not
// stacked, and matrices and other environments are deliberately outside the
// subset (see docs/cli/tui.mdx).
//
// 来源：extensions/cli/src/ui/latex.ts
package ui

import (
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf16"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
)

// MaxExpressionLength 之外的长表达式原样返回；一段话不是公式。
const MaxExpressionLength = 4000

// MaxNestingDepth 之外的深层嵌套原样返回，避免爆栈。
const MaxNestingDepth = 32

// escapedCharacters 前加反斜杠时直接打印该字符本身。
var escapedCharacters = map[string]struct{}{
	"{": {}, "}": {}, "$": {}, "%": {}, "#": {}, "_": {}, "&": {},
}

const (
	namedOperatorStart = "\U000F0004"
	namedOperatorEnd   = "\U000F0005"
)

var (
	errUnsupportedExpression = errors.New("unsupported LaTeX expression")

	scriptEqualsPattern    = regexp.MustCompile(`\s*([=+\-])\s*`)
	lettersOnlyPattern     = regexp.MustCompile(`^[A-Za-z]+$`)
	simpleTopPattern       = regexp.MustCompile(`^[\p{L}\p{N}.]+$`)
	simpleBottomPattern    = regexp.MustCompile(`^[\p{N}.]+$`)
	horizontalSpacePattern = regexp.MustCompile(`[ \t]+`)
)

func replaceCharacters(value string, replacements map[string]string) (string, bool) {
	var b strings.Builder
	for _, r := range value {
		replacement, ok := replacements[string(r)]
		if !ok {
			return "", false
		}
		b.WriteString(replacement)
	}
	return b.String(), true
}

func normalizeScriptValue(value string) string {
	return scriptEqualsPattern.ReplaceAllString(strings.TrimSpace(value), "$1")
}

func formatUnicodeScript(value string, kind string) (string, bool) {
	if kind == "sub" {
		return replaceCharacters(normalizeScriptValue(value), Subscripts)
	}
	return replaceCharacters(normalizeScriptValue(value), Superscripts)
}

func formatScript(value string, kind string) string {
	normalized := normalizeScriptValue(value)
	if unicode, ok := formatUnicodeScript(normalized, kind); ok {
		return unicode
	}
	prefix := "^"
	if kind == "sub" {
		prefix = "_"
	}
	if utf16Length(normalized) == 1 || (kind == "sub" && lettersOnlyPattern.MatchString(normalized)) {
		return prefix + normalized
	}
	return prefix + "(" + normalized + ")"
}

func formatFraction(numerator, denominator string) string {
	top := strings.TrimSpace(numerator)
	bottom := strings.TrimSpace(denominator)
	simpleTop := simpleTopPattern.MatchString(top)
	simpleBottom := simpleBottomPattern.MatchString(bottom) || utf16Length(bottom) == 1
	topText := top
	if !simpleTop {
		topText = "(" + top + ")"
	}
	bottomText := bottom
	if !simpleBottom {
		bottomText = "(" + bottom + ")"
	}
	return topText + "/" + bottomText
}

func formatRoot(value string, symbol ...string) string {
	rootSymbol := "\u221a"
	if len(symbol) > 0 {
		rootSymbol = symbol[0]
	}
	trimmed := strings.TrimSpace(value)
	if simpleTopPattern.MatchString(trimmed) {
		return rootSymbol + trimmed
	}
	return rootSymbol + "(" + trimmed + ")"
}

// normalizeOutput 合并标记产生的空格与换行两侧空白。
func normalizeOutput(value string) string {
	runes := []rune(value)
	startMark := []rune(namedOperatorStart)[0]
	endMark := []rune(namedOperatorEnd)[0]

	isOperandRune := func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsNumber(r) || r == ')' || r == ']'
	}

	// NAMED_OPERATOR_LEFT_SPACING：记号前是字母/数字/右括号时，在记号处留空格。
	spaced := make([]rune, 0, len(runes))
	for i, r := range runes {
		if r == startMark && i > 0 && isOperandRune(runes[i-1]) {
			// 前一个记号已经写入 spaced；TS 的 lookbehind 看的是原文前一个字符。
			spaced = append(spaced, ' ')
			continue
		}
		spaced = append(spaced, r)
	}
	// replaceAll(NAMED_OPERATOR_START, "")
	filtered := spaced[:0]
	for _, r := range spaced {
		if r != startMark {
			filtered = append(filtered, r)
		}
	}
	// NAMED_OPERATOR_RIGHT_SPACING：记号后是字母/数字/√ 时，把记号换成空格。
	rightSpaced := make([]rune, 0, len(filtered))
	for i, r := range filtered {
		if r == endMark && i+1 < len(filtered) {
			next := filtered[i+1]
			if unicode.IsLetter(next) || unicode.IsNumber(next) || next == '\u221a' {
				rightSpaced = append(rightSpaced, ' ')
				continue
			}
		}
		rightSpaced = append(rightSpaced, r)
	}
	// replaceAll(NAMED_OPERATOR_END, "")
	result := make([]rune, 0, len(rightSpaced))
	for _, r := range rightSpaced {
		if r != endMark {
			result = append(result, r)
		}
	}

	lines := strings.Split(string(result), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimSpace(horizontalSpacePattern.ReplaceAllString(line, " "))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

type latexParser struct {
	source   []rune
	position int
	nesting  int
}

func newLatexParser(source string) *latexParser {
	return &latexParser{source: []rune(source)}
}

func (p *latexParser) render() (string, error) {
	value, err := p.parseSequence(false)
	if err != nil {
		return "", err
	}
	if p.position < len(p.source) {
		return "", errUnsupportedExpression
	}
	return value, nil
}

func (p *latexParser) enter() error {
	p.nesting++
	if p.nesting > MaxNestingDepth {
		return errUnsupportedExpression
	}
	return nil
}

func (p *latexParser) leave() {
	p.nesting--
}

func (p *latexParser) skipSpaces() {
	for p.position < len(p.source) && unicode.IsSpace(p.source[p.position]) {
		p.position++
	}
}

func (p *latexParser) parseSequence(nested bool) (string, error) {
	var b strings.Builder
	for p.position < len(p.source) {
		character := p.source[p.position]
		if character == '}' {
			p.position++
			return b.String(), nil
		}
		if character == '{' {
			if err := p.enter(); err != nil {
				return "", err
			}
			p.position++
			value, err := p.parseSequence(true)
			if err != nil {
				return "", err
			}
			p.leave()
			b.WriteString(value)
			continue
		}
		if character == '\\' {
			value, err := p.parseCommand()
			if err != nil {
				return "", err
			}
			b.WriteString(value)
			continue
		}
		if character == '^' || character == '_' {
			p.position++
			script, err := p.parseScripts(character)
			if err != nil {
				return "", err
			}
			current := b.String()
			// A named operator keeps its scripts inside its own markers, so the
			// spacing pass still sees where the operator ends.
			if strings.HasSuffix(current, namedOperatorEnd) {
				b.Reset()
				b.WriteString(current[:len(current)-len(namedOperatorEnd)])
				b.WriteString(script)
				b.WriteString(namedOperatorEnd)
			} else {
				b.Reset()
				b.WriteString(strings.TrimRightFunc(current, unicode.IsSpace))
				b.WriteString(script)
			}
			continue
		}
		if character == '~' {
			p.position++
			b.WriteString(" ")
			continue
		}
		if character == '&' {
			p.position++
			continue
		}
		if character == '=' || character == '<' || character == '>' {
			p.position++
			current := strings.TrimRightFunc(b.String(), unicode.IsSpace)
			b.Reset()
			b.WriteString(current)
			b.WriteString(" ")
			b.WriteRune(character)
			b.WriteString(" ")
			continue
		}
		if unicode.IsSpace(character) {
			p.skipSpaces()
			b.WriteString(" ")
			continue
		}
		b.WriteRune(character)
		p.position++
	}
	if nested {
		return "", errUnsupportedExpression
	}
	return b.String(), nil
}

func (p *latexParser) nextScriptMarker() (rune, bool) {
	position := p.position
	for position < len(p.source) && (p.source[position] == ' ' || p.source[position] == '\t') {
		position++
	}
	if position >= len(p.source) {
		return 0, false
	}
	character := p.source[position]
	if character != '^' && character != '_' {
		return 0, false
	}
	p.position = position + 1
	return character, true
}

func (p *latexParser) parseLimits(initial rune) (lower string, hasLower bool, upper string, hasUpper bool, err error) {
	marker := initial
	hasMarker := initial != 0
	if !hasMarker {
		marker, hasMarker = p.nextScriptMarker()
	}
	for hasMarker {
		value, argErr := p.parseArgument()
		if argErr != nil {
			return "", false, "", false, argErr
		}
		if marker == '_' {
			if hasLower {
				return "", false, "", false, errUnsupportedExpression
			}
			lower, hasLower = value, true
		} else {
			if hasUpper {
				return "", false, "", false, errUnsupportedExpression
			}
			upper, hasUpper = value, true
		}
		marker, hasMarker = p.nextScriptMarker()
	}
	return lower, hasLower, upper, hasUpper, nil
}

func (p *latexParser) parseScripts(initial rune) (string, error) {
	lower, hasLower, upper, hasUpper, err := p.parseLimits(initial)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if hasLower {
		b.WriteString(formatScript(lower, "sub"))
	}
	if hasUpper {
		b.WriteString(formatScript(upper, "sup"))
	}
	return b.String(), nil
}

func (p *latexParser) parseOperatorValue(operator, lowerStyle string, spaced bool) (string, error) {
	lower, hasLower, upper, hasUpper, err := p.parseLimits(0)
	if err != nil {
		return "", err
	}
	rendered := operator
	if hasLower {
		value := strings.ReplaceAll(lower, " ", "")
		if lowerStyle == "bracket" {
			rendered += "[" + value + "]"
		} else {
			rendered += formatScript(value, "sub")
		}
	}
	if hasUpper {
		rendered += formatScript(strings.ReplaceAll(upper, " ", ""), "sup")
	}
	if spaced {
		return " " + rendered + " ", nil
	}
	return rendered, nil
}

func (p *latexParser) parseArgument() (string, error) {
	p.skipSpaces()
	if p.position >= len(p.source) {
		return "", errUnsupportedExpression
	}
	character := p.source[p.position]
	if character == '{' {
		if err := p.enter(); err != nil {
			return "", err
		}
		p.position++
		value, err := p.parseSequence(true)
		if err != nil {
			return "", err
		}
		p.leave()
		return value, nil
	}
	if character == '\\' {
		return p.parseCommand()
	}
	if character == '}' {
		return "", errUnsupportedExpression
	}
	p.position++
	return string(character), nil
}

func (p *latexParser) parseOptionalArgument() (string, bool, error) {
	position := p.position
	for position < len(p.source) && (p.source[position] == ' ' || p.source[position] == '\t') {
		position++
	}
	if position >= len(p.source) || p.source[position] != '[' {
		return "", false, nil
	}
	end := -1
	for i := position + 1; i < len(p.source); i++ {
		if p.source[i] == ']' {
			end = i
			break
		}
	}
	if end < 0 {
		return "", false, errUnsupportedExpression
	}
	value := string(p.source[position+1 : end])
	p.position = end + 1
	rendered, err := newLatexParser(value).render()
	if err != nil {
		return "", false, err
	}
	return rendered, true, nil
}

func (p *latexParser) parseCommand() (string, error) {
	p.position++
	if p.position >= len(p.source) {
		return "", errUnsupportedExpression
	}
	first := p.source[p.position]
	if first == '\n' || first == '\r' {
		return p.parseLineBreak(first), nil
	}
	command := p.readCommandName(first)
	if literal, ok := p.parseLiteralCommand(command); ok {
		return literal, nil
	}
	if _, ok := LimitOperators[command]; ok {
		return p.parseOperatorValue(command, "bracket", true)
	}
	if symbol, ok := Symbols[command]; ok {
		return p.parseSymbol(command, symbol)
	}
	if command == "not" {
		return p.parseNegation()
	}
	if _, ok := NamedOperators[command]; ok {
		return p.parseNamedOperator(command)
	}
	if command == "begin" {
		return p.parseEnvironment()
	}
	if structure, ok, err := p.parseStructureCommand(command); err != nil {
		return "", err
	} else if ok {
		return structure, nil
	}
	return "", errUnsupportedExpression
}

func (p *latexParser) parseLineBreak(first rune) string {
	p.position++
	if first == '\r' && p.position < len(p.source) && p.source[p.position] == '\n' {
		p.position++
	}
	return " "
}

func isASCIILetter(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z')
}

func (p *latexParser) readCommandName(first rune) string {
	if !isASCIILetter(first) {
		p.position++
		return string(first)
	}
	start := p.position
	for p.position < len(p.source) && isASCIILetter(p.source[p.position]) {
		p.position++
	}
	return string(p.source[start:p.position])
}

func has(set map[string]struct{}, key string) bool {
	_, ok := set[key]
	return ok
}

// parseLiteralCommand 处理打印固定字符串且不再消费参数的命令。
func (p *latexParser) parseLiteralCommand(command string) (string, bool) {
	if command == "\\" {
		// `\\*` 与 `\\[4pt]` 的行距参数一并吃掉。
		if p.position < len(p.source) && p.source[p.position] == '*' {
			p.position++
		}
		if p.position < len(p.source) && p.source[p.position] == '[' {
			for position := p.position + 1; position < len(p.source); position++ {
				if p.source[position] == ']' {
					p.position = position + 1
					break
				}
			}
		}
		return "\n", true
	}
	if has(SpacingCommands, command) {
		return " ", true
	}
	if has(NegativeSpacingCommands, command) {
		return "", true
	}
	if has(FontSwitchCommands, command) {
		p.skipSpaces()
		return "", true
	}
	if has(IgnoredCommands, command) {
		return "", true
	}
	if has(escapedCharacters, command) {
		return command, true
	}
	if command == "|" {
		return "\u2016", true
	}
	return "", false
}

func (p *latexParser) parseNegation() (string, error) {
	value, err := p.parseArgument()
	if err != nil {
		return "", err
	}
	value = strings.TrimSpace(value)
	if negated, ok := NegatedSymbols[value]; ok {
		return " " + negated + " ", nil
	}
	characters := []rune(value)
	if len(characters) == 0 {
		return "", errUnsupportedExpression
	}
	return " " + string(characters[0]) + "\u0338" + string(characters[1:]) + " ", nil
}

func (p *latexParser) parseSymbol(command, symbol string) (string, error) {
	if has(DisplayLimitSymbols, command) {
		return p.parseOperatorValue(symbol, "script", false)
	}
	if command == "cdot" || command == "times" || has(RelationCommands, command) {
		return " " + symbol + " ", nil
	}
	return symbol, nil
}

// parseStructureCommand 处理读取参数并用参数构造结果的命令。
// 返回的 ok 表示命令是否被识别。
func (p *latexParser) parseStructureCommand(command string) (string, bool, error) {
	if has(SizeCommands, command) {
		return "", true, nil
	}
	if command == "left" || command == "middle" || command == "right" {
		if p.position < len(p.source) && p.source[p.position] == '.' {
			p.position++
		}
		return "", true, nil
	}
	if command == "frac" || command == "dfrac" || command == "tfrac" {
		numerator, err := p.parseArgument()
		if err != nil {
			return "", true, err
		}
		denominator, err := p.parseArgument()
		if err != nil {
			return "", true, err
		}
		return formatFraction(numerator, denominator), true, nil
	}
	if command == "sqrt" {
		value, err := p.parseRoot()
		return value, true, err
	}
	if command == "boxed" || command == "fbox" {
		value, err := p.parseArgument()
		if err != nil {
			return "", true, err
		}
		return "[" + strings.TrimSpace(value) + "]", true, nil
	}
	if command == "binom" || command == "dbinom" || command == "tbinom" {
		top, err := p.parseArgument()
		if err != nil {
			return "", true, err
		}
		bottom, err := p.parseArgument()
		if err != nil {
			return "", true, err
		}
		return "(" + strings.TrimSpace(top) + " choose " + strings.TrimSpace(bottom) + ")", true, nil
	}
	if accent, ok := Accents[command]; ok {
		value, err := p.parseArgument()
		if err != nil {
			return "", true, err
		}
		if utf16Length(value) == 1 {
			return value + accent, true, nil
		}
		return command + "(" + value + ")", true, nil
	}
	if command == "mathbb" {
		value, err := p.parseBlackboard()
		return value, true, err
	}
	if command == "operatorname" {
		if p.position < len(p.source) && p.source[p.position] == '*' {
			p.position++
		}
		value, err := p.parseArgument()
		if err != nil {
			return "", true, err
		}
		value, err = p.parseNamedOperator(strings.TrimSpace(value))
		return value, true, err
	}
	if command == "mod" || command == "bmod" {
		return " mod ", true, nil
	}
	if command == "pmod" || command == "pod" {
		value, err := p.parseArgument()
		if err != nil {
			return "", true, err
		}
		trimmed := strings.TrimSpace(value)
		if command == "pmod" {
			return " (mod " + trimmed + ")", true, nil
		}
		return " (" + trimmed + ")", true, nil
	}
	if command == "overset" || command == "stackrel" {
		value, err := p.parseOverlay("sup")
		return value, true, err
	}
	if command == "underset" {
		value, err := p.parseOverlay("sub")
		return value, true, err
	}
	if has(PlainWrappers, command) {
		value, err := p.parseWrapper(command)
		return value, true, err
	}
	return "", false, nil
}

func (p *latexParser) parseRoot() (string, error) {
	degree, hasDegree, err := p.parseOptionalArgument()
	if err != nil {
		return "", err
	}
	degree = strings.TrimSpace(degree)
	value, err := p.parseArgument()
	if err != nil {
		return "", err
	}
	if !hasDegree || degree == "" || degree == "2" {
		return formatRoot(value), nil
	}
	if degree == "3" {
		return formatRoot(value, "\u221b"), nil
	}
	if degree == "4" {
		return formatRoot(value, "\u221c"), nil
	}
	return formatScript(degree, "sup") + formatRoot(value), nil
}

func (p *latexParser) parseBlackboard() (string, error) {
	value, err := p.parseArgument()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range strings.TrimSpace(value) {
		if mapped, ok := Blackboard[string(r)]; ok {
			b.WriteString(mapped)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String(), nil
}

func (p *latexParser) parseOverlay(kind string) (string, error) {
	script, err := p.parseArgument()
	if err != nil {
		return "", err
	}
	value, err := p.parseArgument()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(value) + formatScript(script, kind), nil
}

func (p *latexParser) parseWrapper(command string) (string, error) {
	value, err := p.parseArgument()
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(command, "text") || command == "mbox" {
		return value, nil
	}
	return strings.TrimSpace(value), nil
}

func (p *latexParser) parseNamedOperator(name string) (string, error) {
	lower, hasLower, upper, hasUpper, err := p.parseLimits(0)
	if err != nil {
		return "", err
	}
	body := name
	if hasLower {
		body += formatScript(strings.ReplaceAll(lower, " ", ""), "sub")
	}
	if hasUpper {
		body += formatScript(strings.ReplaceAll(upper, " ", ""), "sup")
	}
	return namedOperatorStart + body + namedOperatorEnd, nil
}

// parseEnvironment 读取 `\\begin{name} ... \\end{name}` 并逐行渲染（aligned、cases、矩阵等）。
func (p *latexParser) parseEnvironment() (string, error) {
	name, err := p.parseEnvironmentName()
	if err != nil {
		return "", err
	}
	closing := []rune("\\end{" + name + "}")
	end := -1
	for i := p.position; i+len(closing) <= len(p.source); i++ {
		matched := true
		for j := range closing {
			if p.source[i+j] != closing[j] {
				matched = false
				break
			}
		}
		if matched {
			end = i
			break
		}
	}
	if end < 0 {
		return "", errUnsupportedExpression
	}
	body := string(p.source[p.position:end])
	p.position = end + len(closing)
	return renderLatexEnvironment(name, body)
}

func (p *latexParser) parseEnvironmentName() (string, error) {
	p.skipSpaces()
	if p.position >= len(p.source) || p.source[p.position] != '{' {
		return "", errUnsupportedExpression
	}
	start := p.position + 1
	for position := start; position < len(p.source); position++ {
		if p.source[position] == '}' {
			p.position = position + 1
			return string(p.source[start:position]), nil
		}
	}
	return "", errUnsupportedExpression
}

// splitLatexRows 按顶层 `\\\\` 切行，并去掉行尾的 `[4pt]` 行距参数。
func splitLatexRows(body string) []string {
	runes := []rune(body)
	rows := make([]string, 0, 4)
	var current strings.Builder
	depth := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '{' {
			depth++
		} else if r == '}' && depth > 0 {
			depth--
		}
		if r == '\\' && i+1 < len(runes) && runes[i+1] == '\\' && depth == 0 {
			i++
			if i+1 < len(runes) && runes[i+1] == '*' {
				i++
			}
			if i+1 < len(runes) && runes[i+1] == '[' {
				for j := i + 1; j < len(runes); j++ {
					if runes[j] == ']' {
						i = j
						break
					}
				}
			}
			rows = append(rows, current.String())
			current.Reset()
			continue
		}
		current.WriteRune(r)
	}
	rows = append(rows, current.String())
	for len(rows) > 0 && strings.TrimSpace(rows[0]) == "" {
		rows = rows[1:]
	}
	for len(rows) > 0 && strings.TrimSpace(rows[len(rows)-1]) == "" {
		rows = rows[:len(rows)-1]
	}
	return rows
}

// splitLatexCells 按顶层 `&` 切分对齐列。
func splitLatexCells(row string) []string {
	runes := []rune(row)
	cells := make([]string, 0, 2)
	var current strings.Builder
	depth := 0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '{' {
			depth++
		} else if r == '}' && depth > 0 {
			depth--
		}
		if r == '&' && depth == 0 {
			cells = append(cells, current.String())
			current.Reset()
			continue
		}
		current.WriteRune(r)
	}
	cells = append(cells, current.String())
	return cells
}

func renderLatexEnvironment(name, body string) (string, error) {
	base := strings.TrimSuffix(name, "*")
	rows := splitLatexRows(body)
	rendered := make([][]string, 0, len(rows))
	for _, row := range rows {
		cells := splitLatexCells(row)
		out := make([]string, 0, len(cells))
		for _, cell := range cells {
			trimmed := strings.TrimSpace(cell)
			if trimmed == "" {
				out = append(out, "")
				continue
			}
			value, err := newLatexParser(trimmed).render()
			if err != nil {
				return "", err
			}
			out = append(out, strings.TrimSpace(value))
		}
		rendered = append(rendered, out)
	}
	switch base {
	case "aligned", "align", "split", "eqnarray":
		// 第一列右对齐到 `=`，后续列左对齐。
		maxFirst := 0
		for _, cells := range rendered {
			if len(cells) > 1 {
				if w := uiutils.GetCachedStringWidth(cells[0]); w > maxFirst {
					maxFirst = w
				}
			}
		}
		lines := make([]string, 0, len(rendered))
		for _, cells := range rendered {
			if len(cells) == 1 {
				lines = append(lines, cells[0])
				continue
			}
			padding := maxFirst - uiutils.GetCachedStringWidth(cells[0])
			if padding < 0 {
				padding = 0
			}
			lines = append(lines, strings.Repeat(" ", padding)+cells[0]+" "+strings.Join(cells[1:], " "))
		}
		return strings.Join(lines, "\n"), nil
	case "cases":
		lines := make([]string, 0, len(rendered))
		for index, cells := range rendered {
			prefix := "  "
			if index == 0 {
				prefix = "{ "
			}
			lines = append(lines, prefix+strings.Join(cells, "  "))
		}
		return strings.Join(lines, "\n"), nil
	case "matrix", "pmatrix", "bmatrix", "vmatrix", "Bmatrix", "Vmatrix", "smallmatrix":
		left, right := "", ""
		switch base {
		case "pmatrix":
			left, right = "(", ")"
		case "bmatrix":
			left, right = "[", "]"
		case "vmatrix":
			left, right = "|", "|"
		case "Bmatrix":
			left, right = "{", "}"
		case "Vmatrix":
			left, right = "‖", "‖"
		}
		lines := make([]string, 0, len(rendered))
		for _, cells := range rendered {
			lines = append(lines, left+strings.Join(cells, "  ")+right)
		}
		return strings.Join(lines, "\n"), nil
	case "equation", "gather", "multline":
		lines := make([]string, 0, len(rendered))
		for _, cells := range rendered {
			lines = append(lines, strings.Join(cells, " "))
		}
		return strings.Join(lines, "\n"), nil
	}
	return "", errUnsupportedExpression
}

// RenderLatex 把一个 LaTeX 表达式（分隔符之间的部分）渲染成 Unicode 文本；
// 使用了子集之外的内容或格式错误时 ok 为 false。
func RenderLatex(source string) (string, bool) {
	if strings.TrimSpace(source) == "" || utf16Length(source) > MaxExpressionLength {
		return "", false
	}
	rendered, err := newLatexParser(source).render()
	if err != nil {
		return "", false
	}
	normalized := normalizeOutput(rendered)
	if normalized == "" {
		return "", false
	}
	return normalized, true
}

// utf16Length 与 JS 的 string.length 一致（按 UTF-16 码元计数）。
func utf16Length(text string) int {
	return len(utf16.Encode([]rune(text)))
}
