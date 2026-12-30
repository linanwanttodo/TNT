// 行流变换器入口：实现唯一存放在 core/utils/streamTransforms，这里保留路径供既有 import 使用。
//
// 来源：core/edit/streamTransforms/lineStream.ts
package streamtransforms

import (
	"iter"

	"github.com/linanwanttodo/TNT/internal/core"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

// LineStream / LineFilter / CharacterFilter / PatternValidation 与实现包同名同义。
type LineStream = iter.Seq[string]
type LineFilter = coreutils.LineFilter
type CharacterFilter = coreutils.CharacterFilter
type PatternValidation = coreutils.PatternValidation

// 常量表直接引用实现包，避免语义漂移。
var (
	UselessLines                  = coreutils.UselessLines
	CodeKeywordsEndingInSemicolon = coreutils.CodeKeywordsEndingInSemicolon
	CodeStopBlock                 = coreutils.CodeStopBlock
	BracketEndingChars            = coreutils.BracketEndingChars
	PrefixesToSkip                = coreutils.PrefixesToSkip
	LinesToStopAt                 = coreutils.LinesToStopAt
	LinesToSkip                   = coreutils.LinesToSkip
	LinesToRemoveBeforeStart      = coreutils.LinesToRemoveBeforeStart
	EnglishStartPhrases           = coreutils.EnglishStartPhrases
	EnglishPostPhrases            = coreutils.EnglishPostPhrases
)

func NoTopLevelKeywordsMidline(lines LineStream, topLevelKeywords []string, fullStop func()) LineStream {
	return coreutils.NoTopLevelKeywordsMidline(lines, topLevelKeywords, fullStop)
}

func AvoidPathLine(stream LineStream, comment string) LineStream {
	return coreutils.AvoidPathLine(stream, comment)
}

func AvoidEmptyComments(stream LineStream, comment string) LineStream {
	return coreutils.AvoidEmptyComments(stream, comment)
}

func StreamWithNewLines(stream LineStream) LineStream {
	return coreutils.StreamWithNewLines(stream)
}

func LineIsRepeated(a, b string) bool {
	return coreutils.LineIsRepeated(a, b)
}

func StopAtSimilarLine(stream LineStream, line string, fullStop func()) LineStream {
	return coreutils.StopAtSimilarLine(stream, line, fullStop)
}

func StopAtLines(stream LineStream, fullStop func(), linesToStopAt ...string) LineStream {
	return coreutils.StopAtLines(stream, fullStop, linesToStopAt...)
}

func StopAtLinesExact(stream LineStream, fullStop func(), linesToStopAt []string) LineStream {
	return coreutils.StopAtLinesExact(stream, fullStop, linesToStopAt)
}

func SkipPrefixes(lines LineStream) LineStream {
	return coreutils.SkipPrefixes(lines)
}

func SkipLines(stream LineStream) LineStream {
	return coreutils.SkipLines(stream)
}

func RemoveTrailingWhitespace(stream LineStream) LineStream {
	return coreutils.RemoveTrailingWhitespace(stream)
}

func FilterEnglishLinesAtStart(lines LineStream) LineStream {
	return coreutils.FilterEnglishLinesAtStart(lines)
}

func FilterEnglishLinesAtEnd(lines LineStream) LineStream {
	return coreutils.FilterEnglishLinesAtEnd(lines)
}

func FilterLeadingNewline(lines LineStream) LineStream {
	return coreutils.FilterLeadingNewline(lines)
}

func FixCodeLlamaFirstLineIndentation(lines LineStream) LineStream {
	return coreutils.FixCodeLlamaFirstLineIndentation(lines)
}

func FilterLeadingAndTrailingNewLineInsertion(diffLines iter.Seq[core.DiffLine]) iter.Seq[core.DiffLine] {
	return coreutils.FilterLeadingAndTrailingNewLineInsertion(diffLines)
}

func StopAtRepeatingLines(lines LineStream, fullStop func()) LineStream {
	return coreutils.StopAtRepeatingLines(lines, fullStop)
}

func LogLines(lines LineStream, prefix string) LineStream {
	return coreutils.LogLines(lines, prefix)
}

func ShowWhateverWeHaveAtXMs(lines LineStream, ms int64) LineStream {
	return coreutils.ShowWhateverWeHaveAtXMs(lines, ms)
}

func NoDoubleNewLine(lines LineStream) LineStream {
	return coreutils.NoDoubleNewLine(lines)
}

func ValidatePatternInLine(line string, pattern string) PatternValidation {
	return coreutils.ValidatePatternInLine(line, pattern)
}

func ShouldChangeLineAndStop(line string) (string, bool) {
	return coreutils.ShouldChangeLineAndStop(line)
}

func HasNestedMarkdownBlocks(firstLine string, filepath string) bool {
	return coreutils.HasNestedMarkdownBlocks(firstLine, filepath)
}

func ProcessBlockNesting(line string, seenFirstFence bool) (bool, bool) {
	return coreutils.ProcessBlockNesting(line, seenFirstFence)
}
