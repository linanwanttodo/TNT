// 圆语输入框的 vim 缓冲适配：把 vim 状态机产出的缓冲区动作落到简单 TextBuffer 上。
package ui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/cli/ui/vim"
)

type tuiVimBuffer struct {
	b            *TextBuffer
	yank         string
	yankLinewise bool
	undoText     string
}

func newTuiVimBuffer(b *TextBuffer) *tuiVimBuffer {
	return &tuiVimBuffer{b: b}
}

func (v *tuiVimBuffer) linesPos() ([]string, int, int) {
	text := v.b.Text()
	runes := []rune(text)
	cursor := v.b.Cursor()
	if cursor > len(runes) {
		cursor = len(runes)
	}
	row, col := 0, 0
	for i := 0; i < cursor; i++ {
		if runes[i] == '\n' {
			row++
			col = 0
		} else {
			col++
		}
	}
	return strings.Split(text, "\n"), row, col
}

func (v *tuiVimBuffer) commit(lines []string, row, col int) {
	if len(lines) == 0 {
		lines = []string{""}
	}
	if row < 0 {
		row = 0
	}
	if row >= len(lines) {
		row = len(lines) - 1
	}
	lineLen := utf8.RuneCountInString(lines[row])
	if col < 0 {
		col = 0
	}
	if col > lineLen {
		col = lineLen
	}
	offset := 0
	for i := 0; i < row; i++ {
		offset += utf8.RuneCountInString(lines[i]) + 1
	}
	offset += col
	v.b.SetText(strings.Join(lines, "\n"))
	v.b.SetCursor(offset)
}

func (v *tuiVimBuffer) lineRunes(lines []string, row int) []rune {
	if row < 0 || row >= len(lines) {
		return nil
	}
	return []rune(lines[row])
}

func (v *tuiVimBuffer) isWord(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r)
}

func (v *tuiVimBuffer) moveWordForward(count int, big bool) {
	lines, row, col := v.linesPos()
	for n := 0; n < count; n++ {
		runes := v.lineRunes(lines, row)
		for col < len(runes) && !unicode.IsSpace(runes[col]) {
			if !big && !v.isWord(runes[col]) {
				// 标点单独成词：停在标点开头。
				break
			}
			col++
		}
		for {
			runes = v.lineRunes(lines, row)
			for col < len(runes) && unicode.IsSpace(runes[col]) {
				col++
			}
			if col < len(runes) {
				break
			}
			if row+1 >= len(lines) {
				if len(runes) > 0 {
					col = len(runes) - 1
				}
				break
			}
			row++
			col = 0
		}
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) moveWordBackward(count int, big bool) {
	lines, row, col := v.linesPos()
	for n := 0; n < count; n++ {
		if col > 0 {
			col--
		}
		for {
			runes := v.lineRunes(lines, row)
			for col > 0 && unicode.IsSpace(runes[col]) {
				col--
			}
			if col > 0 || row == 0 {
				break
			}
			row--
			col = len(v.lineRunes(lines, row))
			if col > 0 {
				col--
			}
		}
		runes := v.lineRunes(lines, row)
		if col < len(runes) && v.isWord(runes[col]) {
			for col > 0 && v.isWord(runes[col-1]) {
				col--
			}
		}
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) moveWordEnd(count int) {
	lines, row, col := v.linesPos()
	for n := 0; n < count; n++ {
		runes := v.lineRunes(lines, row)
		if col < len(runes) {
			col++
		}
		for {
			runes = v.lineRunes(lines, row)
			for col < len(runes) && unicode.IsSpace(runes[col]) {
				col++
			}
			if col < len(runes) {
				break
			}
			if row+1 >= len(lines) {
				if len(runes) > 0 {
					col = len(runes) - 1
				}
				break
			}
			row++
			col = 0
		}
		runes = v.lineRunes(lines, row)
		for col+1 < len(runes) && !unicode.IsSpace(runes[col+1]) {
			col++
		}
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) deleteRange(lines []string, r1, c1, r2, c2 int) ([]string, int, int) {
	if r1 > r2 || (r1 == r2 && c1 > c2) {
		r1, r2 = r2, r1
		c1, c2 = c2, c1
	}
	if r1 < 0 {
		r1 = 0
	}
	if r2 >= len(lines) {
		r2 = len(lines) - 1
	}
	if r1 == r2 {
		runes := []rune(lines[r1])
		if c1 > len(runes) {
			c1 = len(runes)
		}
		if c2 > len(runes) {
			c2 = len(runes)
		}
		v.yank = string(runes[c1:c2])
		v.yankLinewise = false
		lines[r1] = string(append(append([]rune{}, runes[:c1]...), runes[c2:]...))
		return lines, r1, c1
	}
	var yanked []string
	runes1 := []rune(lines[r1])
	if c1 > len(runes1) {
		c1 = len(runes1)
	}
	yanked = append(yanked, string(runes1[c1:]))
	for r := r1 + 1; r < r2; r++ {
		yanked = append(yanked, lines[r])
	}
	runes2 := []rune(lines[r2])
	if c2 > len(runes2) {
		c2 = len(runes2)
	}
	yanked = append(yanked, string(runes2[:c2]))
	v.yank = strings.Join(yanked, "\n")
	v.yankLinewise = false
	merged := string(append(append([]rune{}, runes1[:c1]...), runes2[c2:]...))
	newLines := append([]string{}, lines[:r1]...)
	newLines = append(newLines, merged)
	newLines = append(newLines, lines[r2+1:]...)
	return newLines, r1, c1
}

func (v *tuiVimBuffer) saveUndo() {
	v.undoText = v.b.Text()
}

func (v *tuiVimBuffer) VimMoveLeft(count int) {
	lines, row, col := v.linesPos()
	v.commit(lines, row, col-count)
}

func (v *tuiVimBuffer) VimMoveRight(count int) {
	lines, row, col := v.linesPos()
	v.commit(lines, row, col+count)
}

func (v *tuiVimBuffer) VimMoveUp(count int) {
	lines, row, col := v.linesPos()
	v.commit(lines, row-count, col)
}

func (v *tuiVimBuffer) VimMoveDown(count int) {
	lines, row, col := v.linesPos()
	v.commit(lines, row+count, col)
}

func (v *tuiVimBuffer) VimMoveWordForward(count int)     { v.moveWordForward(count, false) }
func (v *tuiVimBuffer) VimMoveBigWordForward(count int)  { v.moveWordForward(count, true) }
func (v *tuiVimBuffer) VimMoveWordBackward(count int)    { v.moveWordBackward(count, false) }
func (v *tuiVimBuffer) VimMoveBigWordBackward(count int) { v.moveWordBackward(count, true) }
func (v *tuiVimBuffer) VimMoveWordEnd(count int)         { v.moveWordEnd(count) }
func (v *tuiVimBuffer) VimMoveBigWordEnd(count int)      { v.moveWordEnd(count) }

func (v *tuiVimBuffer) VimMoveToLineStart() {
	lines, row, _ := v.linesPos()
	v.commit(lines, row, 0)
}

func (v *tuiVimBuffer) VimMoveToFirstNonWhitespace() {
	lines, row, _ := v.linesPos()
	runes := v.lineRunes(lines, row)
	col := 0
	for col < len(runes) && unicode.IsSpace(runes[col]) {
		col++
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimMoveToLineEnd() {
	lines, row, _ := v.linesPos()
	runes := v.lineRunes(lines, row)
	col := len(runes) - 1
	if col < 0 {
		col = 0
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimMoveToFirstLine() {
	lines, _, _ := v.linesPos()
	v.commit(lines, 0, 0)
}

func (v *tuiVimBuffer) VimMoveToLastLine() {
	lines, _, _ := v.linesPos()
	row := len(lines) - 1
	col := len(v.lineRunes(lines, row)) - 1
	if col < 0 {
		col = 0
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimMoveToLine(line int) {
	lines, _, _ := v.linesPos()
	row := line - 1
	col := len(v.lineRunes(lines, row)) - 1
	if col < 0 {
		col = 0
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) findChar(char string, count int, till, forward bool) {
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	target := []rune(char)
	if len(target) == 0 {
		return
	}
	ch := target[0]
	dir := 1
	if !forward {
		dir = -1
	}
	i := col
	for n := 0; n < count; n++ {
		found := -1
		for j := i + dir; j >= 0 && j < len(runes); j += dir {
			if runes[j] == ch {
				found = j
				break
			}
		}
		if found == -1 {
			return
		}
		i = found
	}
	if till {
		i -= dir
	}
	v.commit(lines, row, i)
}

func (v *tuiVimBuffer) VimFindCharForward(char string, count int, till bool) {
	v.findChar(char, count, till, true)
}
func (v *tuiVimBuffer) VimFindCharBackward(char string, count int, till bool) {
	v.findChar(char, count, till, false)
}

func (v *tuiVimBuffer) VimDeleteChar(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	end := col + count
	if end > len(runes) {
		end = len(runes)
	}
	if end <= col {
		return
	}
	lines, row, col = v.deleteRange(lines, row, col, row, end)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteCharBefore(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	start := col - count
	if start < 0 {
		start = 0
	}
	lines, row, col = v.deleteRange(lines, row, start, row, col)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimToggleCase(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	for i := col; i < len(runes) && i < col+count; i++ {
		if unicode.IsUpper(runes[i]) {
			runes[i] = unicode.ToLower(runes[i])
		} else {
			runes[i] = unicode.ToUpper(runes[i])
		}
	}
	lines[row] = string(runes)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimReplaceChar(char string, count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	repl := []rune(char)
	if len(repl) == 0 {
		return
	}
	for i := col; i < len(runes) && i < col+count; i++ {
		runes[i] = repl[0]
	}
	lines[row] = string(runes)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimJoinLines(count int) {
	v.saveUndo()
	lines, row, _ := v.linesPos()
	for n := 0; n < count && row < len(lines)-1; n++ {
		joined := strings.TrimLeft(lines[row+1], " \t")
		if joined != "" {
			joined = " " + joined
		}
		lines[row] += joined
		lines = append(lines[:row+1], lines[row+2:]...)
	}
	v.commit(lines, row, len([]rune(lines[row]))-1)
}

func (v *tuiVimBuffer) VimIndentLines(count int) {
	v.saveUndo()
	lines, row, _ := v.linesPos()
	for n := 0; n < count && row+n < len(lines); n++ {
		lines[row+n] = "  " + lines[row+n]
	}
	v.commit(lines, row, 0)
}

func (v *tuiVimBuffer) VimDedentLines(count int) {
	v.saveUndo()
	lines, row, _ := v.linesPos()
	for n := 0; n < count && row+n < len(lines); n++ {
		line := lines[row+n]
		cut := 0
		for cut < 2 && cut < len(line) && (line[cut] == ' ' || line[cut] == '\t') {
			cut++
		}
		lines[row+n] = line[cut:]
	}
	v.commit(lines, row, 0)
}

func (v *tuiVimBuffer) deleteLineRange(count int) {
	v.saveUndo()
	lines, row, _ := v.linesPos()
	if count < 1 {
		count = 1
	}
	end := row + count
	if end > len(lines) {
		end = len(lines)
	}
	v.yank = strings.Join(lines[row:end], "\n")
	v.yankLinewise = true
	if end-row >= len(lines) {
		lines = []string{""}
		row = 0
	} else {
		lines = append(append([]string{}, lines[:row]...), lines[end:]...)
	}
	v.commit(lines, row, 0)
}

func (v *tuiVimBuffer) VimDeleteWordForward(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	end := col
	for n := 0; n < count && end < len(runes); n++ {
		if unicode.IsSpace(runes[end]) {
			for end < len(runes) && unicode.IsSpace(runes[end]) {
				end++
			}
		} else {
			for end < len(runes) && !unicode.IsSpace(runes[end]) {
				end++
			}
		}
	}
	if end == col {
		if row+1 < len(lines) {
			lines, row, col = v.deleteRange(lines, row, col, row+1, 0)
			v.commit(lines, row, col)
		}
		return
	}
	lines, row, col = v.deleteRange(lines, row, col, row, end)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteWordBackward(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	start := col
	for n := 0; n < count && start > 0; n++ {
		start--
		for start > 0 && unicode.IsSpace(runes[start]) {
			start--
		}
		for start > 0 && !unicode.IsSpace(runes[start-1]) {
			start--
		}
	}
	lines, row, col = v.deleteRange(lines, row, start, row, col)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteWordEnd(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	end := col
	for n := 0; n < count; n++ {
		runes := v.lineRunes(lines, row)
		if end < len(runes) {
			end++
		}
		for end < len(runes) && unicode.IsSpace(runes[end]) {
			end++
		}
		for end < len(runes) && !unicode.IsSpace(runes[end]) {
			end++
		}
	}
	lines, row, col = v.deleteRange(lines, row, col, row, end)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteBigWordForward(count int)  { v.VimDeleteWordForward(count) }
func (v *tuiVimBuffer) VimDeleteBigWordBackward(count int) { v.VimDeleteWordBackward(count) }
func (v *tuiVimBuffer) VimDeleteBigWordEnd(count int)      { v.VimDeleteWordEnd(count) }

func (v *tuiVimBuffer) VimDeleteLine(count int) {
	v.deleteLineRange(count)
}

func (v *tuiVimBuffer) VimDeleteToEndOfLine(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	if col > len(runes) {
		col = len(runes)
	}
	if col == len(runes) && count > 1 {
		// 空行的 x 删除换行
		lines, row, col = v.deleteRange(lines, row, col, row+1, 0)
		v.commit(lines, row, col)
		return
	}
	lines, row, col = v.deleteRange(lines, row, col, row, len(runes))
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteToStartOfLine() {
	v.saveUndo()
	lines, row, col := v.linesPos()
	lines, row, col = v.deleteRange(lines, row, 0, row, col)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteToFirstNonWhitespace() {
	v.saveUndo()
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	first := 0
	for first < len(runes) && unicode.IsSpace(runes[first]) {
		first++
	}
	lines, row, col = v.deleteRange(lines, row, first, row, col)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteToFirstLine(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	lines, row, col = v.deleteRange(lines, 0, 0, row, col)
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteToLastLine(count int) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	last := len(lines) - 1
	lines, row, col = v.deleteRange(lines, row, col, last, len(v.lineRunes(lines, last)))
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) deleteToChar(char string, count int, till, forward bool) {
	v.saveUndo()
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	target := []rune(char)
	if len(target) == 0 {
		return
	}
	ch := target[0]
	dir := 1
	if !forward {
		dir = -1
	}
	i := col
	for n := 0; n < count; n++ {
		found := -1
		for j := i + dir; j >= 0 && j < len(runes); j += dir {
			if runes[j] == ch {
				found = j
				break
			}
		}
		if found == -1 {
			return
		}
		i = found
	}
	if till {
		i -= dir
	}
	if forward {
		lines, row, col = v.deleteRange(lines, row, col, row, i+1)
	} else {
		lines, row, col = v.deleteRange(lines, row, i, row, col)
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) VimDeleteToCharForward(char string, count int, till bool) {
	v.deleteToChar(char, count, till, true)
}
func (v *tuiVimBuffer) VimDeleteToCharBackward(char string, count int, till bool) {
	v.deleteToChar(char, count, till, false)
}

func (v *tuiVimBuffer) changeLines(count int) {
	v.deleteLineRange(count)
	lines, row, _ := v.linesPos()
	lines[row] = ""
	v.commit(lines, row, 0)
}

func (v *tuiVimBuffer) VimChangeWordForward(count int)     { v.VimDeleteWordForward(count) }
func (v *tuiVimBuffer) VimChangeWordBackward(count int)    { v.VimDeleteWordBackward(count) }
func (v *tuiVimBuffer) VimChangeWordEnd(count int)         { v.VimDeleteWordEnd(count) }
func (v *tuiVimBuffer) VimChangeBigWordForward(count int)  { v.VimChangeWordForward(count) }
func (v *tuiVimBuffer) VimChangeBigWordBackward(count int) { v.VimChangeWordBackward(count) }
func (v *tuiVimBuffer) VimChangeBigWordEnd(count int)      { v.VimChangeWordEnd(count) }
func (v *tuiVimBuffer) VimChangeLine(count int)            { v.changeLines(count) }

func (v *tuiVimBuffer) VimChangeToEndOfLine(count int) {
	v.VimDeleteToEndOfLine(count)
}

func (v *tuiVimBuffer) VimChangeToStartOfLine() {
	v.VimDeleteToStartOfLine()
}

func (v *tuiVimBuffer) VimChangeToFirstNonWhitespace() {
	v.VimDeleteToFirstNonWhitespace()
}

func (v *tuiVimBuffer) VimChangeMovement(movement string, count int) {
	switch movement {
	case "h":
		v.VimDeleteCharBefore(count)
	case "l":
		v.VimDeleteChar(count)
	case "j":
		v.saveUndo()
		lines, row, _ := v.linesPos()
		end := row + count
		if end >= len(lines) {
			end = len(lines) - 1
		}
		lines, row, col := v.deleteRange(lines, row, 0, end, len(v.lineRunes(lines, end)))
		v.commit(lines, row, col)
	case "k":
		v.saveUndo()
		lines, row, _ := v.linesPos()
		start := row - count
		if start < 0 {
			start = 0
		}
		lines, row, col := v.deleteRange(lines, start, 0, row, len(v.lineRunes(lines, row)))
		v.commit(lines, row, col)
	}
}

func (v *tuiVimBuffer) VimYankLine(count int) {
	lines, row, _ := v.linesPos()
	end := row + count
	if end > len(lines) {
		end = len(lines)
	}
	v.yank = strings.Join(lines[row:end], "\n")
	v.yankLinewise = true
}

func (v *tuiVimBuffer) VimYankWordForward(count int) {
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	end := col
	for i := 0; i < count && end < len(runes); i++ {
		for end < len(runes) && unicode.IsSpace(runes[end]) {
			end++
		}
		for end < len(runes) && !unicode.IsSpace(runes[end]) {
			end++
		}
	}
	v.yank = string(runes[col:end])
	v.yankLinewise = false
}

func (v *tuiVimBuffer) VimYankBigWordForward(count int) { v.VimYankWordForward(count) }
func (v *tuiVimBuffer) VimYankWordEnd(count int)        { v.VimYankWordForward(count) }
func (v *tuiVimBuffer) VimYankBigWordEnd(count int)     { v.VimYankWordForward(count) }

func (v *tuiVimBuffer) VimYankToEndOfLine(count int) {
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	if col > len(runes) {
		col = len(runes)
	}
	v.yank = string(runes[col:])
	v.yankLinewise = false
}

func (v *tuiVimBuffer) paste(count int, after bool) {
	v.saveUndo()
	if v.yank == "" {
		return
	}
	lines, row, col := v.linesPos()
	chunk := strings.Repeat(v.yank, count)
	if v.yankLinewise {
		yankLines := strings.Split(chunk, "\n")
		// 连续 count 份粘贴
		insert := []string{}
		for n := 0; n < count; n++ {
			insert = append(insert, strings.Split(v.yank, "\n")...)
		}
		_ = yankLines
		pos := row + 1
		if !after {
			pos = row
		}
		if pos > len(lines) {
			pos = len(lines)
		}
		newLines := append([]string{}, lines[:pos]...)
		newLines = append(newLines, insert...)
		newLines = append(newLines, lines[pos:]...)
		v.commit(newLines, pos, 0)
		return
	}
	runes := v.lineRunes(lines, row)
	insertAt := col
	if after && insertAt < len(runes) {
		insertAt++
	}
	newLine := string(append(append(append([]rune{}, runes[:insertAt]...), []rune(chunk)...), runes[insertAt:]...))
	lines[row] = newLine
	v.commit(lines, row, insertAt)
}

func (v *tuiVimBuffer) VimPasteAfter(count int)  { v.paste(count, true) }
func (v *tuiVimBuffer) VimPasteBefore(count int) { v.paste(count, false) }

func (v *tuiVimBuffer) VimInsertAtCursor() {}

func (v *tuiVimBuffer) VimAppendAtCursor() {
	lines, row, col := v.linesPos()
	runes := v.lineRunes(lines, row)
	if col < len(runes) {
		v.commit(lines, row, col+1)
	}
}

func (v *tuiVimBuffer) VimAppendAtLineEnd() {
	lines, row, _ := v.linesPos()
	v.commit(lines, row, len(v.lineRunes(lines, row)))
}

func (v *tuiVimBuffer) VimInsertAtLineStart() {
	lines, row, _ := v.linesPos()
	runes := v.lineRunes(lines, row)
	col := 0
	for col < len(runes) && unicode.IsSpace(runes[col]) {
		col++
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) openLine(below bool) {
	v.saveUndo()
	lines, row, _ := v.linesPos()
	pos := row + 1
	if !below {
		pos = row
	}
	newLines := append([]string{}, lines[:pos]...)
	newLines = append(newLines, "")
	newLines = append(newLines, lines[pos:]...)
	v.commit(newLines, pos, 0)
}

func (v *tuiVimBuffer) VimOpenLineBelow() { v.openLine(true) }
func (v *tuiVimBuffer) VimOpenLineAbove() { v.openLine(false) }

func (v *tuiVimBuffer) VimEscapeInsertMode() {
	lines, row, col := v.linesPos()
	if col > 0 {
		col--
	}
	v.commit(lines, row, col)
}

func (v *tuiVimBuffer) Undo() {
	if v.undoText != "" {
		v.b.SetText(v.undoText)
		v.b.SetCursor(utf8.RuneCountInString(v.undoText))
	}
}

var _ vim.VimBuffer = (*tuiVimBuffer)(nil)
