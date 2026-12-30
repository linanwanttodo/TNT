// 输入缓冲区：文本、光标、粘贴折叠占位符、图片变换与可视化换行布局。
//
// 移植自 gemini-cli 的 text-buffer.ts（README 原注释见 TS）。
// 来源：extensions/cli/src/ui/components/text-buffer.ts
package components

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/mattn/go-runewidth"
)

// LARGE_PASTE_LINE_THRESHOLD / LARGE_PASTE_CHAR_THRESHOLD 是粘贴折叠阈值。
const LARGE_PASTE_LINE_THRESHOLD = 5
const LARGE_PASTE_CHAR_THRESHOLD = 500

// PASTED_TEXT_PLACEHOLDER_REGEX 匹配粘贴占位符。
var PASTED_TEXT_PLACEHOLDER_REGEX = regexp.MustCompile(`\[Pasted Text: \d+ (?:lines|chars)(?: #\d+)?\]`)

// ExpandPastePlaceholders 把占位符替换回真实粘贴内容。
func ExpandPastePlaceholders(text string, pastedContent map[string]string) string {
	return PASTED_TEXT_PLACEHOLDER_REGEX.ReplaceAllStringFunc(text, func(match string) string {
		if content, ok := pastedContent[match]; ok && content != "" {
			return content
		}
		return match
	})
}

// Direction 是光标移动方向。
type Direction string

const (
	DirLeft      Direction = "left"
	DirRight     Direction = "right"
	DirUp        Direction = "up"
	DirDown      Direction = "down"
	DirWordLeft  Direction = "wordLeft"
	DirWordRight Direction = "wordRight"
	DirHome      Direction = "home"
	DirEnd       Direction = "end"
)

func tbToRunes(text string) []rune { return []rune(text) }
func tbCpLen(text string) int      { return utf8.RuneCountInString(text) }
func tbCpSlice(text string, start int, end ...int) string {
	runes := []rune(text)
	if start < 0 {
		start = 0
	}
	if start > len(runes) {
		return ""
	}
	stop := len(runes)
	if len(end) > 0 && end[0] < stop {
		stop = end[0]
	}
	if stop < start {
		stop = start
	}
	return string(runes[start:stop])
}

func tbIsWordCharStrict(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}
func tbIsWhitespace(r rune) bool { return unicode.IsSpace(r) }
func tbIsCombiningMark(r rune) bool {
	return unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Me, r)
}
func tbIsWordCharWithCombining(r rune) bool {
	return tbIsWordCharStrict(r) || tbIsCombiningMark(r)
}

// GetCharScript 返回字符所属文字系统（与 TS 的简化分类一致）。
func GetCharScript(r rune) string {
	switch {
	case unicode.Is(unicode.Latin, r):
		return "latin"
	case unicode.Is(unicode.Han, r):
		return "han"
	case unicode.Is(unicode.Arabic, r):
		return "arabic"
	case unicode.Is(unicode.Hiragana, r):
		return "hiragana"
	case unicode.Is(unicode.Katakana, r):
		return "katakana"
	case unicode.Is(unicode.Cyrillic, r):
		return "cyrillic"
	}
	return "other"
}

// IsDifferentScript 判断两个单词字符是否属于不同文字系统。
func IsDifferentScript(a, b rune) bool {
	if !tbIsWordCharStrict(a) || !tbIsWordCharStrict(b) {
		return false
	}
	return GetCharScript(a) != GetCharScript(b)
}

// FindNextWordStartInLine 返回行内下一个单词起点。
func FindNextWordStartInLine(line string, col int) (int, bool) {
	chars := tbToRunes(line)
	i := col
	if i >= len(chars) {
		return 0, false
	}
	current := chars[i]
	if tbIsWordCharStrict(current) {
		for i < len(chars) && tbIsWordCharWithCombining(chars[i]) {
			if i+1 < len(chars) && tbIsWordCharStrict(chars[i+1]) && IsDifferentScript(chars[i], chars[i+1]) {
				i++
				break
			}
			i++
		}
	} else if !tbIsWhitespace(current) {
		for i < len(chars) && !tbIsWordCharStrict(chars[i]) && !tbIsWhitespace(chars[i]) {
			i++
		}
	}
	for i < len(chars) && tbIsWhitespace(chars[i]) {
		i++
	}
	if i < len(chars) {
		return i, true
	}
	return 0, false
}

// FindPrevWordStartInLine 返回行内上一个单词起点。
func FindPrevWordStartInLine(line string, col int) (int, bool) {
	chars := tbToRunes(line)
	i := col
	if i <= 0 {
		return 0, false
	}
	i--
	for i >= 0 && tbIsWhitespace(chars[i]) {
		i--
	}
	if i < 0 {
		return 0, false
	}
	if tbIsWordCharStrict(chars[i]) {
		for i >= 0 && tbIsWordCharStrict(chars[i]) {
			if i-1 >= 0 && tbIsWordCharStrict(chars[i-1]) && IsDifferentScript(chars[i], chars[i-1]) {
				return i, true
			}
			i--
		}
		return i + 1, true
	}
	for i >= 0 && !tbIsWordCharStrict(chars[i]) && !tbIsWhitespace(chars[i]) {
		i--
	}
	return i + 1, true
}

// FindWordEndInLine 返回行内当前/下一个单词结尾。
func FindWordEndInLine(line string, col int) (int, bool) {
	chars := tbToRunes(line)
	i := col
	nextBaseCharIdx := i + 1
	for nextBaseCharIdx < len(chars) && tbIsCombiningMark(chars[nextBaseCharIdx]) {
		nextBaseCharIdx++
	}
	atEndOfWordChar := i < len(chars) && tbIsWordCharWithCombining(chars[i]) &&
		(nextBaseCharIdx >= len(chars) || !tbIsWordCharStrict(chars[nextBaseCharIdx]) ||
			(tbIsWordCharStrict(chars[i]) && IsDifferentScript(chars[i], chars[nextBaseCharIdx])))
	atEndOfPunctuation := i < len(chars) && !tbIsWordCharWithCombining(chars[i]) && !tbIsWhitespace(chars[i]) &&
		(i+1 >= len(chars) || tbIsWhitespace(chars[i+1]) || tbIsWordCharWithCombining(chars[i+1]))
	if atEndOfWordChar || atEndOfPunctuation {
		i++
		for i < len(chars) && tbIsCombiningMark(chars[i]) {
			i++
		}
		for i < len(chars) && tbIsWhitespace(chars[i]) {
			i++
		}
	}
	if i < len(chars) && !tbIsWordCharWithCombining(chars[i]) {
		for i < len(chars) && tbIsWhitespace(chars[i]) {
			i++
		}
	}
	foundWord := false
	lastBaseCharPos := -1
	if i < len(chars) && tbIsWordCharWithCombining(chars[i]) {
		for i < len(chars) && tbIsWordCharWithCombining(chars[i]) {
			foundWord = true
			if tbIsWordCharStrict(chars[i]) {
				lastBaseCharPos = i
			}
			if i+1 < len(chars) && tbIsWordCharStrict(chars[i+1]) && IsDifferentScript(chars[i], chars[i+1]) {
				i++
				if tbIsWordCharStrict(chars[i-1]) {
					lastBaseCharPos = i - 1
				}
				break
			}
			i++
		}
	} else if i < len(chars) && !tbIsWhitespace(chars[i]) {
		for i < len(chars) && !tbIsWordCharStrict(chars[i]) && !tbIsWhitespace(chars[i]) {
			foundWord = true
			lastBaseCharPos = i
			i++
		}
	}
	if foundWord && lastBaseCharPos >= col {
		return lastBaseCharPos, true
	}
	return 0, false
}

// FindNextBigWordStartInLine 返回行内下一个大单词（空白分隔）起点。
func FindNextBigWordStartInLine(line string, col int) (int, bool) {
	chars := tbToRunes(line)
	i := col
	if i >= len(chars) {
		return 0, false
	}
	if !tbIsWhitespace(chars[i]) {
		for i < len(chars) && !tbIsWhitespace(chars[i]) {
			i++
		}
	}
	for i < len(chars) && tbIsWhitespace(chars[i]) {
		i++
	}
	if i < len(chars) {
		return i, true
	}
	return 0, false
}

// FindPrevBigWordStartInLine 返回行内上一个大单词起点。
func FindPrevBigWordStartInLine(line string, col int) (int, bool) {
	chars := tbToRunes(line)
	i := col
	if i <= 0 {
		return 0, false
	}
	i--
	for i >= 0 && tbIsWhitespace(chars[i]) {
		i--
	}
	if i < 0 {
		return 0, false
	}
	for i >= 0 && !tbIsWhitespace(chars[i]) {
		i--
	}
	return i + 1, true
}

// FindBigWordEndInLine 返回行内大单词结尾。
func FindBigWordEndInLine(line string, col int) (int, bool) {
	chars := tbToRunes(line)
	i := col
	atEnd := i < len(chars) && !tbIsWhitespace(chars[i]) &&
		(i+1 >= len(chars) || tbIsWhitespace(chars[i+1]))
	if atEnd {
		i++
	}
	for i < len(chars) && tbIsWhitespace(chars[i]) {
		i++
	}
	if i < len(chars) && !tbIsWhitespace(chars[i]) {
		for i < len(chars) && !tbIsWhitespace(chars[i]) {
			i++
		}
		return i - 1, true
	}
	return 0, false
}

// tbWordLike 近似 Intl.Segmenter 的 isWordLike：连续的字母数字/下划线视为一个词。
func tbWordLikeRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_'
}

func tbFindPrevWordBoundary(line string, cursorCol int) int {
	chars := tbToRunes(line)
	target := -1
	for i := 0; i < cursorCol && i < len(chars); {
		if tbWordLikeRune(chars[i]) {
			start := i
			for i < len(chars) && tbWordLikeRune(chars[i]) {
				i++
			}
			if start < cursorCol {
				target = start
			}
		} else {
			i++
		}
	}
	if target < 0 {
		return 0
	}
	return target
}

func tbFindNextWordBoundary(line string, cursorCol int) int {
	chars := tbToRunes(line)
	for i := 0; i < len(chars); {
		if tbWordLikeRune(chars[i]) {
			start := i
			for i < len(chars) && tbWordLikeRune(chars[i]) {
				i++
			}
			if i > cursorCol {
				return i
			}
			_ = start
		} else {
			i++
		}
	}
	return len(chars)
}

// Position 是行列坐标。
type Position struct {
	Row int
	Col int
}

// FindNextWordAcrossLines 跨行找下一个单词起点或结尾。
func FindNextWordAcrossLines(lines []string, cursorRow, cursorCol int, searchForWordStart bool) (Position, bool) {
	currentLine := ""
	if cursorRow >= 0 && cursorRow < len(lines) {
		currentLine = lines[cursorRow]
	}
	var colInCurrent int
	var ok bool
	if searchForWordStart {
		colInCurrent, ok = FindNextWordStartInLine(currentLine, cursorCol)
	} else {
		colInCurrent, ok = FindWordEndInLine(currentLine, cursorCol)
	}
	if ok {
		return Position{Row: cursorRow, Col: colInCurrent}, true
	}
	firstEmptyRow := -1
	for row := cursorRow + 1; row < len(lines); row++ {
		line := lines[row]
		chars := tbToRunes(line)
		if len(chars) == 0 {
			if firstEmptyRow == -1 {
				firstEmptyRow = row
			}
			continue
		}
		firstNonWhitespace := 0
		for firstNonWhitespace < len(chars) && tbIsWhitespace(chars[firstNonWhitespace]) {
			firstNonWhitespace++
		}
		if firstNonWhitespace < len(chars) {
			if searchForWordStart {
				return Position{Row: row, Col: firstNonWhitespace}, true
			}
			if endCol, ok := FindWordEndInLine(line, firstNonWhitespace); ok {
				return Position{Row: row, Col: endCol}, true
			}
		}
	}
	if firstEmptyRow != -1 {
		return Position{Row: firstEmptyRow, Col: 0}, true
	}
	return Position{}, false
}

// FindPrevWordAcrossLines 跨行找上一个单词起点。
func FindPrevWordAcrossLines(lines []string, cursorRow, cursorCol int) (Position, bool) {
	currentLine := ""
	if cursorRow >= 0 && cursorRow < len(lines) {
		currentLine = lines[cursorRow]
	}
	if col, ok := FindPrevWordStartInLine(currentLine, cursorCol); ok {
		return Position{Row: cursorRow, Col: col}, true
	}
	for row := cursorRow - 1; row >= 0; row-- {
		line := lines[row]
		chars := tbToRunes(line)
		if len(chars) == 0 {
			continue
		}
		lastWordStart := len(chars)
		for lastWordStart > 0 && tbIsWhitespace(chars[lastWordStart-1]) {
			lastWordStart--
		}
		if lastWordStart > 0 {
			if wordStart, ok := FindPrevWordStartInLine(line, lastWordStart); ok {
				return Position{Row: row, Col: wordStart}, true
			}
		}
	}
	return Position{}, false
}

// FindNextBigWordAcrossLines 跨行找下一个大单词起点或结尾。
func FindNextBigWordAcrossLines(lines []string, cursorRow, cursorCol int, searchForWordStart bool) (Position, bool) {
	currentLine := ""
	if cursorRow >= 0 && cursorRow < len(lines) {
		currentLine = lines[cursorRow]
	}
	var colInCurrent int
	var ok bool
	if searchForWordStart {
		colInCurrent, ok = FindNextBigWordStartInLine(currentLine, cursorCol)
	} else {
		colInCurrent, ok = FindBigWordEndInLine(currentLine, cursorCol)
	}
	if ok {
		return Position{Row: cursorRow, Col: colInCurrent}, true
	}
	firstEmptyRow := -1
	for row := cursorRow + 1; row < len(lines); row++ {
		line := lines[row]
		chars := tbToRunes(line)
		if len(chars) == 0 {
			if firstEmptyRow == -1 {
				firstEmptyRow = row
			}
			continue
		}
		firstNonWhitespace := 0
		for firstNonWhitespace < len(chars) && tbIsWhitespace(chars[firstNonWhitespace]) {
			firstNonWhitespace++
		}
		if firstNonWhitespace < len(chars) {
			if searchForWordStart {
				return Position{Row: row, Col: firstNonWhitespace}, true
			}
			if endCol, ok := FindBigWordEndInLine(line, firstNonWhitespace); ok {
				return Position{Row: row, Col: endCol}, true
			}
		}
	}
	if firstEmptyRow != -1 {
		return Position{Row: firstEmptyRow, Col: 0}, true
	}
	return Position{}, false
}

// FindPrevBigWordAcrossLines 跨行找上一个大单词起点。
func FindPrevBigWordAcrossLines(lines []string, cursorRow, cursorCol int) (Position, bool) {
	currentLine := ""
	if cursorRow >= 0 && cursorRow < len(lines) {
		currentLine = lines[cursorRow]
	}
	if col, ok := FindPrevBigWordStartInLine(currentLine, cursorCol); ok {
		return Position{Row: cursorRow, Col: col}, true
	}
	for row := cursorRow - 1; row >= 0; row-- {
		line := lines[row]
		chars := tbToRunes(line)
		if len(chars) == 0 {
			continue
		}
		lastWordStart := len(chars)
		for lastWordStart > 0 && tbIsWhitespace(chars[lastWordStart-1]) {
			lastWordStart--
		}
		if lastWordStart > 0 {
			if wordStart, ok := FindPrevBigWordStartInLine(line, lastWordStart); ok {
				return Position{Row: row, Col: wordStart}, true
			}
		}
	}
	return Position{}, false
}

// TBTextRange 是行范围偏移。
type TBTextRange struct {
	StartOffset int
	EndOffset   int
}

// TBPositionOffsets 是起止行列。
type TBPositionOffsets struct {
	StartRow int
	StartCol int
	EndRow   int
	EndCol   int
}

// GetPositionFromOffsets 把偏移换算为起止行列。
func GetPositionFromOffsets(startOffset, endOffset int, lines []string) TBPositionOffsets {
	result := TBPositionOffsets{}
	offset := 0
	for i, line := range lines {
		lineLength := tbCpLen(line) + 1
		if offset+lineLength > startOffset {
			result.StartRow = i
			result.StartCol = startOffset - offset
			break
		}
		offset += lineLength
	}
	offset = 0
	for i, line := range lines {
		lineLength := tbCpLen(line)
		if i < len(lines)-1 {
			lineLength++
		}
		if offset+lineLength >= endOffset {
			result.EndRow = i
			result.EndCol = endOffset - offset
			break
		}
		offset += lineLength
	}
	return result
}

// GetLineRangeOffsets 返回若干行的起止偏移。
func GetLineRangeOffsets(startRow, lineCount int, lines []string) TBTextRange {
	startOffset := 0
	for i := 0; i < startRow && i < len(lines); i++ {
		startOffset += tbCpLen(lines[i]) + 1
	}
	endOffset := startOffset
	for i := 0; i < lineCount; i++ {
		lineIndex := startRow + i
		if lineIndex < len(lines) {
			endOffset += tbCpLen(lines[lineIndex])
			if lineIndex < len(lines)-1 {
				endOffset++
			}
		}
	}
	return TBTextRange{StartOffset: startOffset, EndOffset: endOffset}
}

// ReplaceRangeInternal 用 text 替换范围内的内容；范围非法时返回原状态。
func ReplaceRangeInternal(state TextBufferState, startRow, startCol, endRow, endCol int, text string) TextBufferState {
	currentLine := func(row int) string {
		if row < 0 || row >= len(state.Lines) {
			return ""
		}
		return state.Lines[row]
	}
	currentLineLen := func(row int) int { return tbCpLen(currentLine(row)) }
	if startRow > endRow || (startRow == endRow && startCol > endCol) ||
		startRow < 0 || startCol < 0 || endRow >= len(state.Lines) ||
		(endRow < len(state.Lines) && endCol > currentLineLen(endRow)) {
		return state
	}
	newLines := append([]string(nil), state.Lines...)
	sCol := tbClampInt(startCol, 0, currentLineLen(startRow))
	eCol := tbClampInt(endCol, 0, currentLineLen(endRow))
	prefix := tbCpSlice(currentLine(startRow), 0, sCol)
	suffix := tbCpSlice(currentLine(endRow), eCol)
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	replacementParts := strings.Split(normalized, "\n")
	firstLine := prefix + replacementParts[0]
	if len(replacementParts) == 1 {
		newLines = spliceLines(newLines, startRow, endRow-startRow+1, firstLine+suffix)
	} else {
		lastLine := replacementParts[len(replacementParts)-1] + suffix
		middleLines := replacementParts[1 : len(replacementParts)-1]
		replacement := append([]string{firstLine}, middleLines...)
		replacement = append(replacement, lastLine)
		newLines = spliceLines(newLines, startRow, endRow-startRow+1, replacement...)
	}
	finalCursorRow := startRow + len(replacementParts) - 1
	baseCol := 0
	if len(replacementParts) == 1 {
		baseCol = sCol
	}
	finalCursorCol := baseCol + tbCpLen(replacementParts[len(replacementParts)-1])
	row := tbClampInt(finalCursorRow, 0, len(newLines)-1)
	lineLen := tbCpLen(newLines[row])
	col := finalCursorCol
	if col < 0 {
		col = 0
	}
	if col > lineLen {
		col = lineLen
	}
	state.Lines = newLines
	state.CursorRow = row
	state.CursorCol = col
	state.PreferredCol = nil
	return state
}

func tbClampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func spliceLines(lines []string, start, deleteCount int, insert ...string) []string {
	out := make([]string, 0, len(lines)-deleteCount+len(insert))
	out = append(out, lines[:start]...)
	out = append(out, insert...)
	if start+deleteCount < len(lines) {
		out = append(out, lines[start+deleteCount:]...)
	}
	return out
}

// Viewport 是视口尺寸。
type Viewport struct {
	Height int
	Width  int
}

// OffsetToLogicalPos 把绝对偏移换算为行列。
func OffsetToLogicalPos(text string, offset int) (int, int) {
	row := 0
	col := 0
	currentOffset := 0
	if offset == 0 {
		return 0, 0
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lineLength := tbCpLen(line)
		lineLengthWithNewline := lineLength
		if i < len(lines)-1 {
			lineLengthWithNewline++
		}
		if offset <= currentOffset+lineLength {
			row = i
			col = offset - currentOffset
			return row, col
		} else if offset <= currentOffset+lineLengthWithNewline {
			row = i
			col = lineLength
			if offset == currentOffset+lineLengthWithNewline && i < len(lines)-1 {
				return i + 1, 0
			}
			return row, col
		}
		currentOffset += lineLengthWithNewline
	}
	if len(lines) > 0 {
		row = len(lines) - 1
		col = tbCpLen(lines[row])
	}
	return row, col
}

// LogicalPosToOffset 把行列换算为绝对偏移（offsetToLogicalPos 的逆运算）。
func LogicalPosToOffset(lines []string, row, col int) int {
	offset := 0
	actualRow := row
	if actualRow >= len(lines) {
		actualRow = len(lines) - 1
	}
	for i := 0; i < actualRow && i < len(lines); i++ {
		offset += tbCpLen(lines[i]) + 1
	}
	if actualRow >= 0 && actualRow < len(lines) {
		lineLen := tbCpLen(lines[actualRow])
		if col < lineLen {
			offset += col
		} else {
			offset += lineLen
		}
	}
	return offset
}

// Transformation 是逻辑文本到折叠文本的映射。
type Transformation struct {
	LogStart      int
	LogEnd        int
	LogicalText   string
	CollapsedText string
	Type          string
	ID            string
}

var imagePathRegex = regexp.MustCompile(`(?i)@((?:\\.|[^\s\r\n\\])+?\.(?:png|jpg|jpeg|gif|webp|svg|bmp))\b`)

func tbUnescapePath(p string) string {
	if len(p) >= 2 && ((strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'")) ||
		(strings.HasPrefix(p, `"`) && strings.HasSuffix(p, `"`))) {
		return strings.ReplaceAll(p[1:len(p)-1], `'\''`, `'`)
	}
	return p
}

// GetTransformedImagePath 生成 `[Image name.png]` 折叠文本。
func GetTransformedImagePath(filePath string) string {
	raw := filePath
	withoutAt := strings.TrimPrefix(raw, "@")
	unescaped := tbUnescapePath(withoutAt)
	lastSepIndex := strings.LastIndexAny(unescaped, "/\\")
	fileName := unescaped
	if lastSepIndex >= 0 {
		fileName = unescaped[lastSepIndex+1:]
	}
	extension := filepath.Ext(fileName)
	baseName := strings.TrimSuffix(fileName, extension)
	maxBaseLength := 10
	runes := []rune(baseName)
	truncatedBase := baseName
	if len(runes) > maxBaseLength {
		truncatedBase = "..." + string(runes[len(runes)-maxBaseLength:])
	}
	return fmt.Sprintf("[Image %s%s]", truncatedBase, extension)
}

// CalculateTransformationsForLine 找出一行中的图片路径与粘贴占位符。
func CalculateTransformationsForLine(line string) []Transformation {
	transformations := make([]Transformation, 0)
	re := regexp.MustCompile(`(?i)` + imagePathRegex.String()[4:])
	for _, match := range re.FindAllStringIndex(line, -1) {
		logicalText := line[match[0]:match[1]]
		logStart := tbCpLen(line[:match[0]])
		logEnd := logStart + tbCpLen(logicalText)
		transformations = append(transformations, Transformation{
			LogStart:      logStart,
			LogEnd:        logEnd,
			LogicalText:   logicalText,
			CollapsedText: GetTransformedImagePath(logicalText),
			Type:          "image",
		})
	}
	for _, match := range PASTED_TEXT_PLACEHOLDER_REGEX.FindAllStringIndex(line, -1) {
		logicalText := line[match[0]:match[1]]
		logStart := tbCpLen(line[:match[0]])
		logEnd := logStart + tbCpLen(logicalText)
		transformations = append(transformations, Transformation{
			LogStart:      logStart,
			LogEnd:        logEnd,
			LogicalText:   logicalText,
			CollapsedText: logicalText,
			Type:          "paste",
			ID:            logicalText,
		})
	}
	for i := 1; i < len(transformations); i++ {
		for j := i; j > 0 && transformations[j].LogStart < transformations[j-1].LogStart; j-- {
			transformations[j], transformations[j-1] = transformations[j-1], transformations[j]
		}
	}
	return transformations
}

// CalculateTransformations 为每一行计算变换。
func CalculateTransformations(lines []string) [][]Transformation {
	out := make([][]Transformation, len(lines))
	for i, line := range lines {
		out[i] = CalculateTransformationsForLine(line)
	}
	return out
}

// GetTransformUnderCursor 返回光标所在的变换；includeEdge 时包含结束边界。
func GetTransformUnderCursor(row, col int, spansByLine [][]Transformation, includeEdge ...bool) *Transformation {
	if row < 0 || row >= len(spansByLine) {
		return nil
	}
	spans := spansByLine[row]
	edge := len(includeEdge) > 0 && includeEdge[0]
	for i := range spans {
		span := &spans[i]
		if col >= span.LogStart && ((edge && col <= span.LogEnd) || (!edge && col < span.LogEnd)) {
			return span
		}
		if col < span.LogStart {
			break
		}
	}
	return nil
}

// ExpandedPasteInfo 描述展开后的粘贴区域。
type ExpandedPasteInfo struct {
	ID        string
	StartLine int
	LineCount int
	Prefix    string
	Suffix    string
}

// GetExpandedPasteAtLine 返回覆盖该行的粘贴占位符 ID。
func GetExpandedPasteAtLine(lineIndex int, expandedPaste *ExpandedPasteInfo) (string, bool) {
	if expandedPaste != nil && lineIndex >= expandedPaste.StartLine &&
		lineIndex < expandedPaste.StartLine+expandedPaste.LineCount {
		return expandedPaste.ID, true
	}
	return "", false
}

// ShiftExpandedRegions 在行增删后调整展开粘贴区域；被部分删除时返回 detached。
func ShiftExpandedRegions(expandedPaste *ExpandedPasteInfo, changeStartLine, lineDelta int, changeEndLine ...int) (*ExpandedPasteInfo, bool) {
	if expandedPaste == nil {
		return nil, false
	}
	effectiveEndLine := changeStartLine
	if len(changeEndLine) > 0 {
		effectiveEndLine = changeEndLine[0]
	}
	infoEndLine := expandedPaste.StartLine + expandedPaste.LineCount - 1
	isOverlapping := changeStartLine <= infoEndLine && effectiveEndLine >= expandedPaste.StartLine
	if isOverlapping {
		if lineDelta < 0 || (lineDelta > 0 && changeStartLine > expandedPaste.StartLine && changeStartLine <= infoEndLine) {
			return nil, true
		}
	}
	if expandedPaste.StartLine >= changeStartLine {
		copied := *expandedPaste
		copied.StartLine += lineDelta
		return &copied, false
	}
	return expandedPaste, false
}

// DetachExpandedPaste 光标位于展开粘贴内时将其转为普通文本。
func DetachExpandedPaste(state TextBufferState) TextBufferState {
	expandedID, ok := GetExpandedPasteAtLine(state.CursorRow, state.ExpandedPaste)
	if !ok {
		return state
	}
	newPasted := make(map[string]string, len(state.PastedContent))
	for key, value := range state.PastedContent {
		if key != expandedID {
			newPasted[key] = value
		}
	}
	state.ExpandedPaste = nil
	state.PastedContent = newPasted
	return state
}

type Translation struct {
	TransformedLine  string
	TransformedToLog []int
}

// CalculateTransformedLine 生成一行的折叠文本与反向映射。
func CalculateTransformedLine(logLine string, logIndex int, logicalCursor [2]int, transformations []Transformation) Translation {
	transformedLine := ""
	transformedToLogMap := make([]int, 0)
	lastLogPos := 0
	cursorIsOnThisLine := logIndex == logicalCursor[0]
	cursorCol := logicalCursor[1]

	for _, transform := range transformations {
		textBefore := tbCpSlice(logLine, lastLogPos, transform.LogStart)
		transformedLine += textBefore
		for i := 0; i < tbCpLen(textBefore); i++ {
			transformedToLogMap = append(transformedToLogMap, lastLogPos+i)
		}
		isExpanded := transform.Type == "image" && cursorIsOnThisLine &&
			cursorCol >= transform.LogStart && cursorCol <= transform.LogEnd
		transformedText := transform.CollapsedText
		if isExpanded {
			transformedText = transform.LogicalText
		}
		transformedLine += transformedText
		transformedLen := tbCpLen(transformedText)
		if isExpanded {
			for i := 0; i < transformedLen; i++ {
				transformedToLogMap = append(transformedToLogMap, transform.LogStart+i)
			}
		} else {
			logicalLength := transform.LogEnd - transform.LogStart
			if logicalLength < 0 {
				logicalLength = 0
			}
			for i := 0; i < transformedLen; i++ {
				offset := 0
				if logicalLength != 0 && transformedLen != 0 {
					offset = int(float64(i*logicalLength) / float64(transformedLen))
				}
				maxIndex := logicalLength - 1
				if maxIndex < 0 {
					maxIndex = 0
				}
				if offset > maxIndex {
					offset = maxIndex
				}
				transformedToLogMap = append(transformedToLogMap, transform.LogStart+offset)
			}
		}
		lastLogPos = transform.LogEnd
	}
	remaining := tbCpSlice(logLine, lastLogPos)
	transformedLine += remaining
	for i := 0; i < tbCpLen(remaining); i++ {
		transformedToLogMap = append(transformedToLogMap, lastLogPos+i)
	}
	transformedToLogMap = append(transformedToLogMap, tbCpLen(logLine))
	return Translation{TransformedLine: transformedLine, TransformedToLog: transformedToLogMap}
}

// VisualLayout 是一行文本折行后的逻辑/视觉坐标映射。
type VisualLayout struct {
	VisualLines              []string
	LogicalToVisualMap       [][][2]int
	VisualToLogicalMap       [][2]int
	TransformedToLogicalMaps [][]int
	VisualToTransformedMap   []int
}

func tbStringWidth(text string) int {
	if text == "" {
		return 0
	}
	runes := []rune(text)
	if len(runes) == 1 {
		r := runes[0]
		if r >= 0x20 && r <= 0x7e {
			return 1
		}
		return runewidth.RuneWidth(r)
	}
	return runewidth.StringWidth(text)
}

func tbCalculateLayout(logicalLines []string, viewportWidth int, logicalCursor [2]int) VisualLayout {
	layout := VisualLayout{
		VisualLines:              []string{},
		LogicalToVisualMap:       make([][][2]int, len(logicalLines)),
		VisualToLogicalMap:       [][2]int{},
		TransformedToLogicalMaps: make([][]int, len(logicalLines)),
		VisualToTransformedMap:   []int{},
	}
	for logIndex, logLine := range logicalLines {
		layout.LogicalToVisualMap[logIndex] = [][2]int{}
		transformations := CalculateTransformationsForLine(logLine)
		translation := CalculateTransformedLine(logLine, logIndex, logicalCursor, transformations)
		transformedLine := translation.TransformedLine
		transformedToLogMap := translation.TransformedToLog
		lineVisualLines := []string{}
		lineLogicalToVisualMap := [][2]int{}
		lineVisualToLogicalMap := [][2]int{}
		lineVisualToTransformedMap := []int{}

		if transformedLine == "" {
			lineLogicalToVisualMap = append(lineLogicalToVisualMap, [2]int{0, 0})
			lineVisualToLogicalMap = append(lineVisualToLogicalMap, [2]int{logIndex, 0})
			lineVisualToTransformedMap = append(lineVisualToTransformedMap, 0)
			lineVisualLines = append(lineVisualLines, "")
		} else {
			currentPos := 0
			codePoints := tbToRunes(transformedLine)
			for currentPos < len(codePoints) {
				currentChunk := ""
				currentChunkVisualWidth := 0
				numCodePointsInChunk := 0
				lastWordBreakPoint := -1
				numCodePointsAtLastWordBreak := 0
				for i := currentPos; i < len(codePoints); i++ {
					char := codePoints[i]
					charVisualWidth := tbStringWidth(string(char))
					if currentChunkVisualWidth+charVisualWidth > viewportWidth {
						if lastWordBreakPoint != -1 && numCodePointsAtLastWordBreak > 0 &&
							currentPos+numCodePointsAtLastWordBreak < i {
							currentChunk = string(codePoints[currentPos : currentPos+numCodePointsAtLastWordBreak])
							numCodePointsInChunk = numCodePointsAtLastWordBreak
						} else if numCodePointsInChunk == 0 && charVisualWidth > viewportWidth {
							currentChunk = string(char)
							numCodePointsInChunk = 1
						}
						break
					}
					currentChunk += string(char)
					currentChunkVisualWidth += charVisualWidth
					numCodePointsInChunk++
					if char == ' ' {
						lastWordBreakPoint = i
						numCodePointsAtLastWordBreak = numCodePointsInChunk - 1
					}
				}
				if numCodePointsInChunk == 0 && currentPos < len(codePoints) {
					currentChunk = string(codePoints[currentPos])
					numCodePointsInChunk = 1
				}
				logicalStartCol := 0
				if currentPos < len(transformedToLogMap) {
					logicalStartCol = transformedToLogMap[currentPos]
				}
				lineLogicalToVisualMap = append(lineLogicalToVisualMap, [2]int{len(lineVisualLines), logicalStartCol})
				lineVisualToLogicalMap = append(lineVisualToLogicalMap, [2]int{logIndex, logicalStartCol})
				lineVisualToTransformedMap = append(lineVisualToTransformedMap, currentPos)
				lineVisualLines = append(lineVisualLines, currentChunk)
				logicalStartOfChunk := currentPos
				currentPos += numCodePointsInChunk
				if logicalStartOfChunk+numCodePointsInChunk < len(codePoints) &&
					currentPos < len(codePoints) && codePoints[currentPos] == ' ' {
					currentPos++
				}
			}
		}

		visualLineOffset := len(layout.VisualLines)
		layout.VisualLines = append(layout.VisualLines, lineVisualLines...)
		for _, pair := range lineLogicalToVisualMap {
			layout.LogicalToVisualMap[logIndex] = append(layout.LogicalToVisualMap[logIndex], [2]int{visualLineOffset + pair[0], pair[1]})
		}
		for _, pair := range lineVisualToLogicalMap {
			layout.VisualToLogicalMap = append(layout.VisualToLogicalMap, [2]int{logIndex, pair[1]})
		}
		layout.TransformedToLogicalMaps[logIndex] = transformedToLogMap
		layout.VisualToTransformedMap = append(layout.VisualToTransformedMap, lineVisualToTransformedMap...)
	}
	if len(logicalLines) == 0 || (len(logicalLines) == 1 && logicalLines[0] == "") {
		if len(layout.VisualLines) == 0 {
			layout.VisualLines = append(layout.VisualLines, "")
			if len(layout.LogicalToVisualMap) == 0 {
				layout.LogicalToVisualMap = append(layout.LogicalToVisualMap, [][2]int{})
			}
			layout.LogicalToVisualMap[0] = append(layout.LogicalToVisualMap[0], [2]int{0, 0})
			layout.VisualToLogicalMap = append(layout.VisualToLogicalMap, [2]int{0, 0})
			layout.VisualToTransformedMap = append(layout.VisualToTransformedMap, 0)
		}
	}
	return layout
}

func tbCalculateVisualCursorFromLayout(layout VisualLayout, logicalCursor [2]int) [2]int {
	logicalRow := logicalCursor[0]
	logicalCol := logicalCursor[1]
	if logicalRow < 0 || logicalRow >= len(layout.LogicalToVisualMap) {
		return [2]int{0, 0}
	}
	segments := layout.LogicalToVisualMap[logicalRow]
	if len(segments) == 0 {
		return [2]int{0, 0}
	}
	targetSegment := -1
	for index, segment := range segments {
		nextStart := 1 << 30
		if index+1 < len(segments) {
			nextStart = segments[index+1][1]
		}
		if logicalCol >= segment[1] && logicalCol < nextStart {
			targetSegment = index
			break
		}
	}
	if targetSegment == -1 {
		if logicalCol == 0 {
			targetSegment = 0
		} else {
			targetSegment = len(segments) - 1
		}
	}
	visualRow := segments[targetSegment][0]
	startColInLogical := segments[targetSegment][1]
	transformedToLogicalMap := []int{}
	if logicalRow < len(layout.TransformedToLogicalMaps) {
		transformedToLogicalMap = layout.TransformedToLogicalMaps[logicalRow]
	}
	transformedCol := 0
	for i := 0; i < len(transformedToLogicalMap); i++ {
		if transformedToLogicalMap[i] > logicalCol {
			transformedCol = i - 1
			if transformedCol < 0 {
				transformedCol = 0
			}
			break
		}
		if i == len(transformedToLogicalMap)-1 {
			transformedCol = len(transformedToLogicalMap) - 1
		}
	}
	startColInTransformed := 0
	for startColInTransformed < len(transformedToLogicalMap) &&
		transformedToLogicalMap[startColInTransformed] < startColInLogical {
		startColInTransformed++
	}
	clampedMax := len(transformedToLogicalMap) - 1
	if clampedMax < 0 {
		clampedMax = 0
	}
	clampedTransformedCol := transformedCol
	if clampedTransformedCol > clampedMax {
		clampedTransformedCol = clampedMax
	}
	visualCol := clampedTransformedCol - startColInTransformed
	visualLineLen := tbCpLen("")
	if visualRow >= 0 && visualRow < len(layout.VisualLines) {
		visualLineLen = tbCpLen(layout.VisualLines[visualRow])
	}
	if visualCol < 0 {
		visualCol = 0
	}
	if visualCol > visualLineLen {
		visualCol = visualLineLen
	}
	return [2]int{visualRow, visualCol}
}

// UndoHistoryEntry 是撤销栈快照。
type UndoHistoryEntry struct {
	Lines         []string
	CursorRow     int
	CursorCol     int
	PastedContent map[string]string
	ExpandedPaste *ExpandedPasteInfo
}

// YankRegister 是 vim 未命名寄存器。
type YankRegister struct {
	Text     string
	Linewise bool
}

// TextBufferState 是输入缓冲的完整状态。
type TextBufferState struct {
	Lines                 []string
	CursorRow             int
	CursorCol             int
	TransformationsByLine [][]Transformation
	PreferredCol          *int
	UndoStack             []UndoHistoryEntry
	RedoStack             []UndoHistoryEntry
	Clipboard             *string
	SelectionAnchor       *[2]int
	ViewportWidth         int
	ViewportHeight        int
	VisualLayout          VisualLayout
	PastedContent         map[string]string
	ExpandedPaste         *ExpandedPasteInfo
	YankRegister          *YankRegister
}

const tbHistoryLimit = 100

// PushUndo 压入撤销快照并清空重做栈。
func PushUndo(currentState TextBufferState) TextBufferState {
	snapshot := UndoHistoryEntry{
		Lines:         append([]string(nil), currentState.Lines...),
		CursorRow:     currentState.CursorRow,
		CursorCol:     currentState.CursorCol,
		PastedContent: copyStringMap(currentState.PastedContent),
	}
	if currentState.ExpandedPaste != nil {
		copied := *currentState.ExpandedPaste
		snapshot.ExpandedPaste = &copied
	}
	newStack := append(append([]UndoHistoryEntry(nil), currentState.UndoStack...), snapshot)
	if len(newStack) > tbHistoryLimit {
		newStack = newStack[len(newStack)-tbHistoryLimit:]
	}
	currentState.UndoStack = newStack
	currentState.RedoStack = nil
	return currentState
}

func copyStringMap(source map[string]string) map[string]string {
	out := make(map[string]string, len(source))
	for key, value := range source {
		out[key] = value
	}
	return out
}

func generatePastedTextId(content string, lineCount int, pastedContent map[string]string) string {
	base := fmt.Sprintf("[Pasted Text: %d chars]", len([]rune(content)))
	if lineCount > LARGE_PASTE_LINE_THRESHOLD {
		base = fmt.Sprintf("[Pasted Text: %d lines]", lineCount)
	}
	id := base
	suffix := 2
	for pastedContent[id] != "" {
		id = strings.TrimSuffix(base, "]") + fmt.Sprintf(" #%d]", suffix)
		suffix++
	}
	return id
}

func collectPlaceholderIdsFromLines(lines []string) map[string]bool {
	ids := map[string]bool{}
	for _, line := range lines {
		for _, match := range PASTED_TEXT_PLACEHOLDER_REGEX.FindAllString(line, -1) {
			if match != "" {
				ids[match] = true
			}
		}
	}
	return ids
}

func pruneOrphanedPastedContent(pastedContent map[string]string, expandedPasteID string, beforeChangedLines, allLines []string) map[string]string {
	if len(pastedContent) == 0 {
		return pastedContent
	}
	beforeIDs := collectPlaceholderIdsFromLines(beforeChangedLines)
	if len(beforeIDs) == 0 {
		return pastedContent
	}
	afterIDs := collectPlaceholderIdsFromLines(allLines)
	removedIDs := make([]string, 0)
	for id := range beforeIDs {
		if !afterIDs[id] && id != expandedPasteID {
			removedIDs = append(removedIDs, id)
		}
	}
	if len(removedIDs) == 0 {
		return pastedContent
	}
	pruned := copyStringMap(pastedContent)
	for _, id := range removedIDs {
		delete(pruned, id)
	}
	return pruned
}

// TextBufferAction 是 reducer 的一次动作；字段按 TS 各动作的 payload 展开。
type TextBufferAction struct {
	Type           string
	Text           string
	IsPaste        bool
	PushToUndo     *bool
	CursorPosition any
	ID             string
	Row            int
	Col            int
	Count          int
	Dir            Direction
	CursorRow      int
	CursorCol      int
	PreferredCol   *int
	StartRow       int
	StartCol       int
	EndRow         int
	EndCol         int
	Offset         int
	Width          int
	Height         int
	Movement       string
	Char           string
	Till           bool
	LineNumber     int
}

// TextBufferOptions 是 reducer 的选项。
type TextBufferOptions struct {
	InputFilter func(string) string
	SingleLine  bool
}

// TextBufferReducer 应用动作并在需要时重算变换与布局。
func TextBufferReducer(state TextBufferState, action TextBufferAction, options ...TextBufferOptions) TextBufferState {
	opts := TextBufferOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	newState := textBufferReducerLogic(state, action, opts)

	linesChanged := !sameStringSlice(newState.Lines, state.Lines)
	newTransformedLines := state.TransformationsByLine
	if linesChanged {
		newTransformedLines = CalculateTransformations(newState.Lines)
	}
	oldTransform := GetTransformUnderCursor(state.CursorRow, state.CursorCol, state.TransformationsByLine)
	newTransform := GetTransformUnderCursor(newState.CursorRow, newState.CursorCol, newTransformedLines)
	oldInside := oldTransform != nil
	newInside := newTransform != nil
	movedBetween := oldTransform != newTransform && (oldTransform != nil || newTransform != nil)

	if linesChanged || newState.ViewportWidth != state.ViewportWidth || oldInside != newInside || movedBetween {
		shouldResetPreferred := oldInside != newInside || movedBetween
		out := newState
		if shouldResetPreferred {
			out.PreferredCol = nil
		}
		out.VisualLayout = tbCalculateLayout(out.Lines, out.ViewportWidth, [2]int{out.CursorRow, out.CursorCol})
		out.TransformationsByLine = newTransformedLines
		return out
	}
	return newState
}

func sameStringSlice(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func (s TextBufferState) currentLine(r int) string {
	if r < 0 || r >= len(s.Lines) {
		return ""
	}
	return s.Lines[r]
}

func (s TextBufferState) currentLineLen(r int) int { return tbCpLen(s.currentLine(r)) }

func textBufferReducerLogic(state TextBufferState, action TextBufferAction, options TextBufferOptions) TextBufferState {
	switch action.Type {
	case "set_text":
		nextState := state
		if action.PushToUndo == nil || *action.PushToUndo {
			nextState = PushUndo(state)
		}
		normalized := strings.ReplaceAll(action.Text, "\r\n", "\n")
		normalized = strings.ReplaceAll(normalized, "\r", "\n")
		newContentLines := strings.Split(normalized, "\n")
		newLines := newContentLines
		if len(newContentLines) == 0 {
			newLines = []string{""}
		}
		var newCursorRow, newCursorCol int
		switch pos := action.CursorPosition.(type) {
		case int:
			newCursorRow, newCursorCol = OffsetToLogicalPos(action.Text, pos)
		case string:
			if pos == "start" {
				newCursorRow, newCursorCol = 0, 0
			} else {
				newCursorRow = len(newLines) - 1
				newCursorCol = tbCpLen(newLines[newCursorRow])
			}
		default:
			newCursorRow = len(newLines) - 1
			newCursorCol = tbCpLen(newLines[newCursorRow])
		}
		out := nextState
		out.Lines = newLines
		out.CursorRow = newCursorRow
		out.CursorCol = newCursorCol
		out.PreferredCol = nil
		if action.Text == "" {
			out.PastedContent = map[string]string{}
		}
		return out

	case "insert":
		nextState := DetachExpandedPaste(PushUndo(state))
		newLines := append([]string(nil), nextState.Lines...)
		newCursorRow := nextState.CursorRow
		newCursorCol := nextState.CursorCol
		lineAt := func(r int) string {
			if r < 0 || r >= len(newLines) {
				return ""
			}
			return newLines[r]
		}
		payload := action.Text
		newPastedContent := nextState.PastedContent
		if action.IsPaste {
			payload = strings.ReplaceAll(payload, "\r\n", "\n")
			payload = strings.ReplaceAll(payload, "\r", "\n")
			lineCount := len(strings.Split(payload, "\n"))
			if lineCount > LARGE_PASTE_LINE_THRESHOLD || len([]rune(payload)) > LARGE_PASTE_CHAR_THRESHOLD {
				id := generatePastedTextId(payload, lineCount, newPastedContent)
				copied := copyStringMap(newPastedContent)
				copied[id] = payload
				newPastedContent = copied
				payload = id
			}
		}
		if options.SingleLine {
			payload = strings.ReplaceAll(strings.ReplaceAll(payload, "\r", ""), "\n", "")
		}
		if options.InputFilter != nil {
			payload = options.InputFilter(payload)
		}
		if payload == "" {
			return state
		}
		str := tbStripUnsafeCharacters(strings.ReplaceAll(strings.ReplaceAll(payload, "\r\n", "\n"), "\r", "\n"))
		parts := strings.Split(str, "\n")
		lineContent := lineAt(newCursorRow)
		before := tbCpSlice(lineContent, 0, newCursorCol)
		after := tbCpSlice(lineContent, newCursorCol)
		lineDelta := 0
		if len(parts) > 1 {
			newLines[newCursorRow] = before + parts[0]
			remainingParts := parts[1:]
			lastPartOriginal := remainingParts[len(remainingParts)-1]
			remainingParts = remainingParts[:len(remainingParts)-1]
			newLines = spliceLines(newLines, newCursorRow+1, 0, remainingParts...)
			newLines = spliceLines(newLines, newCursorRow+len(parts)-1, 0, lastPartOriginal+after)
			lineDelta = len(parts) - 1
			newCursorRow = newCursorRow + len(parts) - 1
			newCursorCol = tbCpLen(lastPartOriginal)
		} else {
			newLines[newCursorRow] = before + parts[0] + after
			newCursorCol = tbCpLen(before) + tbCpLen(parts[0])
		}
		newExpandedPaste, isDetached := ShiftExpandedRegions(nextState.ExpandedPaste, nextState.CursorRow, lineDelta)
		newPasted := copyStringMap(newPastedContent)
		if isDetached && newExpandedPaste == nil && nextState.ExpandedPaste != nil {
			delete(newPasted, nextState.ExpandedPaste.ID)
		}
		out := nextState
		out.Lines = newLines
		out.CursorRow = newCursorRow
		out.CursorCol = newCursorCol
		out.PreferredCol = nil
		out.PastedContent = newPasted
		out.ExpandedPaste = newExpandedPaste
		return out

	case "add_pasted_content":
		copied := copyStringMap(state.PastedContent)
		copied[action.ID] = action.Text
		state.PastedContent = copied
		return state

	case "backspace":
		stateWithUndo := PushUndo(state)
		currentState := DetachExpandedPaste(stateWithUndo)
		if currentState.CursorCol == 0 && currentState.CursorRow == 0 {
			return currentState
		}
		transformations := currentState.TransformationsByLine[currentState.CursorRow]
		if placeholder := findAtomicPlaceholder(currentState.Lines[currentState.CursorRow], currentState.CursorCol, transformations, true); placeholder != nil {
			newLines := append([]string(nil), currentState.Lines...)
			newLines[currentState.CursorRow] = tbCpSlice(newLines[currentState.CursorRow], 0, placeholder.LogStart) + tbCpSlice(newLines[currentState.CursorRow], placeholder.LogEnd)
			newTrans := append([][]Transformation(nil), currentState.TransformationsByLine...)
			newTrans[currentState.CursorRow] = CalculateTransformationsForLine(newLines[currentState.CursorRow])
			newPasted := copyStringMap(currentState.PastedContent)
			if placeholder.Type == "paste" && placeholder.ID != "" {
				delete(newPasted, placeholder.ID)
			}
			out := currentState
			out.Lines = newLines
			out.CursorCol = placeholder.LogStart
			out.PreferredCol = nil
			out.TransformationsByLine = newTrans
			out.PastedContent = newPasted
			return out
		}
		newLines := append([]string(nil), currentState.Lines...)
		newCursorRow := currentState.CursorRow
		newCursorCol := currentState.CursorCol
		lineAt := func(r int) string {
			if r < 0 || r >= len(newLines) {
				return ""
			}
			return newLines[r]
		}
		lineDelta := 0
		if newCursorCol > 0 {
			lineContent := lineAt(newCursorRow)
			newLines[newCursorRow] = tbCpSlice(lineContent, 0, newCursorCol-1) + tbCpSlice(lineContent, newCursorCol)
			newCursorCol--
		} else if newCursorRow > 0 {
			prev := lineAt(newCursorRow - 1)
			current := lineAt(newCursorRow)
			newCol := tbCpLen(prev)
			newLines[newCursorRow-1] = prev + current
			newLines = spliceLines(newLines, newCursorRow, 1)
			lineDelta = -1
			newCursorRow--
			newCursorCol = newCol
		}
		newExpandedPaste, isDetached := ShiftExpandedRegions(currentState.ExpandedPaste, currentState.CursorRow+lineDelta, lineDelta, currentState.CursorRow)
		newPasted := copyStringMap(currentState.PastedContent)
		if isDetached && currentState.ExpandedPaste != nil {
			delete(newPasted, currentState.ExpandedPaste.ID)
		}
		out := currentState
		out.Lines = newLines
		out.CursorRow = newCursorRow
		out.CursorCol = newCursorCol
		out.PreferredCol = nil
		out.PastedContent = newPasted
		out.ExpandedPaste = newExpandedPaste
		return out

	case "set_viewport":
		if action.Width == state.ViewportWidth && action.Height == state.ViewportHeight {
			return state
		}
		state.ViewportWidth = action.Width
		state.ViewportHeight = action.Height
		return state

	case "move":
		return reduceMove(state, action.Dir)

	case "set_cursor":
		state.CursorRow = action.CursorRow
		state.CursorCol = action.CursorCol
		state.PreferredCol = action.PreferredCol
		return state

	case "delete":
		stateWithUndo := PushUndo(state)
		currentState := DetachExpandedPaste(stateWithUndo)
		transformations := currentState.TransformationsByLine[currentState.CursorRow]
		if placeholder := findAtomicPlaceholder(currentState.Lines[currentState.CursorRow], currentState.CursorCol, transformations, false); placeholder != nil {
			newLines := append([]string(nil), currentState.Lines...)
			newLines[currentState.CursorRow] = tbCpSlice(newLines[currentState.CursorRow], 0, placeholder.LogStart) + tbCpSlice(newLines[currentState.CursorRow], placeholder.LogEnd)
			newTrans := append([][]Transformation(nil), currentState.TransformationsByLine...)
			newTrans[currentState.CursorRow] = CalculateTransformationsForLine(newLines[currentState.CursorRow])
			newPasted := copyStringMap(currentState.PastedContent)
			if placeholder.Type == "paste" && placeholder.ID != "" {
				delete(newPasted, placeholder.ID)
			}
			out := currentState
			out.Lines = newLines
			out.PreferredCol = nil
			out.TransformationsByLine = newTrans
			out.PastedContent = newPasted
			return out
		}
		lineContent := currentState.currentLine(currentState.CursorRow)
		lineDelta := 0
		newLines := append([]string(nil), currentState.Lines...)
		if currentState.CursorCol < currentState.currentLineLen(currentState.CursorRow) {
			newLines[currentState.CursorRow] = tbCpSlice(lineContent, 0, currentState.CursorCol) + tbCpSlice(lineContent, currentState.CursorCol+1)
		} else if currentState.CursorRow < len(currentState.Lines)-1 {
			nextLine := currentState.currentLine(currentState.CursorRow + 1)
			newLines[currentState.CursorRow] = lineContent + nextLine
			newLines = spliceLines(newLines, currentState.CursorRow+1, 1)
			lineDelta = -1
		} else {
			return currentState
		}
		endRow := currentState.CursorRow
		if lineDelta < 0 {
			endRow++
		}
		newExpandedPaste, isDetached := ShiftExpandedRegions(currentState.ExpandedPaste, currentState.CursorRow, lineDelta, endRow)
		newPasted := copyStringMap(currentState.PastedContent)
		if isDetached && currentState.ExpandedPaste != nil {
			delete(newPasted, currentState.ExpandedPaste.ID)
		}
		out := currentState
		out.Lines = newLines
		out.PreferredCol = nil
		out.PastedContent = newPasted
		out.ExpandedPaste = newExpandedPaste
		return out

	case "delete_word_left":
		stateWithUndo := PushUndo(state)
		currentState := DetachExpandedPaste(stateWithUndo)
		if currentState.CursorCol == 0 && currentState.CursorRow == 0 {
			return currentState
		}
		newLines := append([]string(nil), currentState.Lines...)
		newCursorRow := currentState.CursorRow
		newCursorCol := currentState.CursorCol
		var beforeChanged []string
		if newCursorCol > 0 {
			lineContent := currentState.currentLine(newCursorRow)
			beforeChanged = []string{lineContent}
			start := 0
			if wordStart, ok := FindPrevWordStartInLine(lineContent, newCursorCol); ok {
				start = wordStart
			}
			newLines[newCursorRow] = tbCpSlice(lineContent, 0, start) + tbCpSlice(lineContent, newCursorCol)
			newCursorCol = start
		} else {
			prev := currentState.currentLine(currentState.CursorRow - 1)
			cur := currentState.currentLine(currentState.CursorRow)
			beforeChanged = []string{prev, cur}
			newCol := tbCpLen(prev)
			newLines[currentState.CursorRow-1] = prev + cur
			newLines = spliceLines(newLines, currentState.CursorRow, 1)
			newCursorRow--
			newCursorCol = newCol
		}
		newPasted := pruneOrphanedPastedContent(currentState.PastedContent, expandedPasteID(currentState.ExpandedPaste), beforeChanged, newLines)
		out := currentState
		out.Lines = newLines
		out.CursorRow = newCursorRow
		out.CursorCol = newCursorCol
		out.PreferredCol = nil
		out.PastedContent = newPasted
		return out

	case "delete_word_right":
		stateWithUndo := PushUndo(state)
		currentState := DetachExpandedPaste(stateWithUndo)
		lineContent := currentState.currentLine(currentState.CursorRow)
		lineLen := tbCpLen(lineContent)
		if currentState.CursorCol >= lineLen && currentState.CursorRow == len(currentState.Lines)-1 {
			return currentState
		}
		newLines := append([]string(nil), currentState.Lines...)
		var beforeChanged []string
		if currentState.CursorCol >= lineLen {
			nextLine := currentState.currentLine(currentState.CursorRow + 1)
			beforeChanged = []string{lineContent, nextLine}
			newLines[currentState.CursorRow] = lineContent + nextLine
			newLines = spliceLines(newLines, currentState.CursorRow+1, 1)
		} else {
			beforeChanged = []string{lineContent}
			end := lineLen
			if nextWordStart, ok := FindNextWordStartInLine(lineContent, currentState.CursorCol); ok {
				end = nextWordStart
			}
			newLines[currentState.CursorRow] = tbCpSlice(lineContent, 0, currentState.CursorCol) + tbCpSlice(lineContent, end)
		}
		newPasted := pruneOrphanedPastedContent(currentState.PastedContent, expandedPasteID(currentState.ExpandedPaste), beforeChanged, newLines)
		out := currentState
		out.Lines = newLines
		out.PreferredCol = nil
		out.PastedContent = newPasted
		return out

	case "kill_line_right":
		stateWithUndo := PushUndo(state)
		currentState := DetachExpandedPaste(stateWithUndo)
		lineContent := currentState.currentLine(currentState.CursorRow)
		if currentState.CursorCol < currentState.currentLineLen(currentState.CursorRow) {
			newLines := append([]string(nil), currentState.Lines...)
			beforeChanged := []string{lineContent}
			newLines[currentState.CursorRow] = tbCpSlice(lineContent, 0, currentState.CursorCol)
			newPasted := pruneOrphanedPastedContent(currentState.PastedContent, expandedPasteID(currentState.ExpandedPaste), beforeChanged, newLines)
			out := currentState
			out.Lines = newLines
			out.PreferredCol = nil
			out.PastedContent = newPasted
			return out
		}
		if currentState.CursorRow < len(currentState.Lines)-1 {
			nextLine := currentState.currentLine(currentState.CursorRow + 1)
			newLines := append([]string(nil), currentState.Lines...)
			beforeChanged := []string{lineContent, nextLine}
			newLines[currentState.CursorRow] = lineContent + nextLine
			newLines = spliceLines(newLines, currentState.CursorRow+1, 1)
			newPasted := pruneOrphanedPastedContent(currentState.PastedContent, expandedPasteID(currentState.ExpandedPaste), beforeChanged, newLines)
			out := currentState
			out.Lines = newLines
			out.PreferredCol = nil
			out.PastedContent = newPasted
			return out
		}
		return currentState

	case "kill_line_left":
		stateWithUndo := PushUndo(state)
		currentState := DetachExpandedPaste(stateWithUndo)
		if currentState.CursorCol > 0 {
			lineContent := currentState.currentLine(currentState.CursorRow)
			newLines := append([]string(nil), currentState.Lines...)
			beforeChanged := []string{lineContent}
			newLines[currentState.CursorRow] = tbCpSlice(lineContent, currentState.CursorCol)
			newPasted := pruneOrphanedPastedContent(currentState.PastedContent, expandedPasteID(currentState.ExpandedPaste), beforeChanged, newLines)
			out := currentState
			out.Lines = newLines
			out.CursorCol = 0
			out.PreferredCol = nil
			out.PastedContent = newPasted
			return out
		}
		return currentState

	case "undo":
		if len(state.UndoStack) == 0 {
			return state
		}
		restore := state.UndoStack[len(state.UndoStack)-1]
		currentSnapshot := UndoHistoryEntry{
			Lines:         append([]string(nil), state.Lines...),
			CursorRow:     state.CursorRow,
			CursorCol:     state.CursorCol,
			PastedContent: copyStringMap(state.PastedContent),
		}
		if state.ExpandedPaste != nil {
			copied := *state.ExpandedPaste
			currentSnapshot.ExpandedPaste = &copied
		}
		out := state
		out.Lines = append([]string(nil), restore.Lines...)
		out.CursorRow = restore.CursorRow
		out.CursorCol = restore.CursorCol
		out.PastedContent = copyStringMap(restore.PastedContent)
		out.ExpandedPaste = restore.ExpandedPaste
		out.UndoStack = append([]UndoHistoryEntry(nil), state.UndoStack[:len(state.UndoStack)-1]...)
		out.RedoStack = append(append([]UndoHistoryEntry(nil), state.RedoStack...), currentSnapshot)
		return out

	case "redo":
		if len(state.RedoStack) == 0 {
			return state
		}
		restore := state.RedoStack[len(state.RedoStack)-1]
		currentSnapshot := UndoHistoryEntry{
			Lines:         append([]string(nil), state.Lines...),
			CursorRow:     state.CursorRow,
			CursorCol:     state.CursorCol,
			PastedContent: copyStringMap(state.PastedContent),
		}
		if state.ExpandedPaste != nil {
			copied := *state.ExpandedPaste
			currentSnapshot.ExpandedPaste = &copied
		}
		out := state
		out.Lines = append([]string(nil), restore.Lines...)
		out.CursorRow = restore.CursorRow
		out.CursorCol = restore.CursorCol
		out.PastedContent = copyStringMap(restore.PastedContent)
		out.ExpandedPaste = restore.ExpandedPaste
		out.RedoStack = append([]UndoHistoryEntry(nil), state.RedoStack[:len(state.RedoStack)-1]...)
		out.UndoStack = append(append([]UndoHistoryEntry(nil), state.UndoStack...), currentSnapshot)
		return out

	case "replace_range":
		nextState := PushUndo(state)
		newState := ReplaceRangeInternal(nextState, action.StartRow, action.StartCol, action.EndRow, action.EndCol, action.Text)
		oldLineCount := action.EndRow - action.StartRow + 1
		newLineCount := len(newState.Lines) - (len(nextState.Lines) - oldLineCount)
		lineDelta := newLineCount - oldLineCount
		newExpandedPaste, isDetached := ShiftExpandedRegions(nextState.ExpandedPaste, action.StartRow, lineDelta, action.EndRow)
		newPasted := copyStringMap(newState.PastedContent)
		if isDetached && nextState.ExpandedPaste != nil {
			delete(newPasted, nextState.ExpandedPaste.ID)
		}
		out := newState
		out.PastedContent = newPasted
		out.ExpandedPaste = newExpandedPaste
		return out

	case "move_to_offset":
		newRow, newCol := OffsetToLogicalPos(strings.Join(state.Lines, "\n"), action.Offset)
		state.CursorRow = newRow
		state.CursorCol = newCol
		state.PreferredCol = nil
		return state

	case "create_undo_snapshot":
		return PushUndo(state)

	case "toggle_paste_expansion":
		return reduceTogglePasteExpansion(state, action)
	}

	if strings.HasPrefix(action.Type, "vim_") {
		return HandleVimAction(state, action)
	}
	return state
}

func expandedPasteID(info *ExpandedPasteInfo) string {
	if info == nil {
		return ""
	}
	return info.ID
}

type tbPlaceholder struct {
	LogStart int
	LogEnd   int
	Type     string
	ID       string
}

func findAtomicPlaceholder(line string, cursorCol int, transformations []Transformation, forBackspace bool) *tbPlaceholder {
	_ = line
	for _, transform := range transformations {
		if (forBackspace && cursorCol == transform.LogEnd) || (!forBackspace && cursorCol == transform.LogStart) {
			return &tbPlaceholder{
				LogStart: transform.LogStart,
				LogEnd:   transform.LogEnd,
				Type:     transform.Type,
				ID:       transform.ID,
			}
		}
	}
	return nil
}

func reduceTogglePasteExpansion(state TextBufferState, action TextBufferAction) TextBufferState {
	id := action.ID
	row := action.Row
	col := action.Col
	expanded := state.ExpandedPaste
	if expanded != nil && expanded.ID == id {
		nextState := PushUndo(state)
		newLines := spliceLines(append([]string(nil), nextState.Lines...), expanded.StartLine, expanded.LineCount,
			expanded.Prefix+id+expanded.Suffix)
		nextState.Lines = newLines
		nextState.CursorRow = expanded.StartLine
		nextState.CursorCol = tbCpLen(expanded.Prefix) + tbCpLen(id)
		nextState.PreferredCol = nil
		nextState.ExpandedPaste = nil
		return nextState
	}

	currentState := state
	targetRow := row
	if state.ExpandedPaste != nil {
		existing := state.ExpandedPaste
		lineDelta := 1 - existing.LineCount
		if targetRow != 0 && targetRow > existing.StartLine {
			targetRow += lineDelta
		}
		currentState = reduceTogglePasteExpansion(state, TextBufferAction{
			Type: "toggle_paste_expansion",
			ID:   existing.ID,
			Row:  existing.StartLine,
		})
		currentState.TransformationsByLine = CalculateTransformations(currentState.Lines)
	}

	content, ok := currentState.PastedContent[id]
	if !ok {
		return currentState
	}
	lineIndex := -1
	placeholderStart := -1
	tryFindOnLine := func(idx int) bool {
		if idx < 0 || idx >= len(currentState.TransformationsByLine) {
			return false
		}
		transforms := currentState.TransformationsByLine[idx]
		var found *Transformation
		for i := range transforms {
			t := &transforms[i]
			if t.Type == "paste" && t.ID == id && col >= t.LogStart && col <= t.LogEnd {
				found = t
				break
			}
		}
		if found == nil {
			for i := range transforms {
				t := &transforms[i]
				if t.Type == "paste" && t.ID == id {
					found = t
					break
				}
			}
		}
		if found != nil {
			lineIndex = idx
			placeholderStart = found.LogStart
			return true
		}
		return false
	}
	if targetRow >= 0 && targetRow < len(currentState.Lines) {
		tryFindOnLine(targetRow)
	}
	if lineIndex == -1 {
		for i := range currentState.Lines {
			if tryFindOnLine(i) {
				break
			}
		}
	}
	if lineIndex == -1 {
		return currentState
	}
	nextState := PushUndo(currentState)
	line := nextState.Lines[lineIndex]
	prefix := tbCpSlice(line, 0, placeholderStart)
	suffix := tbCpSlice(line, placeholderStart+tbCpLen(id))
	contentLines := strings.Split(content, "\n")
	var expandedLines []string
	if len(contentLines) == 1 {
		expandedLines = []string{prefix + contentLines[0] + suffix}
	} else {
		expandedLines = append([]string{prefix + contentLines[0]}, contentLines[1:len(contentLines)-1]...)
		expandedLines = append(expandedLines, contentLines[len(contentLines)-1]+suffix)
	}
	newLines := spliceLines(append([]string(nil), nextState.Lines...), lineIndex, 1, expandedLines...)
	lastExpanded := expandedLines[len(expandedLines)-1]
	nextState.Lines = newLines
	nextState.CursorRow = lineIndex + len(expandedLines) - 1
	nextState.CursorCol = tbCpLen(lastExpanded) - tbCpLen(suffix)
	nextState.PreferredCol = nil
	nextState.ExpandedPaste = &ExpandedPasteInfo{
		ID:        id,
		StartLine: lineIndex,
		LineCount: len(expandedLines),
		Prefix:    prefix,
		Suffix:    suffix,
	}
	return nextState
}

// reduceMove 处理视觉与逻辑方向的移动。
func reduceMove(state TextBufferState, dir Direction) TextBufferState {
	lines := state.Lines
	cursorRow := state.CursorRow
	cursorCol := state.CursorCol
	if dir == DirLeft || dir == DirRight || dir == DirUp || dir == DirDown || dir == DirHome || dir == DirEnd {
		visualCursor := tbCalculateVisualCursorFromLayout(state.VisualLayout, [2]int{cursorRow, cursorCol})
		visualLines := state.VisualLayout.VisualLines
		newVisualRow := visualCursor[0]
		newVisualCol := visualCursor[1]
		newPreferred := state.PreferredCol
		currentVisLineLen := 0
		if newVisualRow < len(visualLines) {
			currentVisLineLen = tbCpLen(visualLines[newVisualRow])
		}
		switch dir {
		case DirLeft:
			newPreferred = nil
			if newVisualCol > 0 {
				newVisualCol--
			} else if newVisualRow > 0 {
				newVisualRow--
				if newVisualRow < len(visualLines) {
					newVisualCol = tbCpLen(visualLines[newVisualRow])
				}
			}
		case DirRight:
			newPreferred = nil
			if newVisualCol < currentVisLineLen {
				newVisualCol++
			} else if newVisualRow < len(visualLines)-1 {
				newVisualRow++
				newVisualCol = 0
			}
		case DirUp:
			if newVisualRow > 0 {
				if newPreferred == nil {
					value := newVisualCol
					newPreferred = &value
				}
				newVisualRow--
				newVisualCol = tbClampInt(*newPreferred, 0, visualLineLenAt(visualLines, newVisualRow))
			}
		case DirDown:
			if newVisualRow < len(visualLines)-1 {
				if newPreferred == nil {
					value := newVisualCol
					newPreferred = &value
				}
				newVisualRow++
				newVisualCol = tbClampInt(*newPreferred, 0, visualLineLenAt(visualLines, newVisualRow))
			}
		case DirHome:
			newPreferred = nil
			newVisualCol = 0
		case DirEnd:
			newPreferred = nil
			newVisualCol = currentVisLineLen
		}
		if newVisualRow >= 0 && newVisualRow < len(state.VisualLayout.VisualToLogicalMap) {
			logRow := state.VisualLayout.VisualToLogicalMap[newVisualRow][0]
			logicalStartCol := state.VisualLayout.VisualToLogicalMap[newVisualRow][1]
			transformedToLogicalMap := []int{}
			if logRow < len(state.VisualLayout.TransformedToLogicalMaps) {
				transformedToLogicalMap = state.VisualLayout.TransformedToLogicalMaps[logRow]
			}
			transformedStartCol := 0
			for transformedStartCol < len(transformedToLogicalMap) &&
				transformedToLogicalMap[transformedStartCol] < logicalStartCol {
				transformedStartCol++
			}
			maxIndex := len(transformedToLogicalMap) - 1
			if maxIndex < 0 {
				maxIndex = 0
			}
			clamped := transformedStartCol + newVisualCol
			if clamped > maxIndex {
				clamped = maxIndex
			}
			newLogicalCol := tbCpLen("")
			if logRow < len(lines) {
				newLogicalCol = tbCpLen(lines[logRow])
			}
			if clamped >= 0 && clamped < len(transformedToLogicalMap) {
				newLogicalCol = transformedToLogicalMap[clamped]
			}
			state.CursorRow = logRow
			state.CursorCol = newLogicalCol
			state.PreferredCol = newPreferred
		}
		return state
	}

	switch dir {
	case DirWordLeft:
		if cursorCol == 0 && cursorRow == 0 {
			return state
		}
		if cursorCol == 0 {
			state.CursorRow--
			state.CursorCol = tbCpLen(state.currentLine(state.CursorRow))
		} else {
			lineContent := state.currentLine(cursorRow)
			state.CursorCol = tbFindPrevWordBoundary(lineContent, cursorCol)
		}
		state.PreferredCol = nil
		return state
	case DirWordRight:
		lineContent := state.currentLine(cursorRow)
		if cursorRow == len(lines)-1 && cursorCol == tbCpLen(lineContent) {
			return state
		}
		lineLen := tbCpLen(lineContent)
		if cursorCol >= lineLen {
			state.CursorRow++
			state.CursorCol = 0
		} else {
			state.CursorCol = tbFindNextWordBoundary(lineContent, cursorCol)
		}
		state.PreferredCol = nil
		return state
	}
	return state
}

func visualLineLenAt(lines []string, index int) int {
	if index < 0 || index >= len(lines) {
		return 0
	}
	return tbCpLen(lines[index])
}

// tbStripUnsafeCharacters 移除会破坏终端渲染的控制字符。
func tbStripUnsafeCharacters(text string) string {
	// 先移除 ANSI CSI 序列与 C0/C1 控制字符，保留 TAB/LF/CR 与 ZWJ/ZWNJ。
	var out strings.Builder
	runes := []rune(text)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == 0x1b {
			if i+1 < len(runes) && runes[i+1] == '[' {
				j := i + 2
				for j < len(runes) && ((runes[j] >= 0x30 && runes[j] <= 0x3f) || (runes[j] >= 0x20 && runes[j] <= 0x2f)) {
					j++
				}
				if j < len(runes) {
					i = j
				} else {
					i = len(runes)
				}
				continue
			}
			continue
		}
		if r == '\t' || r == '\n' || r == '\r' {
			out.WriteRune(r)
			continue
		}
		if r <= 0x08 || r == 0x0b || r == 0x0c || (r >= 0x0e && r <= 0x1f) || (r >= 0x80 && r <= 0x9f) {
			continue
		}
		switch r {
		case 0x200e, 0x200f, 0x200b, 0xfeff:
			continue
		}
		if r >= 0x202a && r <= 0x202e {
			continue
		}
		if r >= 0x2066 && r <= 0x2069 {
			continue
		}
		out.WriteRune(r)
	}
	return out.String()
}

// OpenTextBufferInExternalEditor 在外部编辑器里打开缓冲区内容并返回新文本。
// 原 TS 是 hook 内的回调；这里保持同样的临时文件、换行归一与占位符回折叠行为。
func OpenTextBufferInExternalEditor(text string, pastedContent map[string]string) (string, bool) {
	tmpDir, err := os.MkdirTemp("", "gemini-edit-")
	if err != nil {
		return "", false
	}
	filePath := filepath.Join(tmpDir, "buffer.txt")
	expanded := ExpandPastePlaceholders(text, pastedContent)
	if err := os.WriteFile(filePath, []byte(expanded), 0o600); err != nil {
		_ = os.RemoveAll(tmpDir)
		return "", false
	}
	defer func() {
		_ = os.Remove(filePath)
		_ = os.Remove(tmpDir)
	}()
	if err := openExternalEditor(filePath); err != nil {
		return "", false
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return "", false
	}
	newText := strings.ReplaceAll(strings.ReplaceAll(string(data), "\r\n", "\n"), "\r", "\n")
	// 按内容长度从大到小尝试把未修改的粘贴折叠回占位符。
	type placeholder struct {
		id      string
		content string
	}
	placeholders := make([]placeholder, 0, len(pastedContent))
	for id, content := range pastedContent {
		placeholders = append(placeholders, placeholder{id: id, content: content})
	}
	for i := 1; i < len(placeholders); i++ {
		for j := i; j > 0 && len(placeholders[j].content) > len(placeholders[j-1].content); j-- {
			placeholders[j], placeholders[j-1] = placeholders[j-1], placeholders[j]
		}
	}
	for _, item := range placeholders {
		if strings.Contains(newText, item.content) {
			newText = strings.Replace(newText, item.content, item.id, 1)
		}
	}
	return newText, true
}

func openExternalEditor(filePath string) error {
	editor := os.Getenv("VISUAL")
	if editor == "" {
		editor = os.Getenv("EDITOR")
	}
	if editor == "" {
		editor = "vi"
	}
	cmd := exec.Command(editor, filePath)
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
