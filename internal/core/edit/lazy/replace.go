// Lazy apply 的替换辅助：用上下文匹配旧代码，或让 LLM 补全被 UNCHANGED CODE 省略的部分。
//
// 来源：core/edit/lazy/replace.ts
package lazy

import (
	"context"
	"fmt"
	"iter"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils/streamtransforms"
)

// BUFFER_LINES_BELOW 是等待下方上下文行到达的缓冲行数。
const BUFFER_LINES_BELOW = 3

const matchLinesAbove = 1

// GetReplacementByMatching 用上下各若干行定位旧代码里的差距块；找不到返回 ("", false)。
func GetReplacementByMatching(oldCode string, linesBefore, linesAfter []string) (string, bool) {
	oldLines := strings.Split(oldCode, "\n")
	linesToMatchAbove := matchLinesAbove
	linesToMatchBelow := BUFFER_LINES_BELOW
	if len(linesAfter) < linesToMatchBelow {
		linesToMatchBelow = len(linesAfter)
	}

	beforeSlice := linesBefore
	if len(beforeSlice) > linesToMatchAbove {
		beforeSlice = beforeSlice[len(beforeSlice)-linesToMatchAbove:]
	}
	beforeContext := strings.Join(beforeSlice, "\n")
	afterContext := strings.Join(linesAfter[:linesToMatchBelow], "\n")

	startIndex := -1
	for index := 0; index < len(oldLines); index++ {
		end := index + linesToMatchAbove
		if end > len(oldLines) {
			end = len(oldLines)
		}
		if strings.Join(oldLines[index:end], "\n") == beforeContext {
			startIndex = index
			break
		}
	}
	if startIndex == -1 {
		return "", false
	}

	endIndex := -1
	for index := 0; index < len(oldLines); index++ {
		if index <= startIndex+linesToMatchBelow {
			continue
		}
		end := index + linesToMatchBelow
		if end > len(oldLines) {
			end = len(oldLines)
		}
		if strings.Join(oldLines[index:end], "\n") == afterContext {
			endIndex = index
			break
		}
	}
	if endIndex == -1 {
		return "", false
	}

	start := startIndex + linesToMatchAbove
	if start > len(oldLines) {
		start = len(oldLines)
	}
	if endIndex < start {
		endIndex = start
	}
	return strings.Join(oldLines[start:endIndex], "\n"), true
}

const replaceHere = "// REPLACE HERE //"

// GetReplacementWithLlm 请模型根据原文件与已写出的上下文补出被省略的代码块。
func GetReplacementWithLlm(
	ctx context.Context,
	oldCode string,
	linesBefore, linesAfter []string,
	llm LazyLLM,
) iter.Seq[string] {
	return func(yield func(string) bool) {
		userPrompt := util.Dedent(fmt.Sprintf(`ORIGINAL CODE:
`+"```"+`
%s
`+"```"+`

UPDATED CODE:
`+"```"+`
%s
%s
%s
`+"```"+`

Above is an original version of a file, followed by a newer version that is in the process of being written. The new version contains a section which is exactly the same as in the original code, and has been marked with "%s". Your task is to give the exact snippet of code from the original code that should replace "%s" in the new version.

Your output should be a single code block. We will paste the contents of that code block directly into the new version, so make sure that it has correct indentation.`,
			oldCode,
			strings.Join(linesBefore, "\n"),
			replaceHere,
			strings.Join(linesAfter, "\n"),
			replaceHere,
			replaceHere,
		))
		assistantPrompt := util.Dedent(fmt.Sprintf(`Here is the snippet of code that will replace "%s" in the new version:
`+"```",
			replaceHere,
		))

		var chunks []any
		raw := true
		reasoning := false
		options := &core.LLMFullCompletionOptions{}
		options.Raw = &raw
		options.Reasoning = &reasoning
		_, _ = llm.StreamChat(ctx, []core.ChatMessage{
			{Role: "user", Content: userPrompt},
			{Role: "assistant", Content: assistantPrompt},
		}, options, nil, func(message core.ChatMessage) error {
			chunks = append(chunks, message)
			return nil
		})

		lines := streamtransforms.FilterLeadingNewline(diff.StreamLines(diff.GenerateLines(chunks), false))
		for line := range lines {
			if !yield(line) {
				return
			}
		}
	}
}
