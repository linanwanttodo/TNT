// 文件用途：next-edit 的差异格式化：生成 unified diff、before/after 文本与解析 unified diff 元信息。
// 来源：core/nextEdit/context/diffFormatting.ts
package context

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// DiffFormatType 是差异输出格式。
type DiffFormatType string

const (
	// DiffFormatTypeUnified 是 unified diff。
	DiffFormatTypeUnified DiffFormatType = "unified"
	// DiffFormatTypeRawBeforeAfter 表示原始的 before/after 文本。
	DiffFormatTypeRawBeforeAfter DiffFormatType = "beforeAfter"
	// DiffFormatTypeTokenLineDiff 是按 token 行差异（TS 侧仍是 TODO）。
	DiffFormatTypeTokenLineDiff DiffFormatType = "linediff"
)

// BeforeAfterDiff 是格式无关的编辑前后内容。
type BeforeAfterDiff struct {
	FilePath      string `json:"filePath"`
	BeforeContent string `json:"beforeContent"`
	AfterContent  string `json:"afterContent"`
}

// CreateDiffArgs 是 CreateDiff 的参数。
type CreateDiffArgs struct {
	BeforeContent string
	AfterContent  string
	FilePath      string
	DiffType      DiffFormatType
	ContextLines  int
	WorkspaceDir  string
}

// CreateDiff 按指定格式生成差异文本；不支持的格式返回空串。
func CreateDiff(args CreateDiffArgs) string {
	switch args.DiffType {
	case DiffFormatTypeUnified:
		return createUnifiedDiff(args.BeforeContent, args.AfterContent, args.FilePath, args.ContextLines, args.WorkspaceDir)
	case DiffFormatTypeTokenLineDiff:
		return createTokenLineDiff(args.BeforeContent, args.AfterContent, args.FilePath)
	}
	return ""
}

// normalizeContent 保证内容以换行结尾（与 TS 的 endsWith("\n") 判断一致）。
func normalizeContent(content string) string {
	if strings.HasSuffix(content, "\n") {
		return content
	}
	return content + "\n"
}

var leadingSlashRe = regexp.MustCompile(`^[/]`)

// createUnifiedDiff 生成与 jsdiff createPatch 同格式的 unified diff。
func createUnifiedDiff(
	beforeContent string,
	afterContent string,
	filePath string,
	contextLines int,
	workspaceDir string,
) string {
	normalizedBefore := normalizeContent(beforeContent)
	normalizedAfter := normalizeContent(afterContent)

	displayPath := filePath
	if workspaceDir != "" && strings.HasPrefix(filePath, workspaceDir) {
		displayPath = leadingSlashRe.ReplaceAllString(filePath[len(workspaceDir):], "")
	} else if workspaceDir != "" {
		displayPath = util.GetURIPathBasename(filePath)
	}

	diffLines := diff.MyersDiff(normalizedBefore, normalizedAfter)

	var builder strings.Builder
	builder.WriteString("Index: " + displayPath + "\n")
	builder.WriteString("===================================================================\n")
	builder.WriteString("--- " + displayPath + "\n")
	builder.WriteString("+++ " + displayPath + "\n")

	for _, hunk := range buildUnifiedHunks(diffLines, contextLines) {
		builder.WriteString(fmt.Sprintf("@@ -%s +%s @@\n", formatRangeUnified(hunk.oldStart, hunk.oldCount), formatRangeUnified(hunk.newStart, hunk.newCount)))
		for _, entry := range hunk.entries {
			switch entry.Type {
			case "old":
				builder.WriteString("-" + entry.Line + "\n")
			case "new":
				builder.WriteString("+" + entry.Line + "\n")
			default:
				builder.WriteString(" " + entry.Line + "\n")
			}
		}
	}
	return builder.String()
}

// buildUnifiedHunks 按标准 unified diff 规则把行差异切成 hunk（相邻变更间隔不超过 2*context 时合并）。
func buildUnifiedHunks(diffLines []core.DiffLine, contextLines int) []unifiedHunk {
	if contextLines < 0 {
		contextLines = 0
	}
	changeIdx := make([]int, 0)
	for i, line := range diffLines {
		if line.Type != "same" {
			changeIdx = append(changeIdx, i)
		}
	}
	if len(changeIdx) == 0 {
		return nil
	}

	hunks := make([]unifiedHunk, 0)
	start := 0
	for start < len(changeIdx) {
		firstChange := changeIdx[start]
		lastChange := firstChange
		end := start + 1
		for end < len(changeIdx) {
			if changeIdx[end]-lastChange-1 > 2*contextLines {
				break
			}
			lastChange = changeIdx[end]
			end++
		}

		hunkStart := firstChange - contextLines
		if hunkStart < 0 {
			hunkStart = 0
		}
		hunkEnd := lastChange + contextLines
		if hunkEnd >= len(diffLines) {
			hunkEnd = len(diffLines) - 1
		}

		oldIndex := 0
		newIndex := 0
		for i := 0; i < hunkStart; i++ {
			switch diffLines[i].Type {
			case "old":
				oldIndex++
			case "new":
				newIndex++
			default:
				oldIndex++
				newIndex++
			}
		}

		hunk := unifiedHunk{oldIndexBefore: oldIndex, newIndexBefore: newIndex}
		for i := hunkStart; i <= hunkEnd; i++ {
			entry := diffLines[i]
			hunk.entries = append(hunk.entries, unifiedHunkEntry{Type: entry.Type, Line: entry.Line})
			switch entry.Type {
			case "old":
				hunk.oldCount++
			case "new":
				hunk.newCount++
			default:
				hunk.oldCount++
				hunk.newCount++
			}
		}
		if hunk.oldCount > 0 {
			hunk.oldStart = hunk.oldIndexBefore + 1
		} else {
			hunk.oldStart = hunk.oldIndexBefore
		}
		if hunk.newCount > 0 {
			hunk.newStart = hunk.newIndexBefore + 1
		} else {
			hunk.newStart = hunk.newIndexBefore
		}
		hunks = append(hunks, hunk)
		start = end
	}
	return hunks
}

type unifiedHunkEntry struct {
	Type string
	Line string
}

type unifiedHunk struct {
	oldStart, oldCount int
	newStart, newCount int
	oldIndexBefore     int
	newIndexBefore     int
	entries            []unifiedHunkEntry
}

// formatRangeUnified 与 jsdiff 一致：count 为 1 时省略 `,1`。
func formatRangeUnified(start, count int) string {
	if count == 1 {
		return strconv.Itoa(start)
	}
	return fmt.Sprintf("%d,%d", start, count)
}

// CreateBeforeAfterDiff 生成补齐结尾换行的 before/after 结构。
func CreateBeforeAfterDiff(beforeContent, afterContent, filePath string) BeforeAfterDiff {
	return BeforeAfterDiff{
		FilePath:      filePath,
		BeforeContent: normalizeContent(beforeContent),
		AfterContent:  normalizeContent(afterContent),
	}
}

// createTokenLineDiff 按 token 行差异（TS 侧为 TODO 占位）。
func createTokenLineDiff(beforeContent, afterContent, filePath string) string {
	return ""
}

// DiffMetadataLine 是 hunk 内的一行。
type DiffMetadataLine struct {
	Type          string `json:"type"`
	Content       string `json:"content"`
	OldLineNumber *int   `json:"oldLineNumber,omitempty"`
	NewLineNumber *int   `json:"newLineNumber,omitempty"`
}

// DiffHunk 是 unified diff 的一个 hunk。
type DiffHunk struct {
	OldStart int                `json:"oldStart"`
	OldCount int                `json:"oldCount"`
	NewStart int                `json:"newStart"`
	NewCount int                `json:"newCount"`
	Header   *string            `json:"header,omitempty"`
	Lines    []DiffMetadataLine `json:"lines"`
}

// DiffMetadata 是从 unified diff 中解析出的文件元信息。
type DiffMetadata struct {
	OldFilename  *string    `json:"oldFilename,omitempty"`
	NewFilename  *string    `json:"newFilename,omitempty"`
	OldTimestamp *string    `json:"oldTimestamp,omitempty"`
	NewTimestamp *string    `json:"newTimestamp,omitempty"`
	Hunks        []DiffHunk `json:"hunks"`
	IsBinary     bool       `json:"isBinary,omitempty"`
	IsNew        bool       `json:"isNew,omitempty"`
	IsDeleted    bool       `json:"isDeleted,omitempty"`
	IsRename     bool       `json:"isRename,omitempty"`
}

var (
	oldFileHeaderRe = regexp.MustCompile(`^--- (a/)?(.+?)(?:\t(.+))?$`)
	newFileHeaderRe = regexp.MustCompile(`^\+\+\+ (b/)?(.+?)(?:\t(.+))?$`)
	hunkHeaderRe    = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(?:\s(.*))?$`)
)

// ExtractMetadataFromUnifiedDiff 解析 unified diff 的文件头、hunk 与二进制标记。
func ExtractMetadataFromUnifiedDiff(unifiedDiff string) DiffMetadata {
	metadata := DiffMetadata{Hunks: make([]DiffHunk, 0)}
	lines := strings.Split(unifiedDiff, "\n")

	if len(lines) >= 2 {
		if match := oldFileHeaderRe.FindStringSubmatch(lines[0]); match != nil {
			oldFilename := match[2]
			metadata.OldFilename = &oldFilename
			if match[3] != "" {
				oldTimestamp := match[3]
				metadata.OldTimestamp = &oldTimestamp
			}
			if oldFilename == "/dev/null" {
				metadata.IsNew = true
			}
		}
		if match := newFileHeaderRe.FindStringSubmatch(lines[1]); match != nil {
			newFilename := match[2]
			metadata.NewFilename = &newFilename
			if match[3] != "" {
				newTimestamp := match[3]
				metadata.NewTimestamp = &newTimestamp
			}
			if newFilename == "/dev/null" {
				metadata.IsDeleted = true
			}
		}
		if metadata.OldFilename != nil && metadata.NewFilename != nil &&
			*metadata.OldFilename != "/dev/null" && *metadata.NewFilename != "/dev/null" &&
			*metadata.OldFilename != *metadata.NewFilename {
			metadata.IsRename = true
		}
	}

	var currentHunk *DiffHunk
	oldLineNumber := 0
	newLineNumber := 0

	for i := 2; i < len(lines); i++ {
		line := lines[i]
		if match := hunkHeaderRe.FindStringSubmatch(line); match != nil {
			oldStart, _ := strconv.Atoi(match[1])
			oldCount := 1
			if match[2] != "" {
				oldCount, _ = strconv.Atoi(match[2])
			}
			newStart, _ := strconv.Atoi(match[3])
			newCount := 1
			if match[4] != "" {
				newCount, _ = strconv.Atoi(match[4])
			}
			var header *string
			if match[5] != "" {
				headerText := match[5]
				header = &headerText
			}
			metadata.Hunks = append(metadata.Hunks, DiffHunk{
				OldStart: oldStart,
				OldCount: oldCount,
				NewStart: newStart,
				NewCount: newCount,
				Header:   header,
				Lines:    make([]DiffMetadataLine, 0),
			})
			currentHunk = &metadata.Hunks[len(metadata.Hunks)-1]
			oldLineNumber = oldStart
			newLineNumber = newStart
		} else if currentHunk != nil && len(line) > 0 &&
			(line[0] == ' ' || line[0] == '+' || line[0] == '-') {
			lineType := line[0]
			content := line[1:]
			switch lineType {
			case ' ':
				oldNum := oldLineNumber
				newNum := newLineNumber
				currentHunk.Lines = append(currentHunk.Lines, DiffMetadataLine{
					Type:          "context",
					Content:       content,
					OldLineNumber: &oldNum,
					NewLineNumber: &newNum,
				})
				oldLineNumber++
				newLineNumber++
			case '+':
				newNum := newLineNumber
				currentHunk.Lines = append(currentHunk.Lines, DiffMetadataLine{
					Type:          "addition",
					Content:       content,
					NewLineNumber: &newNum,
				})
				newLineNumber++
			case '-':
				oldNum := oldLineNumber
				currentHunk.Lines = append(currentHunk.Lines, DiffMetadataLine{
					Type:          "deletion",
					Content:       content,
					OldLineNumber: &oldNum,
				})
				oldLineNumber++
			}
		}

		if strings.Contains(line, "Binary files") || strings.Contains(line, "GIT binary patch") {
			metadata.IsBinary = true
		}
	}

	return metadata
}
