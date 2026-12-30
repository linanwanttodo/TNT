// 文件用途：Bash 工具输出上限配置与呈现（保留尾部、附带落盘说明）。
//
// 来源：core/tools/bashOutput.ts
package tools

import (
	"fmt"
	"os"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 输出截断默认值：按 200k 窗口调优，运行时随模型窗口缩放。
// 30k 字符约 7.5k tokens，超出部分会伴随之后每次请求。
const (
	defaultBashMaxChars = 30000
	defaultBashMaxLines = 1000
)

// GetBashMaxChars 返回 Bash 输出字符上限（TNT_BASH_MAX_OUTPUT_CHARS 优先）。
func GetBashMaxChars(contextWindow *int) int {
	return util.EnvOrScaledOutputChars(os.Getenv("TNT_BASH_MAX_OUTPUT_CHARS"), defaultBashMaxChars, contextWindow)
}

// GetBashMaxLines 返回 Bash 输出行数上限（TNT_BASH_MAX_OUTPUT_LINES 优先）。
func GetBashMaxLines() int {
	return util.ParseEnvNumber(os.Getenv("TNT_BASH_MAX_OUTPUT_LINES"), defaultBashMaxLines)
}

func parallelLimitNote(output string, parallelCount, baseMaxChars, baseMaxLines int) string {
	if parallelCount <= 1 {
		return output
	}
	return output + fmt.Sprintf(
		"\n\n(Note: output limit reduced due to %d parallel tool calls. Single-tool limit: %s characters or %s lines.)",
		parallelCount, formatLocaleNumber(int64(baseMaxChars)), formatLocaleNumber(int64(baseMaxLines)),
	)
}

// BashOutputLimits 是 presentBashOutput 的上限参数。
type BashOutputLimits struct {
	MaxChars      int
	MaxLines      int
	ParallelCount int
}

// PresentBashOutput 返回模型看到的输出：内联预算内的尾部，被截断时附上落盘说明。
func PresentBashOutput(output string, limits BashOutputLimits) string {
	inlineBudget := limits.MaxChars
	if inlineBudget > inlineToolResultMaxChars()-800 {
		inlineBudget = inlineToolResultMaxChars() - 800
	}
	if inlineBudget < 500 {
		inlineBudget = 500
	}
	truncation := util.TruncateOutputFromStart(output, util.TruncationLimits{
		MaxChars: inlineBudget,
		MaxLines: limits.MaxLines,
	})
	if !truncation.WasTruncated {
		return truncation.Output
	}
	omittedChars := len([]rune(output)) - len([]rune(truncation.Output))
	if omittedChars < 0 {
		omittedChars = 0
	}
	note := SpillNote(SpillNoteOptions{
		ToolName:    "Bash",
		FullContent: output,
		OmittedDescription: fmt.Sprintf(
			"about %s of %s characters were omitted from the start; the end of the output is shown",
			formatLocaleNumber(int64(omittedChars)),
			formatLocaleNumber(int64(len([]rune(output)))),
		),
	})
	return parallelLimitNote(
		fmt.Sprintf("%s\n\n%s", truncation.Output, note),
		limits.ParallelCount,
		GetBashMaxChars(nil),
		GetBashMaxLines(),
	)
}
