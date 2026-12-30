// Vim 动作处理器：删除/修改/移动/复制粘贴/缩进等归一化到输入缓冲状态。
//
// 来源：extensions/cli/src/ui/components/vim-buffer-actions.ts
package components

import (
	"regexp"
	"strings"
)

// VIM_SHIFT_WIDTH 是一个 > 或 < 增加/移除的列数（vim 默认 shiftwidth）。
const VIM_SHIFT_WIDTH = 2

var vimLeadingWhitespaceRe = regexp.MustCompile(`^[ \t]*`)
var vimWhitespaceRuneRe = regexp.MustCompile(`^\s$`)

func vimFindCharInLine(codePoints []rune, char rune, count, start, direction int) int {
	found := -1
	hits := 0
	for i := start; direction == 1 && i < len(codePoints) || direction == -1 && i >= 0; i += direction {
		if codePoints[i] == char {
			hits++
			if hits >= count {
				found = i
				break
			}
		}
	}
	return found
}

func vimLeadingIndentWidth(line string) int {
	match := vimLeadingWhitespaceRe.FindString(line)
	width := len(match)
	if width > VIM_SHIFT_WIDTH {
		width = VIM_SHIFT_WIDTH
	}
	return width
}

func clampNormalCursor(state TextBufferState) TextBufferState {
	line := state.currentLine(state.CursorRow)
	length := tbCpLen(line)
	maxCol := length - 1
	if maxCol < 0 {
		maxCol = 0
	}
	if state.CursorCol <= maxCol {
		return state
	}
	state.CursorCol = maxCol
	return state
}

func vimExtractRange(lines []string, startRow, startCol, endRow, endCol int) string {
	lineAt := func(r int) string {
		if r < 0 || r >= len(lines) {
			return ""
		}
		return lines[r]
	}
	sliceRunes := func(s string, start, end int) string {
		runes := tbToRunes(s)
		if start < 0 {
			start = 0
		}
		if end > len(runes) {
			end = len(runes)
		}
		if end < start {
			return ""
		}
		return string(runes[start:end])
	}
	if startRow == endRow {
		return sliceRunes(lineAt(startRow), startCol, endCol)
	}
	parts := []string{sliceRunes(lineAt(startRow), startCol, -1)}
	for r := startRow + 1; r < endRow; r++ {
		parts = append(parts, lineAt(r))
	}
	parts = append(parts, sliceRunes(lineAt(endRow), 0, endCol))
	return strings.Join(parts, "\n")
}

func vimIsWhitespaceRune(r rune) bool {
	return vimWhitespaceRuneRe.MatchString(string(r))
}

func vimFirstNonWhitespace(line string) int {
	runes := tbToRunes(line)
	index := 0
	for index < len(runes) && vimIsWhitespaceRune(runes[index]) {
		index++
	}
	return index
}

// HandleVimAction 执行全部 vim 动作；未知动作原样返回状态。
func HandleVimAction(state TextBufferState, action TextBufferAction) TextBufferState {
	lines := state.Lines
	cursorRow := state.CursorRow
	cursorCol := state.CursorCol

	switch action.Type {
	case "vim_delete_word_forward", "vim_change_word_forward":
		count := action.Count
		endRow, endCol := cursorRow, cursorCol
		for i := 0; i < count; i++ {
			if nextWord, ok := FindNextWordAcrossLines(lines, endRow, endCol, true); ok {
				endRow, endCol = nextWord.Row, nextWord.Col
			} else {
				currentLine := ""
				if endRow < len(lines) {
					currentLine = lines[endRow]
				}
				if wordEnd, ok := FindWordEndInLine(currentLine, endCol); ok {
					endCol = wordEnd + 1
				}
				break
			}
		}
		if endRow != cursorRow || endCol != cursorCol {
			yanked := vimExtractRange(lines, cursorRow, cursorCol, endRow, endCol)
			nextState := DetachExpandedPaste(PushUndo(state))
			newState := ReplaceRangeInternal(nextState, cursorRow, cursorCol, endRow, endCol, "")
			if action.Type == "vim_delete_word_forward" {
				out := clampNormalCursor(newState)
				out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
				return out
			}
			return newState
		}
		return state

	case "vim_delete_big_word_forward", "vim_change_big_word_forward":
		count := action.Count
		endRow, endCol := cursorRow, cursorCol
		for i := 0; i < count; i++ {
			if nextWord, ok := FindNextBigWordAcrossLines(lines, endRow, endCol, true); ok {
				endRow, endCol = nextWord.Row, nextWord.Col
			} else {
				currentLine := ""
				if endRow < len(lines) {
					currentLine = lines[endRow]
				}
				if wordEnd, ok := FindBigWordEndInLine(currentLine, endCol); ok {
					endCol = wordEnd + 1
				}
				break
			}
		}
		if endRow != cursorRow || endCol != cursorCol {
			yanked := vimExtractRange(lines, cursorRow, cursorCol, endRow, endCol)
			nextState := PushUndo(state)
			newState := ReplaceRangeInternal(nextState, cursorRow, cursorCol, endRow, endCol, "")
			if action.Type == "vim_delete_big_word_forward" {
				out := clampNormalCursor(newState)
				out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
				return out
			}
			return newState
		}
		return state

	case "vim_delete_word_backward", "vim_change_word_backward":
		startRow, startCol := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if prev, ok := FindPrevWordAcrossLines(lines, startRow, startCol); ok {
				startRow, startCol = prev.Row, prev.Col
			} else {
				break
			}
		}
		if startRow != cursorRow || startCol != cursorCol {
			nextState := DetachExpandedPaste(PushUndo(state))
			return ReplaceRangeInternal(nextState, startRow, startCol, cursorRow, cursorCol, "")
		}
		return state

	case "vim_delete_big_word_backward", "vim_change_big_word_backward":
		startRow, startCol := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if prev, ok := FindPrevBigWordAcrossLines(lines, startRow, startCol); ok {
				startRow, startCol = prev.Row, prev.Col
			} else {
				break
			}
		}
		if startRow != cursorRow || startCol != cursorCol {
			nextState := PushUndo(state)
			return ReplaceRangeInternal(nextState, startRow, startCol, cursorRow, cursorCol, "")
		}
		return state

	case "vim_delete_word_end", "vim_change_word_end":
		row, col := cursorRow, cursorCol
		endRow, endCol := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if wordEnd, ok := FindNextWordAcrossLines(lines, row, col, false); ok {
				endRow, endCol = wordEnd.Row, wordEnd.Col+1
				if i < action.Count-1 {
					if nextWord, ok := FindNextWordAcrossLines(lines, wordEnd.Row, wordEnd.Col+1, true); ok {
						row, col = nextWord.Row, nextWord.Col
					} else {
						break
					}
				}
			} else {
				break
			}
		}
		if endRow < len(lines) {
			lineLen := tbCpLen(lines[endRow])
			if endCol > lineLen {
				endCol = lineLen
			}
		}
		if endRow != cursorRow || endCol != cursorCol {
			yanked := vimExtractRange(lines, cursorRow, cursorCol, endRow, endCol)
			nextState := DetachExpandedPaste(PushUndo(state))
			newState := ReplaceRangeInternal(nextState, cursorRow, cursorCol, endRow, endCol, "")
			if action.Type == "vim_delete_word_end" {
				out := clampNormalCursor(newState)
				out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
				return out
			}
			return newState
		}
		return state

	case "vim_delete_big_word_end", "vim_change_big_word_end":
		row, col := cursorRow, cursorCol
		endRow, endCol := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if wordEnd, ok := FindNextBigWordAcrossLines(lines, row, col, false); ok {
				endRow, endCol = wordEnd.Row, wordEnd.Col+1
				if i < action.Count-1 {
					if nextWord, ok := FindNextBigWordAcrossLines(lines, wordEnd.Row, wordEnd.Col+1, true); ok {
						row, col = nextWord.Row, nextWord.Col
					} else {
						break
					}
				}
			} else {
				break
			}
		}
		if endRow < len(lines) {
			lineLen := tbCpLen(lines[endRow])
			if endCol > lineLen {
				endCol = lineLen
			}
		}
		if endRow != cursorRow || endCol != cursorCol {
			yanked := vimExtractRange(lines, cursorRow, cursorCol, endRow, endCol)
			nextState := PushUndo(state)
			newState := ReplaceRangeInternal(nextState, cursorRow, cursorCol, endRow, endCol, "")
			if action.Type == "vim_delete_big_word_end" {
				out := clampNormalCursor(newState)
				out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
				return out
			}
			return newState
		}
		return state

	case "vim_delete_line":
		if len(lines) == 0 {
			return state
		}
		linesToDelete := action.Count
		if linesToDelete > len(lines)-cursorRow {
			linesToDelete = len(lines) - cursorRow
		}
		yanked := strings.Join(lines[cursorRow:cursorRow+linesToDelete], "\n")
		if len(lines) == 1 || linesToDelete >= len(lines) {
			nextState := DetachExpandedPaste(PushUndo(state))
			out := nextState
			out.Lines = []string{""}
			out.CursorRow = 0
			out.CursorCol = 0
			out.PreferredCol = nil
			out.YankRegister = &YankRegister{Text: yanked, Linewise: true}
			return out
		}
		nextState := DetachExpandedPaste(PushUndo(state))
		newLines := spliceLines(nextState.Lines, cursorRow, linesToDelete)
		newCursorRow := cursorRow
		if newCursorRow > len(newLines)-1 {
			newCursorRow = len(newLines) - 1
		}
		out := nextState
		out.Lines = newLines
		out.CursorRow = newCursorRow
		out.CursorCol = 0
		out.PreferredCol = nil
		out.YankRegister = &YankRegister{Text: yanked, Linewise: true}
		return out

	case "vim_change_line":
		if len(lines) == 0 {
			return state
		}
		linesToChange := action.Count
		if linesToChange > len(lines)-cursorRow {
			linesToChange = len(lines) - cursorRow
		}
		nextState := DetachExpandedPaste(PushUndo(state))
		lineRange := GetLineRangeOffsets(cursorRow, linesToChange, nextState.Lines)
		pos := GetPositionFromOffsets(lineRange.StartOffset, lineRange.EndOffset, nextState.Lines)
		return ReplaceRangeInternal(nextState, pos.StartRow, pos.StartCol, pos.EndRow, pos.EndCol, "")

	case "vim_delete_to_end_of_line", "vim_change_to_end_of_line":
		count := action.Count
		if count < 1 {
			count = 1
		}
		currentLine := state.currentLine(cursorRow)
		isDelete := action.Type == "vim_delete_to_end_of_line"
		if count == 1 {
			if cursorCol < tbCpLen(currentLine) {
				yanked := vimExtractRange(lines, cursorRow, cursorCol, cursorRow, tbCpLen(currentLine))
				nextState := DetachExpandedPaste(PushUndo(state))
				newState := ReplaceRangeInternal(nextState, cursorRow, cursorCol, cursorRow, tbCpLen(currentLine), "")
				if isDelete {
					out := clampNormalCursor(newState)
					out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
					return out
				}
				return newState
			}
			return state
		}
		linesToDelete := count - 1
		if linesToDelete > len(lines)-cursorRow-1 {
			linesToDelete = len(lines) - cursorRow - 1
		}
		endRow := cursorRow + linesToDelete
		if endRow == cursorRow {
			if cursorCol < tbCpLen(currentLine) {
				yanked := vimExtractRange(lines, cursorRow, cursorCol, cursorRow, tbCpLen(currentLine))
				nextState := DetachExpandedPaste(PushUndo(state))
				newState := ReplaceRangeInternal(nextState, cursorRow, cursorCol, cursorRow, tbCpLen(currentLine), "")
				if isDelete {
					out := clampNormalCursor(newState)
					out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
					return out
				}
				return newState
			}
			return state
		}
		endLine := state.currentLine(endRow)
		yanked := vimExtractRange(lines, cursorRow, cursorCol, endRow, tbCpLen(endLine))
		nextState := DetachExpandedPaste(PushUndo(state))
		newState := ReplaceRangeInternal(nextState, cursorRow, cursorCol, endRow, tbCpLen(endLine), "")
		if isDelete {
			out := clampNormalCursor(newState)
			out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
			return out
		}
		return newState

	case "vim_delete_to_start_of_line", "vim_change_to_start_of_line":
		if cursorCol > 0 {
			nextState := DetachExpandedPaste(PushUndo(state))
			return ReplaceRangeInternal(nextState, cursorRow, 0, cursorRow, cursorCol, "")
		}
		return state

	case "vim_delete_to_first_nonwhitespace", "vim_change_to_first_nonwhitespace":
		currentLine := state.currentLine(cursorRow)
		lineCodePoints := tbToRunes(currentLine)
		firstNonWs := vimFirstNonWhitespace(currentLine)
		if firstNonWs >= len(lineCodePoints) {
			firstNonWs = 0
		}
		if cursorCol != firstNonWs {
			startCol := cursorCol
			endCol := firstNonWs
			if startCol > endCol {
				startCol, endCol = endCol, startCol
			}
			nextState := DetachExpandedPaste(PushUndo(state))
			return ReplaceRangeInternal(nextState, cursorRow, startCol, cursorRow, endCol, "")
		}
		return state

	case "vim_delete_to_first_line", "vim_delete_to_last_line":
		totalLines := len(lines)
		targetRow := 0
		if action.Type == "vim_delete_to_last_line" {
			targetRow = totalLines - 1
		}
		if action.Count > 0 {
			targetRow = action.Count - 1
			if targetRow > totalLines-1 {
				targetRow = totalLines - 1
			}
		}
		startRow := cursorRow
		endRow := targetRow
		if startRow > endRow {
			startRow, endRow = endRow, startRow
		}
		linesToDelete := endRow - startRow + 1
		if linesToDelete >= totalLines {
			nextState := DetachExpandedPaste(PushUndo(state))
			out := nextState
			out.Lines = []string{""}
			out.CursorRow = 0
			out.CursorCol = 0
			out.PreferredCol = nil
			return out
		}
		nextState := DetachExpandedPaste(PushUndo(state))
		newLines := spliceLines(nextState.Lines, startRow, linesToDelete)
		newCursorRow := startRow
		if newCursorRow > len(newLines)-1 {
			newCursorRow = len(newLines) - 1
		}
		out := nextState
		out.Lines = newLines
		out.CursorRow = newCursorRow
		out.CursorCol = 0
		out.PreferredCol = nil
		return out

	case "vim_change_movement":
		totalLines := len(lines)
		switch action.Movement {
		case "h":
			startCol := cursorCol - action.Count
			if startCol < 0 {
				startCol = 0
			}
			return ReplaceRangeInternal(DetachExpandedPaste(PushUndo(state)), cursorRow, startCol, cursorRow, cursorCol, "")
		case "j":
			linesToChange := action.Count + 1
			if linesToChange > totalLines-cursorRow {
				linesToChange = totalLines - cursorRow
			}
			if linesToChange > 0 {
				if linesToChange >= totalLines {
					nextState := DetachExpandedPaste(PushUndo(state))
					out := nextState
					out.Lines = []string{""}
					out.CursorRow = 0
					out.CursorCol = 0
					out.PreferredCol = nil
					return out
				}
				nextState := DetachExpandedPaste(PushUndo(state))
				newLines := spliceLines(nextState.Lines, cursorRow, linesToChange)
				newCursorRow := cursorRow
				if newCursorRow > len(newLines)-1 {
					newCursorRow = len(newLines) - 1
				}
				out := nextState
				out.Lines = newLines
				out.CursorRow = newCursorRow
				out.CursorCol = 0
				out.PreferredCol = nil
				return out
			}
			return state
		case "k":
			startRow := cursorRow - action.Count
			if startRow < 0 {
				startRow = 0
			}
			linesToChange := cursorRow - startRow + 1
			if linesToChange > 0 {
				if linesToChange >= totalLines {
					nextState := DetachExpandedPaste(PushUndo(state))
					out := nextState
					out.Lines = []string{""}
					out.CursorRow = 0
					out.CursorCol = 0
					out.PreferredCol = nil
					return out
				}
				nextState := DetachExpandedPaste(PushUndo(state))
				newLines := spliceLines(nextState.Lines, startRow, linesToChange)
				newCursorRow := startRow
				if newCursorRow > len(newLines)-1 {
					newCursorRow = len(newLines) - 1
				}
				out := nextState
				out.Lines = newLines
				out.CursorRow = newCursorRow
				out.CursorCol = 0
				out.PreferredCol = nil
				return out
			}
			return state
		case "l":
			endCol := cursorCol + action.Count
			lineLen := state.currentLineLen(cursorRow)
			if endCol > lineLen {
				endCol = lineLen
			}
			return ReplaceRangeInternal(DetachExpandedPaste(PushUndo(state)), cursorRow, cursorCol, cursorRow, endCol, "")
		}
		return state

	case "vim_move_left":
		newRow, newCol := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if newCol > 0 {
				newCol--
			} else if newRow > 0 {
				newRow--
				prevLen := tbCpLen(state.currentLine(newRow))
				if prevLen == 0 {
					newCol = 0
				} else {
					newCol = prevLen - 1
				}
			}
		}
		state.CursorRow = newRow
		state.CursorCol = newCol
		state.PreferredCol = nil
		return state

	case "vim_move_right":
		newRow, newCol := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			currentLine := ""
			if newRow < len(lines) {
				currentLine = lines[newRow]
			}
			lineLength := tbCpLen(currentLine)
			if lineLength == 0 {
				if newRow < len(lines)-1 {
					newRow++
					newCol = 0
				}
			} else if newCol < lineLength-1 {
				newCol++
				points := tbToRunes(currentLine)
				for newCol < len(points) && tbIsCombiningMark(points[newCol]) && newCol < lineLength-1 {
					newCol++
				}
			} else if newRow < len(lines)-1 {
				newRow++
				newCol = 0
			}
		}
		state.CursorRow = newRow
		state.CursorCol = newCol
		state.PreferredCol = nil
		return state

	case "vim_move_up":
		newRow := cursorRow - action.Count
		if newRow < 0 {
			newRow = 0
		}
		targetLen := tbCpLen(state.currentLine(newRow))
		newCol := cursorCol
		if targetLen > 0 && newCol > targetLen-1 {
			newCol = targetLen - 1
		} else if targetLen == 0 {
			newCol = 0
		}
		state.CursorRow = newRow
		state.CursorCol = newCol
		state.PreferredCol = nil
		return state

	case "vim_move_down":
		newRow := cursorRow + action.Count
		if newRow > len(lines)-1 {
			newRow = len(lines) - 1
		}
		targetLen := tbCpLen(state.currentLine(newRow))
		newCol := cursorCol
		if targetLen > 0 && newCol > targetLen-1 {
			newCol = targetLen - 1
		} else if targetLen == 0 {
			newCol = 0
		}
		state.CursorRow = newRow
		state.CursorCol = newCol
		state.PreferredCol = nil
		return state

	case "vim_move_word_forward":
		row, col := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if nextWord, ok := FindNextWordAcrossLines(lines, row, col, true); ok {
				row, col = nextWord.Row, nextWord.Col
			} else {
				break
			}
		}
		state.CursorRow = row
		state.CursorCol = col
		state.PreferredCol = nil
		return state

	case "vim_move_big_word_forward":
		row, col := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if nextWord, ok := FindNextBigWordAcrossLines(lines, row, col, true); ok {
				row, col = nextWord.Row, nextWord.Col
			} else {
				break
			}
		}
		state.CursorRow = row
		state.CursorCol = col
		state.PreferredCol = nil
		return state

	case "vim_move_word_backward":
		row, col := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if prev, ok := FindPrevWordAcrossLines(lines, row, col); ok {
				row, col = prev.Row, prev.Col
			} else {
				break
			}
		}
		state.CursorRow = row
		state.CursorCol = col
		state.PreferredCol = nil
		return state

	case "vim_move_big_word_backward":
		row, col := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if prev, ok := FindPrevBigWordAcrossLines(lines, row, col); ok {
				row, col = prev.Row, prev.Col
			} else {
				break
			}
		}
		state.CursorRow = row
		state.CursorCol = col
		state.PreferredCol = nil
		return state

	case "vim_move_word_end":
		row, col := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if wordEnd, ok := FindNextWordAcrossLines(lines, row, col, false); ok {
				row, col = wordEnd.Row, wordEnd.Col
			} else {
				break
			}
		}
		state.CursorRow = row
		state.CursorCol = col
		state.PreferredCol = nil
		return state

	case "vim_move_big_word_end":
		row, col := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if wordEnd, ok := FindNextBigWordAcrossLines(lines, row, col, false); ok {
				row, col = wordEnd.Row, wordEnd.Col
			} else {
				break
			}
		}
		state.CursorRow = row
		state.CursorCol = col
		state.PreferredCol = nil
		return state

	case "vim_delete_char":
		currentLine := state.currentLine(cursorRow)
		lineLength := tbCpLen(currentLine)
		if cursorCol < lineLength {
			deleteCount := action.Count
			if deleteCount > lineLength-cursorCol {
				deleteCount = lineLength - cursorCol
			}
			points := tbToRunes(currentLine)
			deleted := string(points[cursorCol : cursorCol+deleteCount])
			nextState := DetachExpandedPaste(PushUndo(state))
			newState := ReplaceRangeInternal(nextState, cursorRow, cursorCol, cursorRow, cursorCol+deleteCount, "")
			out := clampNormalCursor(newState)
			out.YankRegister = &YankRegister{Text: deleted, Linewise: false}
			return out
		}
		return state

	case "vim_insert_at_cursor":
		return state

	case "vim_append_at_cursor":
		currentLine := state.currentLine(cursorRow)
		newCol := cursorCol
		if cursorCol < tbCpLen(currentLine) {
			newCol++
		}
		state.CursorCol = newCol
		state.PreferredCol = nil
		return state

	case "vim_open_line_below":
		nextState := DetachExpandedPaste(PushUndo(state))
		endOfLine := tbCpLen(state.currentLine(cursorRow))
		return ReplaceRangeInternal(nextState, cursorRow, endOfLine, cursorRow, endOfLine, "\n")

	case "vim_open_line_above":
		nextState := DetachExpandedPaste(PushUndo(state))
		result := ReplaceRangeInternal(nextState, cursorRow, 0, cursorRow, 0, "\n")
		result.CursorRow = cursorRow
		result.CursorCol = 0
		return result

	case "vim_append_at_line_end":
		state.CursorCol = tbCpLen(state.currentLine(cursorRow))
		state.PreferredCol = nil
		return state

	case "vim_insert_at_line_start":
		state.CursorCol = vimFirstNonWhitespace(state.currentLine(cursorRow))
		state.PreferredCol = nil
		return state

	case "vim_move_to_line_start":
		state.CursorCol = 0
		state.PreferredCol = nil
		return state

	case "vim_move_to_line_end":
		lineLength := tbCpLen(state.currentLine(cursorRow))
		if lineLength > 0 {
			state.CursorCol = lineLength - 1
		} else {
			state.CursorCol = 0
		}
		state.PreferredCol = nil
		return state

	case "vim_move_to_first_nonwhitespace":
		currentLine := state.currentLine(cursorRow)
		points := tbToRunes(currentLine)
		col := vimFirstNonWhitespace(currentLine)
		if col >= len(points) {
			col = 0
		}
		state.CursorCol = col
		state.PreferredCol = nil
		return state

	case "vim_move_to_first_line":
		state.CursorRow = 0
		state.CursorCol = 0
		state.PreferredCol = nil
		return state

	case "vim_move_to_last_line":
		state.CursorRow = len(lines) - 1
		state.CursorCol = 0
		state.PreferredCol = nil
		return state

	case "vim_move_to_line":
		targetRow := action.LineNumber - 1
		if targetRow < 0 {
			targetRow = 0
		}
		if targetRow > len(lines)-1 {
			targetRow = len(lines) - 1
		}
		state.CursorRow = targetRow
		state.CursorCol = 0
		state.PreferredCol = nil
		return state

	case "vim_escape_insert_mode":
		if cursorCol > 0 {
			state.CursorCol = cursorCol - 1
		} else {
			state.CursorCol = 0
		}
		state.PreferredCol = nil
		return state

	case "vim_delete_char_before":
		if cursorCol > 0 {
			deleteStart := cursorCol - action.Count
			if deleteStart < 0 {
				deleteStart = 0
			}
			points := tbToRunes(state.currentLine(cursorRow))
			deleted := string(points[deleteStart:cursorCol])
			nextState := DetachExpandedPaste(PushUndo(state))
			newState := ReplaceRangeInternal(nextState, cursorRow, deleteStart, cursorRow, cursorCol, "")
			newState.YankRegister = &YankRegister{Text: deleted, Linewise: false}
			return newState
		}
		return state

	case "vim_toggle_case":
		currentLine := state.currentLine(cursorRow)
		lineLen := tbCpLen(currentLine)
		if cursorCol >= lineLen {
			return state
		}
		end := cursorCol + action.Count
		if end > lineLen {
			end = lineLen
		}
		points := tbToRunes(currentLine)
		for i := cursorCol; i < end; i++ {
			ch := string(points[i])
			upper := strings.ToUpper(ch)
			lower := strings.ToLower(ch)
			if ch == upper {
				next := []rune(lower)
				if len(next) > 0 {
					points[i] = next[0]
				}
			} else {
				next := []rune(upper)
				if len(next) > 0 {
					points[i] = next[0]
				}
			}
		}
		nextState := DetachExpandedPaste(PushUndo(state))
		newLines := append([]string(nil), nextState.Lines...)
		newLines[cursorRow] = string(points)
		newCol := end
		if lineLen > 0 && newCol > lineLen-1 {
			newCol = lineLen - 1
		}
		out := nextState
		out.Lines = newLines
		out.CursorCol = newCol
		out.PreferredCol = nil
		return out

	case "vim_replace_char":
		currentLine := state.currentLine(cursorRow)
		lineLen := tbCpLen(currentLine)
		if cursorCol >= lineLen {
			return state
		}
		replaceCount := action.Count
		if replaceCount > lineLen-cursorCol {
			replaceCount = lineLen - cursorCol
		}
		replacement := strings.Repeat(action.Char, replaceCount)
		nextState := DetachExpandedPaste(PushUndo(state))
		result := ReplaceRangeInternal(nextState, cursorRow, cursorCol, cursorRow, cursorCol+replaceCount, replacement)
		result.CursorCol = cursorCol + replaceCount - 1
		result.PreferredCol = nil
		return result

	case "vim_delete_to_char_forward", "vim_find_char_forward":
		points := tbToRunes(state.currentLine(cursorRow))
		char := rune(0)
		if action.Char != "" {
			char = []rune(action.Char)[0]
		}
		found := vimFindCharInLine(points, char, action.Count, cursorCol+1, 1)
		if found == -1 {
			return state
		}
		if action.Type == "vim_find_char_forward" {
			newCol := found
			if action.Till {
				newCol = found - 1
				if newCol < cursorCol {
					newCol = cursorCol
				}
			}
			state.CursorCol = newCol
			state.PreferredCol = nil
			return state
		}
		endCol := found + 1
		if action.Till {
			endCol = found
		}
		yanked := string(points[cursorCol:endCol])
		nextState := DetachExpandedPaste(PushUndo(state))
		out := clampNormalCursor(ReplaceRangeInternal(nextState, cursorRow, cursorCol, cursorRow, endCol, ""))
		out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
		return out

	case "vim_delete_to_char_backward", "vim_find_char_backward":
		points := tbToRunes(state.currentLine(cursorRow))
		char := rune(0)
		if action.Char != "" {
			char = []rune(action.Char)[0]
		}
		found := vimFindCharInLine(points, char, action.Count, cursorCol-1, -1)
		if found == -1 {
			return state
		}
		if action.Type == "vim_find_char_backward" {
			newCol := found
			if action.Till {
				newCol = found + 1
				if newCol > cursorCol {
					newCol = cursorCol
				}
			}
			state.CursorCol = newCol
			state.PreferredCol = nil
			return state
		}
		startCol := found
		if action.Till {
			startCol = found + 1
		}
		endCol := cursorCol + 1
		if startCol >= endCol {
			return state
		}
		yanked := string(points[startCol:endCol])
		nextState := DetachExpandedPaste(PushUndo(state))
		result := ReplaceRangeInternal(nextState, cursorRow, startCol, cursorRow, endCol, "")
		result.CursorCol = startCol
		result.PreferredCol = nil
		out := clampNormalCursor(result)
		out.YankRegister = &YankRegister{Text: yanked, Linewise: false}
		return out

	case "vim_yank_line":
		linesToYank := action.Count
		if linesToYank > len(lines)-cursorRow {
			linesToYank = len(lines) - cursorRow
		}
		text := strings.Join(lines[cursorRow:cursorRow+linesToYank], "\n")
		state.YankRegister = &YankRegister{Text: text, Linewise: true}
		return state

	case "vim_yank_word_forward", "vim_yank_big_word_forward":
		endRow, endCol := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			if action.Type == "vim_yank_word_forward" {
				if nextWord, ok := FindNextWordAcrossLines(lines, endRow, endCol, true); ok {
					endRow, endCol = nextWord.Row, nextWord.Col
				} else {
					currentLine := ""
					if endRow < len(lines) {
						currentLine = lines[endRow]
					}
					if wordEnd, ok := FindWordEndInLine(currentLine, endCol); ok {
						endCol = wordEnd + 1
					}
					break
				}
			} else {
				if nextWord, ok := FindNextBigWordAcrossLines(lines, endRow, endCol, true); ok {
					endRow, endCol = nextWord.Row, nextWord.Col
				} else {
					currentLine := ""
					if endRow < len(lines) {
						currentLine = lines[endRow]
					}
					if wordEnd, ok := FindBigWordEndInLine(currentLine, endCol); ok {
						endCol = wordEnd + 1
					}
					break
				}
			}
		}
		if endRow != cursorRow || endCol != cursorCol {
			yanked := vimExtractRange(lines, cursorRow, cursorCol, endRow, endCol)
			state.YankRegister = &YankRegister{Text: yanked, Linewise: false}
		}
		return state

	case "vim_yank_word_end", "vim_yank_big_word_end":
		row, col := cursorRow, cursorCol
		endRow, endCol := cursorRow, cursorCol
		for i := 0; i < action.Count; i++ {
			var wordEnd Position
			var ok bool
			if action.Type == "vim_yank_word_end" {
				wordEnd, ok = FindNextWordAcrossLines(lines, row, col, false)
			} else {
				wordEnd, ok = FindNextBigWordAcrossLines(lines, row, col, false)
			}
			if ok {
				endRow, endCol = wordEnd.Row, wordEnd.Col+1
				if i < action.Count-1 {
					var nextPos Position
					var nextOK bool
					if action.Type == "vim_yank_word_end" {
						nextPos, nextOK = FindNextWordAcrossLines(lines, wordEnd.Row, wordEnd.Col+1, true)
					} else {
						nextPos, nextOK = FindNextBigWordAcrossLines(lines, wordEnd.Row, wordEnd.Col+1, true)
					}
					if nextOK {
						row, col = nextPos.Row, nextPos.Col
					} else {
						break
					}
				}
			} else {
				break
			}
		}
		if endRow < len(lines) {
			lineLen := tbCpLen(lines[endRow])
			if endCol > lineLen {
				endCol = lineLen
			}
		}
		if endRow != cursorRow || endCol != cursorCol {
			yanked := vimExtractRange(lines, cursorRow, cursorCol, endRow, endCol)
			state.YankRegister = &YankRegister{Text: yanked, Linewise: false}
		}
		return state

	case "vim_yank_to_end_of_line":
		currentLine := state.currentLine(cursorRow)
		if cursorCol < tbCpLen(currentLine) {
			yanked := string(tbToRunes(currentLine)[cursorCol:])
			state.YankRegister = &YankRegister{Text: yanked, Linewise: false}
		}
		return state

	case "vim_paste_after", "vim_paste_before":
		reg := state.YankRegister
		if reg == nil {
			return state
		}
		nextState := DetachExpandedPaste(PushUndo(state))
		count := action.Count
		if count < 1 {
			count = 1
		}
		if reg.Linewise {
			repeated := strings.Repeat(reg.Text+"\n", count)
			repeated = strings.TrimSuffix(repeated, "\n")
			pasteLines := strings.Split(repeated, "\n")
			newLines := append([]string(nil), nextState.Lines...)
			insertAt := cursorRow + 1
			if action.Type == "vim_paste_before" {
				insertAt = cursorRow
			}
			newLines = spliceLines(newLines, insertAt, 0, pasteLines...)
			out := nextState
			out.Lines = newLines
			if action.Type == "vim_paste_after" {
				out.CursorRow = cursorRow + 1
			} else {
				out.CursorRow = cursorRow
			}
			out.CursorCol = 0
			out.PreferredCol = nil
			return out
		}
		pasteText := strings.Repeat(reg.Text, count)
		var newState TextBufferState
		if action.Type == "vim_paste_after" {
			currentLine := nextState.currentLine(cursorRow)
			lineLen := tbCpLen(currentLine)
			insertCol := cursorCol + 1
			if insertCol > lineLen {
				insertCol = lineLen
			}
			newState = ReplaceRangeInternal(nextState, cursorRow, insertCol, cursorRow, insertCol, pasteText)
		} else {
			newState = ReplaceRangeInternal(nextState, cursorRow, cursorCol, cursorRow, cursorCol, pasteText)
		}
		pasteLength := len([]rune(pasteText))
		if newState.CursorCol > 0 && pasteLength > 0 {
			newState.CursorCol--
		}
		newState.PreferredCol = nil
		return clampNormalCursor(newState)

	case "vim_join_lines":
		joins := action.Count
		if joins < 1 {
			joins = 1
		}
		if joins > len(lines)-cursorRow-1 {
			joins = len(lines) - cursorRow - 1
		}
		if joins <= 0 {
			return state
		}
		nextState := DetachExpandedPaste(PushUndo(state))
		newLines := append([]string(nil), nextState.Lines...)
		joinCol := tbCpLen(newLines[cursorRow])
		for i := 0; i < joins; i++ {
			current := ""
			if cursorRow < len(newLines) {
				current = newLines[cursorRow]
			}
			following := ""
			if cursorRow+1 < len(newLines) {
				following = strings.TrimLeft(newLines[cursorRow+1], " \t")
			}
			separator := ""
			if current != "" && following != "" {
				separator = " "
			}
			newLines[cursorRow] = current + separator + following
			newLines = spliceLines(newLines, cursorRow+1, 1)
		}
		joinedLine := newLines[cursorRow]
		maxCol := tbCpLen(joinedLine) - 1
		if maxCol < 0 {
			maxCol = 0
		}
		cursorColOut := joinCol
		if cursorColOut > maxCol {
			cursorColOut = maxCol
		}
		out := nextState
		out.Lines = newLines
		out.CursorRow = cursorRow
		out.CursorCol = cursorColOut
		out.PreferredCol = nil
		return out

	case "vim_indent_lines", "vim_dedent_lines":
		indent := action.Type == "vim_indent_lines"
		linesToShift := action.Count
		if linesToShift < 1 {
			linesToShift = 1
		}
		if linesToShift > len(lines)-cursorRow {
			linesToShift = len(lines) - cursorRow
		}
		if linesToShift <= 0 {
			return state
		}
		nextState := DetachExpandedPaste(PushUndo(state))
		newLines := append([]string(nil), nextState.Lines...)
		cursorDelta := 0
		for i := cursorRow; i < cursorRow+linesToShift; i++ {
			line := ""
			if i < len(newLines) {
				line = newLines[i]
			}
			removed := 0
			if !indent {
				removed = vimLeadingIndentWidth(line)
			}
			if indent {
				if line != "" {
					newLines[i] = strings.Repeat(" ", VIM_SHIFT_WIDTH) + line
				}
			} else if removed > 0 {
				newLines[i] = string(tbToRunes(line)[removed:])
			}
			if i == cursorRow {
				if indent {
					if line == "" {
						cursorDelta = 0
					} else {
						cursorDelta = VIM_SHIFT_WIDTH
					}
				} else {
					cursorDelta = -removed
				}
			}
		}
		targetLine := ""
		if cursorRow < len(newLines) {
			targetLine = newLines[cursorRow]
		}
		maxCol := tbCpLen(targetLine) - 1
		if maxCol < 0 {
			maxCol = 0
		}
		newCol := cursorCol + cursorDelta
		if newCol < 0 {
			newCol = 0
		}
		if newCol > maxCol {
			newCol = maxCol
		}
		out := nextState
		out.Lines = newLines
		out.CursorRow = cursorRow
		out.CursorCol = newCol
		out.PreferredCol = nil
		return out
	}

	return state
}
