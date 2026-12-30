// 文件用途：Instinct 模型的提示词片段构造：上下文片段块、当前文件内容块与编辑历史块。
// 来源：core/nextEdit/templating/instinct.ts
package templating

import (
	"regexp"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/nextedit"
)

var (
	// contextSnippetHeaderRe 匹配 codestral 风格的片段头 `+++++ path/to/file`。
	contextSnippetHeaderRe = regexp.MustCompile(`^(\+\+\+\+\+ )(.*)`)
	// indexHeaderRe 匹配 unified diff 之间的 `Index: ` 分隔行。
	indexHeaderRe = regexp.MustCompile(`(?m)^Index: `)
)

// ContextSnippetsBlock 把 codestral 风格的上下文片段（`+++++ 文件名\n内容` 或空串）转成 Instinct 的 context_file/snippet 块。
func ContextSnippetsBlock(contextSnippets string) string {
	lines := strings.Split(contextSnippets, "\n")
	acc := make([]string, 0, len(lines))

	for _, line := range lines {
		if matches := contextSnippetHeaderRe.FindStringSubmatch(line); matches != nil {
			filename := matches[2]
			acc = append(acc, nextedit.InstinctContextFileToken+": "+filename)
		} else {
			if len(acc) > 0 && strings.HasPrefix(acc[len(acc)-1], nextedit.InstinctContextFileToken) {
				// 紧跟在文件名头之后插入 snippet 标记。
				acc = append(acc, nextedit.InstinctSnippetToken)
			}
			acc = append(acc, line)
		}
	}
	return strings.Join(acc, "\n")
}

// InstinctCurrentFileContentBlock 在窗口范围内插入光标与可编辑区 token 后的文件内容。
func InstinctCurrentFileContentBlock(
	currentFileContent string,
	windowStart int,
	windowEnd int,
	editableRegionStartLine int,
	editableRegionEndLine int,
	cursorPosition core.Position,
) string {
	currentFileContentLines := strings.Split(currentFileContent, "\n")
	insertedCursorLines := InsertCursorToken(currentFileContentLines, cursorPosition, nextedit.InstinctUserCursorIsHereToken)

	lineCount := len(insertedCursorLines)
	start := clampIndex(windowStart, lineCount)
	regionStart := clampIndex(editableRegionStartLine, lineCount)
	regionEnd := clampIndex(editableRegionEndLine+1, lineCount)
	end := clampIndex(windowEnd+1, lineCount)

	instrumented := make([]string, 0, lineCount+2)
	if start < regionStart {
		instrumented = append(instrumented, insertedCursorLines[start:regionStart]...)
	}
	instrumented = append(instrumented, nextedit.InstinctEditableRegionStartToken)
	if regionStart < regionEnd {
		instrumented = append(instrumented, insertedCursorLines[regionStart:regionEnd]...)
	}
	instrumented = append(instrumented, nextedit.InstinctEditableRegionEndToken)
	if regionEnd < end {
		instrumented = append(instrumented, insertedCursorLines[regionEnd:end]...)
	}
	return strings.Join(instrumented, "\n")
}

// InstinctEditHistoryBlock 把带 Index 头的 unified diff 列表渲染成 `User edited file` 的代码块列表。
func InstinctEditHistoryBlock(editDiffHistories []string) string {
	if len(editDiffHistories) == 0 {
		return ""
	}

	blocks := make([]string, 0)
	for _, editDiffHistory := range editDiffHistories {
		if strings.TrimSpace(editDiffHistory) == "" {
			continue
		}

		diffSections := indexHeaderRe.Split(editDiffHistory, -1)
		for _, section := range diffSections {
			if strings.TrimSpace(section) == "" {
				continue
			}
			lines := strings.Split(section, "\n")
			filename := lines[0]

			// 去掉 --- / +++ / === 与空行，再丢掉第一行文件名。
			filtered := make([]string, 0, len(lines))
			for _, line := range lines {
				if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") ||
					strings.HasPrefix(line, "===") || strings.TrimSpace(line) == "" {
					continue
				}
				filtered = append(filtered, line)
			}
			if len(filtered) > 0 {
				filtered = filtered[1:]
			}

			actualDiffContent := make([]string, 0, len(filtered))
			for _, line := range filtered {
				if strings.HasPrefix(line, "@@") || strings.HasPrefix(line, "+") ||
					strings.HasPrefix(line, "-") || strings.HasPrefix(line, " ") {
					actualDiffContent = append(actualDiffContent, line)
				}
			}
			if len(actualDiffContent) == 0 {
				continue
			}

			diffBlock := strings.Join([]string{
				`User edited file "` + filename + `"`,
				"",
				"```diff",
				strings.Join(actualDiffContent, "\n"),
				"```",
			}, "\n")
			blocks = append(blocks, diffBlock)
		}
	}
	return strings.Join(blocks, "\n")
}
