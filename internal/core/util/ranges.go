// 文本范围工具：取子串、区间相交与并集、位置比较。
//
// 来源：core/util/ranges.ts
package util

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// GetRangeInString 按 0 起始的行/字符位置从 content 取出子串。
// 越界或倒置的范围返回空串，与 TS 的可选链语义一致。
func GetRangeInString(content string, rng core.Range) string {
	lines := strings.Split(content, "\n")
	if rng.Start.Line < 0 || rng.End.Line < 0 || rng.Start.Line >= len(lines) && rng.End.Line >= len(lines) {
		return ""
	}

	if rng.Start.Line == rng.End.Line {
		if rng.Start.Line >= len(lines) {
			return ""
		}
		line := []rune(lines[rng.Start.Line])
		start := clampIndex(rng.Start.Character, len(line))
		end := clampIndex(rng.End.Character, len(line))
		if start > end {
			return ""
		}
		return string(line[start:end])
	}
	if rng.Start.Line > rng.End.Line {
		return ""
	}

	firstLine := ""
	if rng.Start.Line < len(lines) {
		line := []rune(lines[rng.Start.Line])
		start := clampIndex(rng.Start.Character, len(line))
		firstLine = string(line[start:])
	}
	var middleLines []string
	if rng.Start.Line+1 < rng.End.Line {
		from := rng.Start.Line + 1
		to := rng.End.Line
		if from > len(lines) {
			from = len(lines)
		}
		if to > len(lines) {
			to = len(lines)
		}
		if from < to {
			middleLines = lines[from:to]
		}
	}
	lastLine := ""
	if rng.End.Line < len(lines) {
		line := []rune(lines[rng.End.Line])
		end := clampIndex(rng.End.Character, len(line))
		lastLine = string(line[:end])
	}

	pieces := make([]string, 0, len(middleLines)+2)
	pieces = append(pieces, firstLine)
	pieces = append(pieces, middleLines...)
	pieces = append(pieces, lastLine)
	return strings.Join(pieces, "\n")
}

// clampIndex 把字符下标夹到 [0, length]。
func clampIndex(index, length int) int {
	if index < 0 {
		return 0
	}
	if index > length {
		return length
	}
	return index
}

// Intersection 返回两个范围的交集；没有重叠时返回 nil。
func Intersection(a, b core.Range) *core.Range {
	startLine := maxInt(a.Start.Line, b.Start.Line)
	endLine := minInt(a.End.Line, b.End.Line)

	if startLine > endLine {
		return nil
	}

	if startLine == endLine {
		startCharacter := maxInt(a.Start.Character, b.Start.Character)
		endCharacter := minInt(a.End.Character, b.End.Character)
		if startCharacter > endCharacter {
			return nil
		}
		return &core.Range{
			Start: core.Position{Line: startLine, Character: startCharacter},
			End:   core.Position{Line: endLine, Character: endCharacter},
		}
	}

	startCharacter := b.Start.Character
	if startLine == a.Start.Line {
		startCharacter = a.Start.Character
	}
	endCharacter := b.End.Character
	if endLine == a.End.Line {
		endCharacter = a.End.Character
	}

	return &core.Range{
		Start: core.Position{Line: startLine, Character: startCharacter},
		End:   core.Position{Line: endLine, Character: endCharacter},
	}
}

// Union 返回两个范围的并集。
func Union(a, b core.Range) core.Range {
	var start core.Position
	switch {
	case a.Start.Line == b.Start.Line:
		start = core.Position{Line: a.Start.Line, Character: minInt(a.Start.Character, b.Start.Character)}
	case a.Start.Line < b.Start.Line:
		start = a.Start
	default:
		start = b.Start
	}

	var end core.Position
	switch {
	case a.End.Line == b.End.Line:
		end = core.Position{Line: a.End.Line, Character: maxInt(a.End.Character, b.End.Character)}
	case a.End.Line > b.End.Line:
		end = a.End
	default:
		end = b.End
	}

	return core.Range{Start: start, End: end}
}

// MaxPosition 返回较大的位置（先比行再比字符）。
func MaxPosition(a, b core.Position) core.Position {
	if a.Line > b.Line {
		return a
	}
	if a.Line < b.Line {
		return b
	}
	if a.Character > b.Character {
		return a
	}
	return b
}

// MinPosition 返回较小的位置（先比行再比字符）。
func MinPosition(a, b core.Position) core.Position {
	if a.Line < b.Line {
		return a
	}
	if a.Line > b.Line {
		return b
	}
	if a.Character < b.Character {
		return a
	}
	return b
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
