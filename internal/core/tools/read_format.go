// 读取类工具的输出格式化：行号编号、按字符上限裁剪行、截断提示。
// 来源：core/tools/readFormat.ts
package tools

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 输出截断默认值：25k 字符约 6k tokens，同时也是会话内联工具结果预算。
const (
	DEFAULT_READ_FILE_MAX_CHARS = 25000
	DEFAULT_READ_FILE_MAX_LINES = 5000
)

// GetReadFileMaxChars 返回读取工具的字符上限；环境变量优先，否则随上下文窗口缩放。
func GetReadFileMaxChars(contextWindow *int) int {
	return util.EnvOrScaledOutputChars(os.Getenv("TNT_READ_FILE_MAX_OUTPUT_CHARS"), DEFAULT_READ_FILE_MAX_CHARS, contextWindow)
}

// GetReadFileMaxLines 返回读取工具的行数上限；环境变量优先。
func GetReadFileMaxLines() int {
	return util.ParseEnvNumber(os.Getenv("TNT_READ_FILE_MAX_OUTPUT_LINES"), DEFAULT_READ_FILE_MAX_LINES)
}

// NumberLines 给每行加上 `行号\t` 前缀，行号从 firstLine 开始。
func NumberLines(lines []string, firstLine int) string {
	var b strings.Builder
	for i, line := range lines {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(strconv.Itoa(firstLine + i))
		b.WriteByte('\t')
		b.WriteString(line)
	}
	return b.String()
}

// FitNumberedLinesOptions 是 FitNumberedLines 的输入。
type FitNumberedLinesOptions struct {
	Lines     []string
	FirstLine int
	MaxChars  int
	HeaderFor func(lastShown int) string
	SuffixFor func(lastShown int) string
}

// FitNumberedLines 返回带行号后仍能连同 header（与可选 suffix）装进 maxChars 的行。
// 至少保留一行：单行超限由调用方的原始内容拒绝逻辑处理，空答案会被读成空文件。
func FitNumberedLines(options FitNumberedLinesOptions) []string {
	lines := options.Lines
	firstLine := options.FirstLine
	maxChars := options.MaxChars
	headerFor := options.HeaderFor
	suffixFor := options.SuffixFor

	sizes := make([]int, len(lines))
	total := 0
	for index, line := range lines {
		// JS 的 .length 是 UTF-16 码元数；此处按 Unicode 字符数计，BMP 字符与 TS 一致。
		size := utf8.RuneCountInString(strconv.Itoa(firstLine+index)) + 1 + utf8.RuneCountInString(line)
		sizes[index] = size
		total += size
	}
	kept := len(lines)
	bodyLength := total + max(0, kept-1)

	for kept > 1 {
		lastShown := firstLine + kept - 1
		length := utf8.RuneCountInString(headerFor(lastShown)) + 1 + bodyLength
		if suffixFor != nil {
			length += utf8.RuneCountInString(suffixFor(lastShown))
		}
		if length <= maxChars {
			break
		}
		bodyLength -= sizes[kept-1] + 1
		kept--
	}
	return lines[:kept]
}

// TruncationNoteOptions 是 TruncationNote 的输入。
type TruncationNoteOptions struct {
	LastShown    int
	RequestedEnd int
	LineCount    int
	MaxChars     int
}

// TruncationNote 生成被字符上限截断时的补全说明；未截断时返回空串。
func TruncationNote(options TruncationNoteOptions) string {
	if options.LastShown >= options.RequestedEnd {
		return ""
	}
	omitted := options.RequestedEnd - options.LastShown
	return fmt.Sprintf(
		"\n\n[Truncated: %s line(s) omitted to stay within the %s-character limit, showing lines up to %d of %d. Resume with start_line=%d, end_line=%d.]",
		formatLocaleNumber(int64(omitted)),
		formatLocaleNumber(int64(options.MaxChars)),
		options.LastShown,
		options.LineCount,
		options.LastShown+1,
		options.RequestedEnd,
	)
}

// formatLocaleNumber 模拟 JS 的 number.toLocaleString()（en 风格千位分隔）。
func formatLocaleNumber(value int64) string {
	negative := value < 0
	if negative {
		value = -value
	}
	digits := strconv.FormatInt(value, 10)
	var b strings.Builder
	if negative {
		b.WriteByte('-')
	}
	lead := len(digits) % 3
	if lead == 0 {
		lead = 3
	}
	b.WriteString(digits[:lead])
	for i := lead; i < len(digits); i += 3 {
		b.WriteByte(',')
		b.WriteString(digits[i : i+3])
	}
	return b.String()
}
