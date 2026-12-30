// 文件用途：Mercury Coder next-edit 的提示词片段构造：最近浏览片段块、当前文件块与编辑历史块。
// 来源：core/nextEdit/templating/mercuryCoderNextEdit.ts
package templating

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/nextedit"
)

// MercuryCodeSnippet 是最近浏览的代码片段。
type MercuryCodeSnippet struct {
	Filepath string
	Content  string
}

// RecentlyViewedCodeSnippetsBlock 把最近浏览的代码片段按 Mercury 的标记包起来，块与块之间用换行分隔。
func RecentlyViewedCodeSnippetsBlock(recentlyViewedCodeSnippets []MercuryCodeSnippet) string {
	var builder strings.Builder
	for i, snippet := range recentlyViewedCodeSnippets {
		block := strings.Join([]string{
			nextedit.MercuryRecentlyViewedCodeSnippetOpen,
			"code_snippet_file_path: " + snippet.Filepath,
			snippet.Content,
			nextedit.MercuryRecentlyViewedCodeSnippetClose,
		}, "\n")
		builder.WriteString(block)
		if i != len(recentlyViewedCodeSnippets)-1 {
			builder.WriteString("\n")
		}
	}
	return builder.String()
}

// MercuryCurrentFileContentBlock 在可编辑区两侧插入 code_to_edit 标记，并在光标处插入 cursor 标记。
func MercuryCurrentFileContentBlock(
	currentFileContent string,
	editableRegionStartLine int,
	editableRegionEndLine int,
	cursorPosition core.Position,
) string {
	currentFileContentLines := strings.Split(currentFileContent, "\n")
	insertedCursorLines := InsertCursorToken(currentFileContentLines, cursorPosition, nextedit.MercuryCursor)

	lineCount := len(insertedCursorLines)
	regionStart := clampIndex(editableRegionStartLine, lineCount)
	regionEnd := clampIndex(editableRegionEndLine+1, lineCount)

	instrumented := make([]string, 0, lineCount+2)
	instrumented = append(instrumented, insertedCursorLines[:regionStart]...)
	instrumented = append(instrumented, nextedit.MercuryCodeToEditOpen)
	if regionStart < regionEnd {
		instrumented = append(instrumented, insertedCursorLines[regionStart:regionEnd]...)
	}
	instrumented = append(instrumented, nextedit.MercuryCodeToEditClose)
	instrumented = append(instrumented, insertedCursorLines[regionEnd:]...)
	return strings.Join(instrumented, "\n")
}

// MercuryEditHistoryBlock 去掉每段 diff 的前两行头（Index 行与标题行/分隔行后剩余部分）后拼接。
func MercuryEditHistoryBlock(editDiffHistory []string) string {
	parts := make([]string, 0, len(editDiffHistory))
	for _, diff := range editDiffHistory {
		lines := strings.Split(diff, "\n")
		if len(lines) > 2 {
			lines = lines[2:]
		} else {
			lines = nil
		}
		parts = append(parts, strings.Join(lines, "\n"))
	}
	return strings.Join(parts, "\n")
}

// mercuryNextEditTemplateBuilder 在 TS 侧是未实现的占位（返回空串），保留以对齐导出面。
func mercuryNextEditTemplateBuilder(
	recentlyViewedCodeSnippets []struct {
		filepath string
		code     string
	},
	currentFileContent string,
	codeToEdit string,
	codeToEditRange core.Range,
	cursorPosition core.Position,
	editDiffHistory string,
) string {
	return ""
}
