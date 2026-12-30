// 兼容路径：行流变换器实现统一放在 internal/core/utils/streamtransforms。
//
// 来源：core/autocomplete/filtering/streamTransforms/lineStream.ts
package streamtransforms

import (
	"iter"

	"github.com/linanwanttodo/TNT/internal/core"
	utstr "github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

// LineStream 是逐行字符串流。
type LineStream = utstr.LineStream

// LineFilter 按行过滤一个行流，fullStop 通知上游提前停止。
type LineFilter = utstr.LineFilter

// CharacterFilter 按字符过滤流。
type CharacterFilter = utstr.CharacterFilter

// PatternValidation 是 ValidatePatternInLine 的返回值。
type PatternValidation = utstr.PatternValidation

// 与 TS 导出的常量表保持一致。
var (
	UselessLines                  = utstr.UselessLines
	CodeKeywordsEndingInSemicolon = utstr.CodeKeywordsEndingInSemicolon
	CodeStopBlock                 = utstr.CodeStopBlock
	BracketEndingChars            = utstr.BracketEndingChars
	PrefixesToSkip                = utstr.PrefixesToSkip
	LinesToStopAt                 = utstr.LinesToStopAt
	LinesToSkip                   = utstr.LinesToSkip
	LinesToRemoveBeforeStart      = utstr.LinesToRemoveBeforeStart
	EnglishStartPhrases           = utstr.EnglishStartPhrases
	EnglishPostPhrases            = utstr.EnglishPostPhrases
)

// ValidatePatternInLine 判断模式是否出现在引号/标识符之外。
func ValidatePatternInLine(line, pattern string) PatternValidation {
	return utstr.ValidatePatternInLine(line, pattern)
}

// ShouldChangeLineAndStop 遇到 ``` 或 [/CODE] 时返回截断后的行（第二个返回值为 true）。
func ShouldChangeLineAndStop(line string) (string, bool) {
	return utstr.ShouldChangeLineAndStop(line)
}

// HasNestedMarkdownBlocks 判断代码块是否嵌套 markdown 围栏。
func HasNestedMarkdownBlocks(firstLine, filepath string) bool {
	return utstr.HasNestedMarkdownBlocks(firstLine, filepath)
}

// ProcessBlockNesting 处理起始围栏前的包裹行。
func ProcessBlockNesting(line string, seenFirstFence bool) (newSeenFirstFence bool, shouldSkip bool) {
	return utstr.ProcessBlockNesting(line, seenFirstFence)
}

// NoTopLevelKeywordsMidline 顶层关键字出现在行中时截断。
func NoTopLevelKeywordsMidline(lines LineStream, topLevelKeywords []string, fullStop func()) LineStream {
	return utstr.NoTopLevelKeywordsMidline(lines, topLevelKeywords, fullStop)
}

// AvoidPathLine 过滤 “// Path: ...” 这类路径注释行。
func AvoidPathLine(stream LineStream, comment string) LineStream {
	return utstr.AvoidPathLine(stream, comment)
}

// AvoidEmptyComments 过滤空注释行。
func AvoidEmptyComments(stream LineStream, comment string) LineStream {
	return utstr.AvoidEmptyComments(stream, comment)
}

// StreamWithNewLines 在相邻行之间插入换行。
func StreamWithNewLines(stream LineStream) LineStream {
	return utstr.StreamWithNewLines(stream)
}

// LineIsRepeated 判断两行是否高度相似（编辑距离 < 目标行长 10%）。
func LineIsRepeated(a, b string) bool {
	return utstr.LineIsRepeated(a, b)
}

// StopAtSimilarLine 遇到与给定行相同/相似的行时停止。
func StopAtSimilarLine(stream LineStream, line string, fullStop func()) LineStream {
	return utstr.StopAtSimilarLine(stream, line, fullStop)
}

// StopAtLines 遇到停止短语时停止；不传 linesToStopAt 时用 LinesToStopAt。
func StopAtLines(stream LineStream, fullStop func(), linesToStopAt ...string) LineStream {
	return utstr.StopAtLines(stream, fullStop, linesToStopAt...)
}

// StopAtLinesExact 遇到完全相同的行时停止。
func StopAtLinesExact(stream LineStream, fullStop func(), linesToStopAt []string) LineStream {
	return utstr.StopAtLinesExact(stream, fullStop, linesToStopAt)
}

// SkipPrefixes 去掉首行的指定前缀。
func SkipPrefixes(lines LineStream) LineStream {
	return utstr.SkipPrefixes(lines)
}

// SkipLines 跳过特定前缀的行。
func SkipLines(stream LineStream) LineStream {
	return utstr.SkipLines(stream)
}

// RemoveTrailingWhitespace 去掉每行行尾空白。
func RemoveTrailingWhitespace(stream LineStream) LineStream {
	return utstr.RemoveTrailingWhitespace(stream)
}

// FilterEnglishLinesAtStart 过滤开头的英文解释。
func FilterEnglishLinesAtStart(lines LineStream) LineStream {
	return utstr.FilterEnglishLinesAtStart(lines)
}

// FilterEnglishLinesAtEnd 过滤代码块结束后的英文解释。
func FilterEnglishLinesAtEnd(lines LineStream) LineStream {
	return utstr.FilterEnglishLinesAtEnd(lines)
}

// FilterLeadingNewline 去掉首行空行。
func FilterLeadingNewline(lines LineStream) LineStream {
	return utstr.FilterLeadingNewline(lines)
}

// FixCodeLlamaFirstLineIndentation 去掉 CodeLlama 首行多余缩进。
func FixCodeLlamaFirstLineIndentation(lines LineStream) LineStream {
	return utstr.FixCodeLlamaFirstLineIndentation(lines)
}

// FilterLeadingAndTrailingNewLineInsertion 过滤首尾空行的插入。
func FilterLeadingAndTrailingNewLineInsertion(diffLines iter.Seq[core.DiffLine]) iter.Seq[core.DiffLine] {
	return utstr.FilterLeadingAndTrailingNewLineInsertion(diffLines)
}

// StopAtRepeatingLines 同一行连续重复 3 次时停止。
func StopAtRepeatingLines(lines LineStream, fullStop func()) LineStream {
	return utstr.StopAtRepeatingLines(lines, fullStop)
}

// LogLines 透传并在结束时打印所有行。
func LogLines(lines LineStream, prefix string) LineStream {
	return utstr.LogLines(lines, prefix)
}

// ShowWhateverWeHaveAtXMs 超时且已产出非空行后停止。
func ShowWhateverWeHaveAtXMs(lines LineStream, ms int64) LineStream {
	return utstr.ShowWhateverWeHaveAtXMs(lines, ms)
}

// NoDoubleNewLine 遇到空行（非首行）就停止。
func NoDoubleNewLine(lines LineStream) LineStream {
	return utstr.NoDoubleNewLine(lines)
}
