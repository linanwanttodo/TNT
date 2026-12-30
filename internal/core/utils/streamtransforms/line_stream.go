// 行流变换器集合：从模型输出流里截断围栏/停止词、去掉解释文字与重复行等。
// 来源：core/utils/streamTransforms/lineStream.ts
package streamtransforms

import (
	"fmt"
	"iter"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// LineStream 对应 TS diff/util 的 AsyncGenerator<string>；Go 侧用 iter.Seq[string]。
type LineStream = iter.Seq[string]

// LineFilter 按行过滤一个行流，fullStop 通知上游提前停止。
type LineFilter func(lines LineStream, fullStop func()) LineStream

// CharacterFilter 按字符过滤流（TS 里的 CharacterFilter 形状）。
type CharacterFilter func(chars iter.Seq[string], prefix, suffix, filepath string, multiline bool) iter.Seq[string]

// FilterCodeBlockLines 在 filter_code_block.go 中实现；此处不再重复导出。

// PatternValidation 是 validatePatternInLine 的返回值。
type PatternValidation struct {
	IsValid       bool
	PatternIndex  int
	BeforePattern string
}

func trimLeftSpace(s string) string  { return strings.TrimLeftFunc(s, unicode.IsSpace) }
func trimRightSpace(s string) string { return strings.TrimRightFunc(s, unicode.IsSpace) }

func isBracketEnding(line string) bool {
	for _, r := range strings.TrimSpace(line) {
		for _, c := range BracketEndingChars {
			if string(r) == c {
				return true
			}
		}
	}
	return false
}

func isEnglishFirstLine(line string) bool {
	line = strings.ToLower(strings.TrimSpace(line))
	if strings.HasSuffix(line, ":") {
		endsWithKeyword := false
		for _, keyword := range CodeKeywordsEndingInSemicolon {
			if strings.HasPrefix(line, keyword) {
				endsWithKeyword = true
				break
			}
		}
		if !endsWithKeyword {
			return true
		}
	}
	for _, phrase := range EnglishStartPhrases {
		if strings.HasPrefix(line, phrase) {
			return true
		}
	}
	return false
}

func isEnglishPostExplanation(line string) bool {
	lower := strings.ToLower(line)
	for _, phrase := range EnglishPostPhrases {
		if strings.HasPrefix(lower, phrase) {
			return true
		}
	}
	return false
}

func shouldRemoveLineBeforeStartLineStream(line string) bool {
	if strings.HasPrefix(trimLeftSpace(line), "```") {
		return true
	}
	trimmed := strings.TrimSpace(line)
	for _, l := range LinesToRemoveBeforeStart {
		if trimmed == l {
			return true
		}
	}
	return false
}

// ValidatePatternInLine 校验 pattern 是否出现在合法位置（不在标识符或引号内）。
func ValidatePatternInLine(line string, pattern string) PatternValidation {
	patternIndex := strings.Index(line, pattern)
	if patternIndex == -1 {
		return PatternValidation{IsValid: false, PatternIndex: -1, BeforePattern: ""}
	}

	// 前面紧贴非空白字符时可能是更长标识符的一部分，不处理。
	if patternIndex > 0 {
		r, _ := utf8.DecodeLastRuneInString(line[:patternIndex])
		if !unicode.IsSpace(r) {
			return PatternValidation{IsValid: false, PatternIndex: patternIndex, BeforePattern: ""}
		}
	}

	beforePattern := line[:patternIndex]
	singleQuotes := strings.Count(beforePattern, "'")
	doubleQuotes := strings.Count(beforePattern, "\"")
	// 前面有奇数个引号说明 pattern 落在引号字符串里。
	if singleQuotes%2 != 0 || doubleQuotes%2 != 0 {
		return PatternValidation{IsValid: false, PatternIndex: patternIndex, BeforePattern: beforePattern}
	}
	return PatternValidation{IsValid: true, PatternIndex: patternIndex, BeforePattern: beforePattern}
}

// ShouldChangeLineAndStop 判断该行是否以代码块结束标记收尾；
// 返回 true 时第二个值为要保留的行内容（去掉 [CODE] 之后的部分）。
func ShouldChangeLineAndStop(line string) (string, bool) {
	if trimLeftSpace(line) == "```" {
		return line, true
	}

	if strings.Contains(line, CodeStopBlock) {
		validation := ValidatePatternInLine(line, CodeStopBlock)
		if !validation.IsValid {
			return "", false
		}
		trimmedLine := trimLeftSpace(line)
		if strings.HasPrefix(trimmedLine, CodeStopBlock) && trimmedLine == CodeStopBlock {
			return line, true
		}
		return trimRightSpace(validation.BeforePattern), true
	}
	return "", false
}

func isUselessLine(line string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(line))
	for _, uselessLine := range UselessLines {
		if trimmed == uselessLine {
			return true
		}
	}
	return strings.HasPrefix(trimmed, "// end")
}

// HasNestedMarkdownBlocks 判断代码块是否嵌套 markdown 块（围栏头或文件名为 markdown）。
func HasNestedMarkdownBlocks(firstLine string, filepath string) bool {
	if strings.HasPrefix(firstLine, "```") && coreutils.HeaderIsMarkdown(strings.ReplaceAll(firstLine, "`", "")) {
		return true
	}
	return filepath != "" && coreutils.IsMarkdownFile(filepath)
}

// ProcessBlockNesting 是 utils.ProcessBlockNesting 的包装，使用本文件的行删除规则。
func ProcessBlockNesting(line string, seenFirstFence bool) (newSeenFirstFence bool, shouldSkip bool) {
	return coreutils.ProcessBlockNesting(line, seenFirstFence, shouldRemoveLineBeforeStartLineStream)
}

var (
	UselessLines                  = []string{""}
	CodeKeywordsEndingInSemicolon = []string{"def"}
	CodeStopBlock                 = "[/CODE]"
	BracketEndingChars            = []string{")", "]", "}", ";"}
	PrefixesToSkip                = []string{"<COMPLETION>"}
	LinesToStopAt                 = []string{
		"# End of file.",
		"<STOP EDITING HERE",
		"<|/updated_code|>",
		"```",
	}
	LinesToSkip              = []string{"</START EDITING HERE>", "<|updated_code|>"}
	LinesToRemoveBeforeStart = []string{
		"<COMPLETION>",
		"[CODE]",
		"<START EDITING HERE>",
		"{{FILL_HERE}}",
	}
	EnglishStartPhrases = []string{
		"here is",
		"here's",
		"sure, here",
		"sure thing",
		"sure!",
		"to fill",
		"certainly",
		"of course",
		"the code should",
	}
	EnglishPostPhrases = []string{
		"explanation:",
		"here is",
		"here's how",
		"the above",
	}
)

// NoTopLevelKeywordsMidline 在行中间出现顶层关键字（后跟空格）时截断并通知停止。
func NoTopLevelKeywordsMidline(lines LineStream, topLevelKeywords []string, fullStop func()) LineStream {
	return func(yield func(string) bool) {
		for line := range lines {
			for _, keyword := range topLevelKeywords {
				indexOf := strings.Index(line, keyword+" ")
				if indexOf >= 0 {
					before := ""
					if indexOf > 0 {
						r, _ := utf8.DecodeLastRuneInString(line[:indexOf])
						before = string(r)
					}
					if strings.TrimSpace(before) != "" {
						if !yield(line[:indexOf]) {
							return
						}
						fullStop()
						break
					}
				}
			}
			if !yield(line) {
				return
			}
		}
	}
}

// AvoidPathLine 过滤以 "<comment> Path: " 开头的行。
func AvoidPathLine(stream LineStream, comment string) LineStream {
	prefix := comment + " Path: "
	return func(yield func(string) bool) {
		for line := range stream {
			if strings.HasPrefix(line, prefix) {
				continue
			}
			if !yield(line) {
				return
			}
		}
	}
}

// AvoidEmptyComments 过滤空的注释行。
func AvoidEmptyComments(stream LineStream, comment string) LineStream {
	return func(yield func(string) bool) {
		for line := range stream {
			if comment == "" || strings.TrimSpace(line) != comment {
				if !yield(line) {
					return
				}
			}
		}
	}
}

// StreamWithNewLines 在相邻行之间插入换行符。
func StreamWithNewLines(stream LineStream) LineStream {
	return func(yield func(string) bool) {
		firstLine := true
		for nextLine := range stream {
			if !firstLine {
				if !yield("\n") {
					return
				}
			}
			firstLine = false
			if !yield(nextLine) {
				return
			}
		}
	}
}

func levenshtein(a, b string) int {
	ar, br := []rune(a), []rune(b)
	if len(ar) == 0 {
		return len(br)
	}
	if len(br) == 0 {
		return len(ar)
	}
	prev := make([]int, len(br)+1)
	curr := make([]int, len(br)+1)
	for j := 0; j <= len(br); j++ {
		prev[j] = j
	}
	for i := 1; i <= len(ar); i++ {
		curr[0] = i
		for j := 1; j <= len(br); j++ {
			cost := 1
			if ar[i-1] == br[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(br)]
}

// LineIsRepeated 判断两行是否几乎重复：编辑距离小于第二行长度的 10%。
// 长度不足 5 的行永远不算重复。
func LineIsRepeated(a string, b string) bool {
	if utf8.RuneCountInString(a) <= 4 || utf8.RuneCountInString(b) <= 4 {
		return false
	}
	aTrim := strings.TrimSpace(a)
	bTrim := strings.TrimSpace(b)
	if bTrim == "" {
		return false
	}
	return float64(levenshtein(aTrim, bTrim))/float64(utf8.RuneCountInString(bTrim)) < 0.1
}

// StopAtSimilarLine 遇到与给定行相同或几乎重复的行时停止。
func StopAtSimilarLine(stream LineStream, line string, fullStop func()) LineStream {
	return func(yield func(string) bool) {
		trimmedLine := strings.TrimSpace(line)
		lineIsBracketEnding := isBracketEnding(trimmedLine)

		for nextLine := range stream {
			if trimmedLine == "" {
				if !yield(nextLine) {
					return
				}
				continue
			}
			if lineIsBracketEnding && strings.TrimSpace(trimmedLine) == strings.TrimSpace(nextLine) {
				if !yield(nextLine) {
					return
				}
				continue
			}
			if nextLine == line {
				fullStop()
				return
			}
			if LineIsRepeated(nextLine, trimmedLine) {
				fullStop()
				return
			}
			if !yield(nextLine) {
				return
			}
		}
	}
}

// StopAtLines 遇到包含任一停止短语的行时停止（要求短语位于逻辑行首或空白分隔处）。
func StopAtLines(stream LineStream, fullStop func(), linesToStopAt ...string) LineStream {
	if len(linesToStopAt) == 0 {
		linesToStopAt = LinesToStopAt
	}
	return func(yield func(string) bool) {
		for line := range stream {
			shouldStop := false
			for _, stopAt := range linesToStopAt {
				if !strings.Contains(line, stopAt) {
					continue
				}
				validation := ValidatePatternInLine(line, stopAt)
				if !validation.IsValid {
					continue
				}
				trimmedLine := trimLeftSpace(line)
				if strings.HasPrefix(trimmedLine, stopAt) {
					shouldStop = true
					break
				}
				contentBeforeStopPhrase := trimRightSpace(validation.BeforePattern)
				if len(contentBeforeStopPhrase) < len(validation.BeforePattern) {
					// 短语前有空白分隔，视为停止标记。
					shouldStop = true
					break
				}
			}
			if shouldStop {
				fullStop()
				return
			}
			if !yield(line) {
				return
			}
		}
	}
}

// StopAtLinesExact 遇到完全相等的停止行时停止。
func StopAtLinesExact(stream LineStream, fullStop func(), linesToStopAt []string) LineStream {
	return func(yield func(string) bool) {
		for line := range stream {
			matched := false
			for _, stopAt := range linesToStopAt {
				if line == stopAt {
					matched = true
					break
				}
			}
			if matched {
				fullStop()
				return
			}
			if !yield(line) {
				return
			}
		}
	}
}

// SkipPrefixes 在首行去掉已知前缀（如 <COMPLETION>）。
func SkipPrefixes(lines LineStream) LineStream {
	return func(yield func(string) bool) {
		isFirstLine := true
		for line := range lines {
			if isFirstLine {
				matched := false
				for _, prefix := range PrefixesToSkip {
					if strings.HasPrefix(line, prefix) {
						matched = true
						if !yield(line[len(prefix):]) {
							return
						}
						break
					}
				}
				// 与 TS 一致：命中前缀时 isFirstLine 保持 true，连续的前缀行都会被裁剪。
				if matched {
					continue
				}
				isFirstLine = false
			}
			if !yield(line) {
				return
			}
		}
	}
}

// SkipLines 去掉以 LinesToSkip 任一前缀开头的行。
func SkipLines(stream LineStream) LineStream {
	return func(yield func(string) bool) {
		for line := range stream {
			skip := false
			for _, skipAt := range LinesToSkip {
				if strings.HasPrefix(line, skipAt) {
					skip = true
					break
				}
			}
			if !skip {
				if !yield(line) {
					return
				}
			}
		}
	}
}

// RemoveTrailingWhitespace 去掉每行行尾空白。
func RemoveTrailingWhitespace(stream LineStream) LineStream {
	return func(yield func(string) bool) {
		for line := range stream {
			if !yield(trimRightSpace(line)) {
				return
			}
		}
	}
}

// FilterEnglishLinesAtStart 去掉代码块开头的空行与英文解释行（含其后一个空行）。
func FilterEnglishLinesAtStart(lines LineStream) LineStream {
	return func(yield func(string) bool) {
		i := 0
		wasEnglishFirstLine := false
		for line := range lines {
			if i == 0 && strings.TrimSpace(line) == "" {
				continue
			}
			if i == 0 {
				if isEnglishFirstLine(line) {
					wasEnglishFirstLine = true
					i++
					continue
				}
			} else if i == 1 && wasEnglishFirstLine && strings.TrimSpace(line) == "" {
				i++
				continue
			}
			i++
			if !yield(line) {
				return
			}
		}
	}
}

// FilterEnglishLinesAtEnd 去掉结束围栏之后的英文解释行。
func FilterEnglishLinesAtEnd(lines LineStream) LineStream {
	return func(yield func(string) bool) {
		finishedCodeBlock := false
		for line := range lines {
			if strings.TrimSpace(line) == "```" {
				finishedCodeBlock = true
			}
			if finishedCodeBlock && isEnglishPostExplanation(line) {
				return
			}
			if !yield(line) {
				return
			}
		}
	}
}

// FilterLeadingNewline 去掉前导空行。
func FilterLeadingNewline(lines LineStream) LineStream {
	return func(yield func(string) bool) {
		firstLine := true
		for line := range lines {
			if firstLine && strings.TrimSpace(line) == "" {
				firstLine = false
				continue
			}
			if !yield(line) {
				return
			}
		}
	}
}

// FixCodeLlamaFirstLineIndentation 去掉 CodeLlama 输出首行多余的两个空格缩进。
func FixCodeLlamaFirstLineIndentation(lines LineStream) LineStream {
	return func(yield func(string) bool) {
		isFirstLine := true
		for line := range lines {
			if isFirstLine && strings.HasPrefix(line, "  ") {
				isFirstLine = false
				if !yield(line[2:]) {
					return
				}
			} else {
				if !yield(line) {
					return
				}
			}
		}
	}
}

// FilterLeadingAndTrailingNewLineInsertion 去掉 diff 流开头/结尾的空行插入。
func FilterLeadingAndTrailingNewLineInsertion(diffLines iter.Seq[core.DiffLine]) iter.Seq[core.DiffLine] {
	return func(yield func(core.DiffLine) bool) {
		isFirst := true
		var buffer []core.DiffLine
		for diffLine := range diffLines {
			isBlankLineInsertion := diffLine.Type == "new" && isUselessLine(diffLine.Line)
			if isFirst && isBlankLineInsertion {
				isFirst = false
				continue
			}
			isFirst = false
			if isBlankLineInsertion {
				buffer = append(buffer, diffLine)
				continue
			}
			if diffLine.Type == "old" {
				buffer = buffer[:0]
			} else {
				for _, buffered := range buffer {
					if !yield(buffered) {
						return
					}
				}
				buffer = buffer[:0]
			}
			if !yield(diffLine) {
				return
			}
		}
	}
}

// StopAtRepeatingLines 连续重复同一行达到 3 次时停止（重复行只产出第一行）。
func StopAtRepeatingLines(lines LineStream, fullStop func()) LineStream {
	return func(yield func(string) bool) {
		previousLine := ""
		hasPrevious := false
		repeatCount := 0
		const maxRepeats = 3
		for line := range lines {
			if hasPrevious && line == previousLine {
				repeatCount++
				if repeatCount == maxRepeats {
					fullStop()
					return
				}
			} else {
				if !yield(line) {
					return
				}
				repeatCount = 1
			}
			previousLine = line
			hasPrevious = true
		}
	}
}

// LogLines 透传行流，并在结束时把全部行写到标准输出。
func LogLines(lines LineStream, prefix string) LineStream {
	if prefix == "" {
		prefix = "STREAMED LINES"
	}
	return func(yield func(string) bool) {
		var linesToLog []string
		for line := range lines {
			if !yield(line) {
				return
			}
			linesToLog = append(linesToLog, line)
		}
		fmt.Fprintf(os.Stdout, "%s:\n%s\n\n", prefix, strings.Join(linesToLog, "\n"))
	}
}

// ShowWhateverWeHaveAtXMs 透传行流，超过 ms 毫秒且已产出非空行后停止。
func ShowWhateverWeHaveAtXMs(lines LineStream, ms int64) LineStream {
	return func(yield func(string) bool) {
		startTime := time.Now()
		firstNonWhitespaceLineYielded := false
		for line := range lines {
			if !yield(line) {
				return
			}
			if !firstNonWhitespaceLineYielded && strings.TrimSpace(line) != "" {
				firstNonWhitespaceLineYielded = true
			}
			if time.Since(startTime).Milliseconds() > ms && firstNonWhitespaceLineYielded {
				return
			}
		}
	}
}

// NoDoubleNewLine 遇到第二个空行时停止。
func NoDoubleNewLine(lines LineStream) LineStream {
	return func(yield func(string) bool) {
		isFirstLine := true
		for line := range lines {
			if strings.TrimSpace(line) == "" && !isFirstLine {
				return
			}
			isFirstLine = false
			if !yield(line) {
				return
			}
		}
	}
}
