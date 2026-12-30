// 文件用途：next-edit 的差异辅助：计算最终光标位置、判断 FIM 插入、按变更区给 diff 分组。
// 来源：core/nextEdit/diff/diff.ts
package diff

import (
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/diff"
)

// GetOffsetPositionAtLastNewLine 根据 myers 差异结果，得到可编辑区内最后一个 new 行末尾的位置；
// 没有任何变更时回退到光标所在行的原始位置。
func GetOffsetPositionAtLastNewLine(
	diffLines []core.DiffLine,
	lineContentAtCursorPos string,
	lineOffsetAtCursorPos int,
) core.Position {
	lastNewLineContent := ""
	lineOffset := -1
	currentResultLine := 0
	hasChanges := false

	for _, curr := range diffLines {
		if curr.Type == "new" || curr.Type == "same" {
			if curr.Type == "new" {
				lastNewLineContent = curr.Line
				lineOffset = currentResultLine
				hasChanges = true
			}
			currentResultLine++
		}
	}

	if !hasChanges {
		lineOffset = lineOffsetAtCursorPos
		lastNewLineContent = lineContentAtCursorPos
	}
	return core.Position{
		Line:      lineOffset,
		Character: utf8.RuneCountInString(lastNewLineContent),
	}
}

// GutterAnnotationsOffset 是 getRenderableDiffWithGutterAnnotations 的返回结构。
type GutterAnnotationsOffset struct {
	Offset core.Position `json:"offset"`
}

// GetRenderableDiffWithGutterAnnotations 与 GetOffsetPositionAtLastNewLine 逻辑相同，但返回结构包一层 offset。
func GetRenderableDiffWithGutterAnnotations(
	diffLines []core.DiffLine,
	lineContentAtCursorPos string,
	lineOffsetAtCursorPos int,
) GutterAnnotationsOffset {
	return GutterAnnotationsOffset{
		Offset: GetOffsetPositionAtLastNewLine(diffLines, lineContentAtCursorPos, lineOffsetAtCursorPos),
	}
}

// FimCheckResult 是 CheckFim 的结果；FimText 为 nil 表示不是 FIM。
type FimCheckResult struct {
	IsFim   bool
	FimText *string
}

// CheckFim 判断新内容相对旧编辑器内容是否只是光标处的纯插入（FIM）。
func CheckFim(
	oldEditRange string,
	newEditRange string,
	cursorPosition core.Position,
) FimCheckResult {
	oldRunes := []rune(oldEditRange)
	newRunes := []rune(newEditRange)

	// 找公共前缀。
	prefixLength := 0
	for prefixLength < len(oldRunes) && prefixLength < len(newRunes) &&
		oldRunes[prefixLength] == newRunes[prefixLength] {
		prefixLength++
	}

	// 找公共后缀。
	oldSuffixPos := len(oldRunes) - 1
	newSuffixPos := len(newRunes) - 1
	for oldSuffixPos >= prefixLength && newSuffixPos >= prefixLength &&
		oldRunes[oldSuffixPos] == newRunes[newSuffixPos] {
		oldSuffixPos--
		newSuffixPos--
	}

	suffixStartInOld := oldSuffixPos + 1
	suffixStartInNew := newSuffixPos + 1

	// 把光标位置换算成旧文本内的偏移量。
	oldEditLines := strings.Split(oldEditRange, "\n")
	cursorOffset := 0
	for i := 0; i < cursorPosition.Line && i < len(oldEditLines); i++ {
		cursorOffset += utf8.RuneCountInString(oldEditLines[i]) + 1
	}
	cursorOffset += cursorPosition.Character

	cursorBetweenPrefixAndSuffix := prefixLength <= cursorOffset && cursorOffset <= suffixStartInOld
	noTextDeleted := suffixStartInOld-prefixLength <= 0
	isFim := cursorBetweenPrefixAndSuffix && noTextDeleted

	if isFim {
		fimText := string(newRunes[prefixLength:suffixStartInNew])
		return FimCheckResult{IsFim: true, FimText: &fimText}
	}
	return FimCheckResult{IsFim: false, FimText: nil}
}

// CalculateFinalCursorPosition 根据可编辑区的新内容与差异确定最终光标位置。
func CalculateFinalCursorPosition(
	currCursorPos core.Position,
	editableRegionStartLine int,
	oldEditRangeSlice string,
	newEditRangeSlice string,
) core.Position {
	if newEditRangeSlice == "" {
		return currCursorPos
	}
	lineOffsetAtCursorPos := currCursorPos.Line - editableRegionStartLine

	newLines := strings.Split(newEditRangeSlice, "\n")
	lineContentAtCursorPos := ""
	if lineOffsetAtCursorPos >= 0 && lineOffsetAtCursorPos < len(newLines) {
		lineContentAtCursorPos = newLines[lineOffsetAtCursorPos]
	}

	diffLines := diff.MyersDiff(oldEditRangeSlice, newEditRangeSlice)
	offset := GetOffsetPositionAtLastNewLine(diffLines, lineContentAtCursorPos, lineOffsetAtCursorPos)

	return core.Position{
		Line:      editableRegionStartLine + offset.Line,
		Character: offset.Character,
	}
}

// ApplyCompletionToFile 用补全文本替换从 startLineNumber 开始的若干行。
func ApplyCompletionToFile(
	fileContent string,
	completion string,
	startLineNumber int,
	linesToReplace *int,
) string {
	lines := strings.Split(fileContent, "\n")
	completionLines := strings.Split(completion, "\n")

	numLinesToReplace := len(completionLines)
	if linesToReplace != nil {
		numLinesToReplace = *linesToReplace
	}

	start := startLineNumber
	if start > len(lines) {
		start = len(lines)
	}
	if start < 0 {
		start = 0
	}
	end := start + numLinesToReplace
	if end > len(lines) {
		end = len(lines)
	}

	newLines := make([]string, 0, start+len(completionLines)+(len(lines)-end))
	newLines = append(newLines, lines[:start]...)
	newLines = append(newLines, completionLines...)
	newLines = append(newLines, lines[end:]...)
	return strings.Join(newLines, "\n")
}

// DiffGroup 是一组连续的变更行及其在旧内容里的行号区间。
type DiffGroup struct {
	StartLine int             `json:"startLine"`
	EndLine   int             `json:"endLine"`
	Lines     []core.DiffLine `json:"lines"`
	Type      string          `json:"type,omitempty"`
}

// GroupDiffLines 把差异行按连续变更区分组；maxGroupSize 为 nil 时不限制组大小。
func GroupDiffLines(
	diffLines []core.DiffLine,
	offset int,
	maxGroupSize *int,
) []DiffGroup {
	groups := make([]DiffGroup, 0)
	changedAreas := findChangedAreas(diffLines)

	for _, area := range changedAreas {
		if maxGroupSize == nil {
			groups = append(groups, processFlexibleSizeGroup(diffLines, area.start, area.end, offset))
		} else {
			groups = append(groups, processLimitedSizeGroup(diffLines, area.start, area.end, *maxGroupSize, offset))
		}
	}
	return groups
}

type changedArea struct {
	start int
	end   int
}

// findChangedAreas 找出所有 type != "same" 的连续区间。
func findChangedAreas(diffLines []core.DiffLine) []changedArea {
	areas := make([]changedArea, 0)
	changedAreaStart := -1

	for i := 0; i < len(diffLines); i++ {
		if diffLines[i].Type != "same" && changedAreaStart == -1 {
			changedAreaStart = i
		} else if diffLines[i].Type == "same" && changedAreaStart != -1 {
			areas = append(areas, changedArea{start: changedAreaStart, end: i - 1})
			changedAreaStart = -1
		}
	}
	if changedAreaStart != -1 {
		areas = append(areas, changedArea{start: changedAreaStart, end: len(diffLines) - 1})
	}
	return areas
}

// countOldContentLines 统计 [startIdx, endIdx] 中非 "new" 的行数。
func countOldContentLines(diffLines []core.DiffLine, startIdx, endIdx int) int {
	count := 0
	if startIdx < 0 {
		startIdx = 0
	}
	for i := startIdx; i <= endIdx && i < len(diffLines); i++ {
		if diffLines[i].Type != "new" {
			count++
		}
	}
	return count
}

// processLimitedSizeGroup 处理受 maxGroupSize 限制的变更区。
func processLimitedSizeGroup(
	diffLines []core.DiffLine,
	start, end, maxGroupSize, offset int,
) DiffGroup {
	oldContentLineStart := countOldContentLines(diffLines, 0, start-1)

	remainingGroupSize := maxGroupSize
	currentLine := start
	lines := make([]core.DiffLine, 0)
	for currentLine <= end && remainingGroupSize > 0 {
		if len(lines) == 0 || lines[len(lines)-1].Line != diffLines[currentLine].Line {
			lines = append(lines, diffLines[currentLine])
		}
		switch diffLines[currentLine].Type {
		case "old":
			currentLine++
		case "same":
			remainingGroupSize--
			currentLine++
		case "new":
			remainingGroupSize--
			currentLine++
		default:
			currentLine++
		}
	}
	currentLine--

	oldContentLineEnd := oldContentLineStart + countOldContentLines(diffLines, start, currentLine) - 1
	return DiffGroup{
		StartLine: oldContentLineStart + offset,
		EndLine:   oldContentLineEnd + offset,
		Lines:     lines,
	}
}

// processFlexibleSizeGroup 处理不限大小的变更区。
func processFlexibleSizeGroup(
	diffLines []core.DiffLine,
	start, end, offset int,
) DiffGroup {
	oldContentLineStart := countOldContentLines(diffLines, 0, start-1)
	oldContentLineEnd := oldContentLineStart + countOldContentLines(diffLines, start, end) - 1
	lines := make([]core.DiffLine, 0, end-start+1)
	if start >= 0 && end+1 <= len(diffLines) && start < end+1 {
		lines = append(lines, diffLines[start:end+1]...)
	}
	return DiffGroup{
		StartLine: oldContentLineStart + offset,
		EndLine:   oldContentLineEnd + offset,
		Lines:     lines,
	}
}
