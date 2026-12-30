// 文件用途：Write 工具：整文件写入（新建或整体重写），带预处理预览、敏感文件拒绝、
// 读取后文件被外部修改的拒绝、写入前检查点与写入后索引刷新/遥测、结果附带统一 diff。
//
// 来源：core/tools/writeFile.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/telemetry"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RecordLinesOfCodeModified 是尚未落盘遥测服务的注入点。
// shortcut: core/telemetry/telemetryService.ts 尚未落盘；落盘后接到 recordLinesOfCodeModified。
var RecordLinesOfCodeModified func(kind string, count int, language string)

// GenerateDiff 生成两段文本的上下文差异（对应 diff 包的 createTwoFilesPatch，context=3）。
func GenerateDiff(oldContent, newContent, filePath string) string {
	return createTwoFilesPatch(filePath, filePath, oldContent, newContent, 3)
}

// writeFileTool 是 Write 工具定义。
var writeFileTool = &Tool{
	Name:        "Write",
	DisplayName: "Write",
	Description: `Write content to a file at the specified path, replacing the file's whole contents.
To change part of an existing file, prefer Edit: it sends the difference, leaves the rest alone, and refuses the change if the file moved since it was read. To change several files at once, prefer ApplyPatch: one call covers the set and one approval covers the call. Use this for a new file or when every line is being rewritten.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"filepath", "content"},
		Properties: map[string]ParameterSchema{
			"filepath": {
				Type:        "string",
				Description: "The path to the file to write",
			},
			"content": {
				Type:        "string",
				Description: "The content to write to the file",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		if restored, err := util.RestoreRedactedSecretsForWrite(args); err == nil {
			if restoredMap, ok := restored.(map[string]any); ok {
				args = restoredMap
			}
		} else {
			return PreprocessToolCallResult{}, err
		}
		filepathValue, _ := args["filepath"].(string)
		contentValue, hasContent := args["content"]
		if !hasContent {
			contentValue = ""
		}
		if _, ok := args["filepath"].(string); !ok {
			return PreprocessToolCallResult{}, errors.New(FormatToolError(FormatToolErrorOptions{
				What:     "Write needs a filepath",
				Why:      "the path names the file to write",
				NextStep: `pass filepath as a string relative to the workspace root, such as "src/index.ts"`,
			}))
		}
		content, contentOK := contentValue.(string)
		if !contentOK {
			return PreprocessToolCallResult{}, errors.New(FormatToolError(FormatToolErrorOptions{
				What:     "Write needs content as a string",
				Why:      "the whole new file contents are written as text",
				NextStep: "pass content as one string; for an edit of part of a file use Edit instead",
			}))
		}
		if err := throwIfFileIsSecurityConcern(filepathValue); err != nil {
			return PreprocessToolCallResult{}, err
		}
		if existing := ReadWorkspaceTextFileIfExists(context.Background(), filepathValue); existing != nil {
			diff := createTwoFilesPatch(filepathValue, filepathValue, existing.Content, content, 2)
			return PreprocessToolCallResult{
				Args: args,
				Preview: []ToolCallPreview{
					{Type: "text", Content: "Preview of changes:"},
					{Type: "diff", Content: diff},
				},
			}, nil
		}
		lines := strings.Split(content, "\n")
		preview := []ToolCallPreview{{Type: "text", Content: "New file content:"}}
		limit := min(3, len(lines))
		for i := 0; i < limit; i++ {
			line := lines[i]
			if line == "" {
				line = " "
			}
			padding := 2
			preview = append(preview, ToolCallPreview{Type: "text", Content: line, PaddingLeft: &padding})
		}
		if len(lines) > 3 {
			preview = append(preview, ToolCallPreview{Type: "text", Content: fmt.Sprintf("... (%d more lines)", len(lines)-3)})
		}
		return PreprocessToolCallResult{
			Args:    map[string]any{"filepath": filepathValue, "content": content},
			Preview: preview,
		}, nil
	},
	Run: func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runContext != nil && runContext.Signal != nil {
			ctx = runContext.Signal
		}
		filepath, _ := args["filepath"].(string)
		content, _ := args["content"].(string)
		restored, err := util.RestoreRedactedSecretsForWrite(args)
		if err != nil {
			return nil, util.NewTntError(util.TntErrorReasonFileWriteError, err.Error())
		}
		if restoredMap, ok := restored.(map[string]any); ok {
			args = restoredMap
			filepath, _ = args["filepath"].(string)
			content, _ = args["content"].(string)
		}
		// 不只 preprocess 强制：shell 模式与 serve/SDK 路由会直接调 run()，拒绝不能只挂预处理。
		if err := throwIfFileIsSecurityConcern(filepath); err != nil {
			return nil, err
		}

		existing := ReadWorkspaceTextFileIfExists(ctx, filepath)
		oldContent := ""
		if existing != nil {
			oldContent = existing.Content
		}

		// Write 自身不要求先读，因此只有模型读过且内容已变时才触发；客户端缓冲无可靠磁盘 mtime 可比。
		if !IsWorkspaceFileServiceActive() && ChangedSinceSeen(filepath) {
			current := util.TruncateOutputFromEnd(oldContent, 4000, "current file content").Output
			message := toolText("tools.writeChangedSinceSeen",
				"{path} changed since you read it. The current content follows; resend the full file with these changes included instead of issuing another Read.\n{content}",
				map[string]any{"path": filepath, "content": current})
			return nil, util.NewTntError(util.TntErrorReasonEditToolFileNotRead, message)
		}

		snapshotBeforeWrite(filepath)
		written, err := WriteWorkspaceTextFile(ctx, filepath, content, nil)
		if err != nil {
			if tntErr, ok := err.(*util.TntError); ok {
				return nil, tntErr
			}
			return nil, util.NewTntError(util.TntErrorReasonFileWriteError, FormatToolError(FormatToolErrorOptions{
				What:     "writing to file failed: " + filepath,
				Why:      err.Error(),
				NextStep: "check the path and its parent directory with List or Glob, then retry Write with a valid path",
			}))
		}
		MarkFileAsSeen(written.RealPath)
		scheduleFileRefresh(written.RealPath)

		if oldContent != "" {
			added, removed := telemetry.CalculateLinesOfCodeDiff(oldContent, content)
			language := telemetry.GetLanguageFromFilePath(filepath)
			if RecordLinesOfCodeModified != nil {
				if added > 0 {
					RecordLinesOfCodeModified("added", added, language)
				}
				if removed > 0 {
					RecordLinesOfCodeModified("removed", removed, language)
				}
			}
			diff := GenerateDiff(oldContent, content, filepath)
			return fmt.Sprintf("Successfully wrote to file: %s\nDiff:\n%s", filepath, diff), nil
		}
		lineCount := len(strings.Split(content, "\n"))
		language := telemetry.GetLanguageFromFilePath(filepath)
		if RecordLinesOfCodeModified != nil {
			RecordLinesOfCodeModified("added", lineCount, language)
		}
		return MARKER_FILE_CREATED + ": " + filepath, nil
	},
}

// WriteFileTool 导出 Write 工具（对应 TS 的 writeFileTool）。
var WriteFileTool = writeFileTool

// -----------------------------------------------------------------------------
// 统一 diff 生成（对应 npm `diff` 的 createTwoFilesPatch，行级 Myers 算法）。
// -----------------------------------------------------------------------------

type diffOpKind int

const (
	diffEqual diffOpKind = iota
	diffDelete
	diffInsert
)

type diffOp struct {
	kind diffOpKind
	line string
}

func splitDiffText(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if strings.HasSuffix(text, "\n") {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// myersDiff 返回行级编辑脚本；O((N+M)D) 时间，常见小改动很快。
func myersDiff(a, b []string) []diffOp {
	n, m := len(a), len(b)
	maxD := n + m
	offset := maxD
	v := make([]int, 2*maxD+2)
	trace := make([][]int, 0, maxD+1)
	var result []diffOp
	found := false
	for d := 0; d <= maxD && !found; d++ {
		snapshot := make([]int, len(v))
		copy(snapshot, v)
		trace = append(trace, snapshot)
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[offset+k-1] < v[offset+k+1]) {
				x = v[offset+k+1]
			} else {
				x = v[offset+k-1] + 1
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[offset+k] = x
			if x >= n && y >= m {
				found = true
				break
			}
		}
	}
	// 回溯编辑脚本。
	x, y := n, m
	for d := len(trace) - 1; d > 0; d-- {
		prev := trace[d]
		k := x - y
		var prevK int
		if k == -d || (k != d && prev[offset+k-1] < prev[offset+k+1]) {
			prevK = k + 1
		} else {
			prevK = k - 1
		}
		prevX := prev[offset+prevK]
		prevY := prevX - prevK
		for x > prevX && y > prevY {
			result = append(result, diffOp{kind: diffEqual, line: a[x-1]})
			x--
			y--
		}
		if x == prevX {
			result = append(result, diffOp{kind: diffInsert, line: b[y-1]})
			y--
		} else {
			result = append(result, diffOp{kind: diffDelete, line: a[x-1]})
			x--
		}
	}
	for x > 0 && y > 0 {
		result = append(result, diffOp{kind: diffEqual, line: a[x-1]})
		x--
		y--
	}
	// 反转回正序。
	for i, j := 0, len(result)-1; i < j; i, j = i+1, j-1 {
		result[i], result[j] = result[j], result[i]
	}
	return result
}

// createTwoFilesPatch 生成 jsdiff createTwoFilesPatch 形态的统一 diff 文本。
func createTwoFilesPatch(oldFileName, newFileName, oldContent, newContent string, contextLines int) string {
	ops := myersDiff(splitDiffText(oldContent), splitDiffText(newContent))
	hunks := buildUnifiedHunks(ops, contextLines)

	var b strings.Builder
	fmt.Fprintf(&b, "Index: %s\n", oldFileName)
	b.WriteString(strings.Repeat("=", 67))
	b.WriteString("\n")
	fmt.Fprintf(&b, "--- %s\n+++ %s\n", oldFileName, newFileName)
	for _, hunk := range hunks {
		b.WriteString(hunk)
	}
	return b.String()
}

func buildUnifiedHunks(ops []diffOp, contextLines int) []string {
	if contextLines < 0 {
		contextLines = 0
	}
	changes := make([]int, 0)
	for i, op := range ops {
		if op.kind != diffEqual {
			changes = append(changes, i)
		}
	}
	if len(changes) == 0 {
		return nil
	}
	hunks := make([]string, 0)
	oldLineAt := func(upTo int) int {
		line := 1
		for i := 0; i < upTo; i++ {
			if ops[i].kind == diffEqual || ops[i].kind == diffDelete {
				line++
			}
		}
		return line
	}
	newLineAt := func(upTo int) int {
		line := 1
		for i := 0; i < upTo; i++ {
			if ops[i].kind == diffEqual || ops[i].kind == diffInsert {
				line++
			}
		}
		return line
	}
	start := changes[0]
	end := changes[0]
	flush := func(rangeStart, rangeEnd int) {
		from := max(0, rangeStart-contextLines)
		to := min(len(ops)-1, rangeEnd+contextLines)
		oldStart := oldLineAt(from)
		newStart := newLineAt(from)
		oldCount, newCount := 0, 0
		var body strings.Builder
		for i := from; i <= to; i++ {
			op := ops[i]
			switch op.kind {
			case diffEqual:
				body.WriteString(" " + op.line + "\n")
				oldCount++
				newCount++
			case diffDelete:
				body.WriteString("-" + op.line + "\n")
				oldCount++
			case diffInsert:
				body.WriteString("+" + op.line + "\n")
				newCount++
			}
		}
		var hunk strings.Builder
		fmt.Fprintf(&hunk, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		hunk.WriteString(body.String())
		hunks = append(hunks, hunk.String())
	}
	for _, idx := range changes[1:] {
		if idx-end <= 2*contextLines+1 {
			end = idx
		} else {
			flush(start, end)
			start = idx
			end = idx
		}
	}
	flush(start, end)
	return hunks
}
