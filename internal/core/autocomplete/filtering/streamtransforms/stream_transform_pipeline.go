// 补全流变换管线：依次应用停止词截断、后缀开头检测、语言字符/行过滤器与超时截断。
//
// 来源：core/autocomplete/filtering/streamTransforms/StreamTransformPipeline.ts
package streamtransforms

import (
	"iter"
	"strings"

	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// stopAtPatterns 是模型输出里总该截断的协议标记。
var stopAtPatterns = []string{"diff --git"}

// StreamTransformPipeline 持有可复用的过滤管线。
type StreamTransformPipeline struct{}

// Transform 对补全字符流应用完整过滤管线。
func (p *StreamTransformPipeline) Transform(
	generator iter.Seq[string],
	prefix, suffix string,
	multiline bool,
	stopTokens []string,
	fullStop func(),
	helper *autocompleteutil.HelperVars,
) iter.Seq[string] {
	charGenerator := StopAtStopTokens(generator, append(append([]string{}, stopTokens...), stopAtPatterns...))
	charGenerator = StopAtStartOf(charGenerator, suffix, 20)
	for _, charFilter := range helper.Lang.CharFilters {
		charGenerator = charFilter(util.CharacterFilterArgs{
			Chars:     charGenerator,
			Prefix:    prefix,
			Suffix:    suffix,
			Filepath:  helper.Filepath,
			Multiline: multiline,
		})
	}

	charAsAny := func(yield func(any) bool) {
		for chunk := range charGenerator {
			if !yield(chunk) {
				return
			}
		}
	}
	lineGenerator := diff.StreamLines(charAsAny, false)

	lineGenerator = StopAtLines(lineGenerator, fullStop)
	lineBelowCursor := getLineBelowCursor(helper)
	if strings.TrimSpace(lineBelowCursor) != "" {
		lineGenerator = StopAtLinesExact(lineGenerator, fullStop, []string{lineBelowCursor})
	}
	lineGenerator = StopAtRepeatingLines(lineGenerator, fullStop)
	lineGenerator = AvoidEmptyComments(lineGenerator, helper.Lang.SingleLineComment)
	lineGenerator = AvoidPathLine(lineGenerator, helper.Lang.SingleLineComment)
	lineGenerator = SkipPrefixes(lineGenerator)
	lineGenerator = NoDoubleNewLine(lineGenerator)

	for _, lineFilter := range helper.Lang.LineFilters {
		lineGenerator = lineFilter(util.LineFilterArgs{Lines: lineGenerator, FullStop: fullStop})
	}

	lineGenerator = StopAtSimilarLine(lineGenerator, getLineBelowCursor(helper), fullStop)

	timeoutValue := helper.Options.ModelTimeout
	lineGenerator = ShowWhateverWeHaveAtXMs(lineGenerator, int64(timeoutValue))

	finalGenerator := StreamWithNewLines(lineGenerator)
	return func(yield func(string) bool) {
		for update := range finalGenerator {
			if !yield(update) {
				return
			}
		}
	}
}

func getLineBelowCursor(helper *autocompleteutil.HelperVars) string {
	lineBelowCursor := ""
	i := 1
	for strings.TrimSpace(lineBelowCursor) == "" && helper.Pos.Line+i <= len(helper.FileLines)-1 {
		idx := helper.Pos.Line + i
		if idx > len(helper.FileLines)-1 {
			idx = len(helper.FileLines) - 1
		}
		if idx < 0 || idx >= len(helper.FileLines) {
			break
		}
		lineBelowCursor = helper.FileLines[idx]
		i++
	}
	return lineBelowCursor
}
