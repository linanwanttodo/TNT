// 流式差异辅助：行匹配（模糊 + 缩进修正）、行流拆分与数组行流。
//
// 来源：core/diff/util.ts
package diff

import (
	"fmt"
	"iter"
	"strings"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// LineStream 是字符串行流。TS 的 AsyncGenerator<string> 在 Go 里用 iter.Seq。
type LineStream = iter.Seq[string]

// MatchLineResult 是 MatchLine 的结果。
type MatchLineResult struct {
	// MatchIndex 为 -1 表示新行；否则是旧行数组里第一个匹配的下标。
	MatchIndex     int
	IsPerfectMatch bool
	NewLine        string
}

func trimEnd(s string) string {
	return strings.TrimRightFunc(s, unicode.IsSpace)
}

func trimStart(s string) string {
	return strings.TrimLeftFunc(s, unicode.IsSpace)
}

func linesMatchPerfectly(lineA, lineB string) bool {
	return lineA == lineB && lineA != ""
}

var endBrackets = []string{"}", "});", "})"}

// levenshteinDistance 计算两个字符串（按 rune）的编辑距离。
func levenshteinDistance(a, b string) int {
	ar := []rune(a)
	br := []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	prev := make([]int, len(br)+1)
	cur := make([]int, len(br)+1)
	for j := 0; j <= len(br); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		cur[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			del := prev[j] + 1
			ins := cur[j-1] + 1
			sub := prev[j-1] + cost
			best := del
			if ins < best {
				best = ins
			}
			if sub < best {
				best = sub
			}
			cur[j] = best
		}
		prev, cur = cur, prev
	}
	return prev[len(br)]
}

func linesMatch(lineA, lineB string, linesBetween int) bool {
	trimmedA := strings.TrimSpace(lineA)
	switch trimmedA {
	case "}", "*", "});", "})":
		return trimmedA == strings.TrimSpace(lineB)
	}
	d := levenshteinDistance(lineA, lineB)
	maxLen := len([]rune(lineA))
	if len([]rune(lineB)) > maxLen {
		maxLen = len([]rune(lineB))
	}
	if maxLen == 0 {
		return false
	}
	threshold := 0.48 - float64(linesBetween)*0.06
	if threshold < 0 {
		threshold = 0
	}
	return (float64(d)/float64(maxLen) <= threshold ||
		strings.TrimSpace(lineA) == strings.TrimSpace(lineB)) &&
		strings.TrimSpace(lineA) != ""
}

// MatchLine 在旧行数组里为新行找匹配，返回首个匹配的下标、是否完美匹配，
// 以及必要时修正了缩进的新行。
func MatchLine(newLine string, oldLines []string, permissiveAboutIndentation bool) MatchLineResult {
	// 空行只匹配紧随其后的旧空行
	if strings.TrimSpace(newLine) == "" && len(oldLines) > 0 && strings.TrimSpace(oldLines[0]) == "" {
		return MatchLineResult{
			MatchIndex:     0,
			IsPerfectMatch: true,
			NewLine:        strings.TrimSpace(newLine),
		}
	}

	isEndBracket := false
	for _, b := range endBrackets {
		if strings.TrimSpace(newLine) == b {
			isEndBracket = true
			break
		}
	}

	newLineTrimmed := trimEnd(newLine)
	for i := 0; i < len(oldLines); i++ {
		oldLineTrimmed := trimEnd(oldLines[i])

		// 结束括号离得太远时不匹配
		if i > 4 && isEndBracket {
			return MatchLineResult{MatchIndex: -1, IsPerfectMatch: false, NewLine: newLine}
		}

		if linesMatchPerfectly(newLineTrimmed, oldLineTrimmed) {
			return MatchLineResult{MatchIndex: i, IsPerfectMatch: true, NewLine: newLine}
		}
		if linesMatch(newLineTrimmed, oldLineTrimmed, i) {
			// 修正缩进只对足够长的行生效，避免匹配空白或短行
			if trimStart(newLineTrimmed) == trimStart(oldLineTrimmed) &&
				(permissiveAboutIndentation || len([]rune(strings.TrimSpace(newLine))) > 8) {
				return MatchLineResult{MatchIndex: i, IsPerfectMatch: true, NewLine: oldLines[i]}
			}
			return MatchLineResult{MatchIndex: i, IsPerfectMatch: false, NewLine: newLine}
		}
	}

	return MatchLineResult{MatchIndex: -1, IsPerfectMatch: false, NewLine: newLine}
}

// StreamLinesLogf 供测试替换日志输出；默认写标准输出，对应 TS console.log。
var StreamLinesLogf = func(format string, args ...any) {
	fmt.Printf(format+"\n", args...)
}

// StreamLines 把任意分片流（string 或 ChatMessage）拆成逐行流。
func StreamLines(streamCompletion iter.Seq[any], log bool) LineStream {
	return func(yield func(string) bool) {
		var allLines []string
		var buffer strings.Builder
		defer func() {
			if log {
				StreamLinesLogf("Streamed lines:  %s", strings.Join(allLines, "\n"))
			}
		}()

		for update := range streamCompletion {
			var chunk string
			switch typed := update.(type) {
			case string:
				chunk = typed
			case core.ChatMessage:
				chunk = util.RenderChatMessage(typed)
			case *core.ChatMessage:
				if typed != nil {
					chunk = util.RenderChatMessage(*typed)
				}
			}
			buffer.WriteString(chunk)
			combined := buffer.String()
			lines := strings.Split(combined, "\n")
			trailing := lines[len(lines)-1]
			lines = lines[:len(lines)-1]
			buffer.Reset()
			buffer.WriteString(trailing)
			for _, line := range lines {
				if !yield(line) {
					return
				}
				allLines = append(allLines, line)
			}
		}
		if buffer.Len() > 0 {
			rest := buffer.String()
			if yield(rest) {
				allLines = append(allLines, rest)
			}
		}
	}
}

// GenerateLines 把切片包装成逐项产出的序列。
func GenerateLines[T any](lines []T) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, line := range lines {
			if !yield(line) {
				return
			}
		}
	}
}
