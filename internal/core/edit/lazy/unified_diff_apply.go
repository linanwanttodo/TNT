// Unified diff 检测与应用：把 @@ hunk 差异映射回源文件并产出 DiffLine。
//
// 来源：core/edit/lazy/unifiedDiffApply.ts
package lazy

import (
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core"
)

var (
	hunkHeaderRe     = regexp.MustCompile(`^@@ -\d+,?\d* \+\d+,?\d* @@`)
	diffContentRe    = regexp.MustCompile(`^[+ -]`)
	unifiedLineBreak = regexp.MustCompile(`\r?\n`)
)

// IsUnifiedDiffFormat 判断文本是否符合 unified diff：
// 至少有一个 hunk 头，并且包含有效内容行（+、-、空格开头或空行）。
func IsUnifiedDiffFormat(diff string) bool {
	lines := unifiedLineBreak.Split(strings.TrimSpace(diff), -1)
	if len(lines) < 3 {
		return false
	}
	hasHunkHeader := false
	hasValidContent := false
	for _, line := range lines {
		if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") {
			// 忽略文件头：不是必需信息
		} else if hunkHeaderRe.MatchString(line) {
			hasHunkHeader = true
		} else if diffContentRe.MatchString(line) || line == "" {
			hasValidContent = true
		}
	}
	return hasHunkHeader && hasValidContent
}

func extractBeforeLines(hunkLines []string) []string {
	result := make([]string, 0, len(hunkLines))
	for _, line := range hunkLines {
		if strings.HasPrefix(line, "-") || !strings.HasPrefix(line, "+") {
			if len(line) > 0 {
				result = append(result, line[1:])
			} else {
				result = append(result, "")
			}
		}
	}
	return result
}

// ApplyUnifiedDiff 把 unified diff 应用到源码并返回逐行差异。
// 任一 hunk 无法干净匹配时返回错误。
func ApplyUnifiedDiff(sourceCode, unifiedDiffText string) ([]core.DiffLine, error) {
	sourceLines := unifiedLineBreak.Split(sourceCode, -1)
	hunks := parseUnifiedDiff(unifiedDiffText)
	diffResult := make([]core.DiffLine, 0)
	currentPos := 0

	for _, hunk := range hunks {
		hunkBeforeLines := extractBeforeLines(hunk.lines)
		hunkStart := findHunkInSource(sourceLines, hunkBeforeLines, currentPos)
		if hunkStart == -1 {
			return nil, errors.New("Hunk could not be applied cleanly to source code.")
		}

		// 输出 hunk 之前的未变更行
		for i := currentPos; i < hunkStart; i++ {
			diffResult = append(diffResult, core.DiffLine{
				DiffObject: core.DiffObject{Type: "same"},
				Line:       sourceLines[i],
			})
		}
		hunkSourcePos := hunkStart

		for _, dline := range hunk.lines {
			srcLine := ""
			if hunkSourcePos < len(sourceLines) {
				srcLine = sourceLines[hunkSourcePos]
			}
			if strings.HasPrefix(dline, "+") {
				diffResult = append(diffResult, core.DiffLine{
					DiffObject: core.DiffObject{Type: "new"},
					Line:       dline[1:],
				})
			} else if strings.HasPrefix(dline, "-") {
				diffResult = append(diffResult, core.DiffLine{
					DiffObject: core.DiffObject{Type: "old"},
					Line:       srcLine,
				})
				hunkSourcePos++
			} else {
				// 上下文行用源文件内容，容忍 diff 上下文的轻微空白差异
				diffResult = append(diffResult, core.DiffLine{
					DiffObject: core.DiffObject{Type: "same"},
					Line:       srcLine,
				})
				hunkSourcePos++
			}
		}
		currentPos = hunkSourcePos
	}

	for i := currentPos; i < len(sourceLines); i++ {
		diffResult = append(diffResult, core.DiffLine{
			DiffObject: core.DiffObject{Type: "same"},
			Line:       sourceLines[i],
		})
	}
	return diffResult, nil
}

type unifiedHunk struct {
	lines []string
}

// ParseUnifiedDiff 解析 unified diff 的 hunk 列表，跳过文件头与 @@ 头。
func parseUnifiedDiff(diffText string) []unifiedHunk {
	lines := unifiedLineBreak.Split(diffText, -1)
	hunks := make([]unifiedHunk, 0)
	var currentHunk *unifiedHunk
	for _, line := range lines {
		if strings.HasPrefix(line, "---") || strings.HasPrefix(line, "+++") {
			continue
		}
		if strings.HasPrefix(line, "@@") {
			if currentHunk != nil {
				hunks = append(hunks, *currentHunk)
			}
			currentHunk = &unifiedHunk{}
			continue
		}
		if currentHunk != nil {
			currentHunk.lines = append(currentHunk.lines, line)
		}
	}
	if currentHunk != nil {
		hunks = append(hunks, *currentHunk)
	}
	return hunks
}

// findHunkInSource 在 sourceLines[startIndex:] 中查找 hunkBeforeLines 块。
func findHunkInSource(sourceLines, hunkBeforeLines []string, startIndex int) int {
	for i := startIndex; i <= len(sourceLines)-len(hunkBeforeLines); i++ {
		match := true
		for j := 0; j < len(hunkBeforeLines); j++ {
			if !unifiedLinesMatch(sourceLines[i+j], hunkBeforeLines[j]) {
				match = false
				break
			}
		}
		if match {
			return i
		}
	}
	return -1
}

// unifiedLinesMatch 比较两行时去掉行首空白（TS 的 /^\s+/ 替换）。
func unifiedLinesMatch(a, b string) bool {
	trimA := strings.TrimLeftFunc(a, unicode.IsSpace)
	trimB := strings.TrimLeftFunc(b, unicode.IsSpace)
	return trimA == trimB
}
