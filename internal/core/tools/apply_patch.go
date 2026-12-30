// 文件用途：ApplyPatch 工具：一次调用应用跨多文件的 git 风格补丁；
// 先整体解析并规划，任何文件/ hunk 无法应用则不写任何文件。
//
// 来源：core/tools/applyPatch.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PatchHunk 是补丁中的一个 hunk。
type PatchHunk struct {
	Context string
	Remove  []string
	Add     []string
}

// PatchedFile 是补丁里描述的一个文件段。
type PatchedFile struct {
	Kind  string // "add" | "update" | "delete"
	Path  string
	Added []string
	Hunks []PatchHunk
}

type patchFormatError struct{ Message string }

func (e *patchFormatError) Error() string { return e.Message }

func patchFail(message string) error {
	return &patchFormatError{Message: message}
}

func hunkFailure(filePath string, current []string, anchor, reason string) error {
	return patchFail(i18n.T("tools.patchRebaseFailed", map[string]any{
		"reason":  reason,
		"context": describeSearchFailure(strings.Join(current, "\n"), anchor),
	}))
}

func readPatchSection(lines []string, start int) ([]string, int) {
	body := make([]string, 0)
	index := start
	for index < len(lines) &&
		!strings.HasPrefix(lines[index], "*** Update File:") &&
		!strings.HasPrefix(lines[index], "*** Add File:") &&
		!strings.HasPrefix(lines[index], "*** Delete File:") &&
		!strings.HasPrefix(lines[index], "*** End Patch") {
		body = append(body, lines[index])
		index++
	}
	return body, index
}

func parseUpdateBody(body []string) ([]PatchHunk, error) {
	hunks := make([]PatchHunk, 0)
	current := PatchHunk{Remove: []string{}, Add: []string{}}
	opened := false
	for _, line := range body {
		if strings.HasPrefix(line, "@@") {
			if opened {
				hunks = append(hunks, current)
			}
			trimmed := strings.TrimSpace(line[2:])
			current = PatchHunk{Context: trimmed, Remove: []string{}, Add: []string{}}
			opened = true
			continue
		}
		if strings.HasPrefix(line, "-") {
			opened = true
			current.Remove = append(current.Remove, line[1:])
			continue
		}
		if strings.HasPrefix(line, "+") {
			opened = true
			current.Add = append(current.Add, line[1:])
			continue
		}
		if strings.TrimSpace(line) != "" {
			if current.Context == "" {
				current.Context = line
			} else {
				return nil, patchFail(fmt.Sprintf("unrecognized line in an Update File section: %s", line))
			}
		}
	}
	if opened {
		hunks = append(hunks, current)
	}
	return hunks, nil
}

// ParseApplyPatch 把补丁文本解析为文件段列表。
func ParseApplyPatch(patch string) ([]PatchedFile, error) {
	lines := strings.Split(patch, "\n")
	foundBegin := false
	for _, line := range lines {
		if strings.TrimSpace(line) == "*** Begin Patch" {
			foundBegin = true
			break
		}
	}
	if !foundBegin {
		return nil, patchFail("the patch does not start with '*** Begin Patch'")
	}
	files := make([]PatchedFile, 0)
	index := 0
	for index < len(lines) {
		line := lines[index]
		if strings.HasPrefix(line, "*** Update File:") ||
			strings.HasPrefix(line, "*** Add File:") ||
			strings.HasPrefix(line, "*** Delete File:") {
			kind := "update"
			if strings.HasPrefix(line, "*** Add") {
				kind = "add"
			} else if strings.HasPrefix(line, "*** Delete") {
				kind = "delete"
			}
			target := strings.TrimSpace(line[strings.Index(line, ":")+1:])
			if target == "" {
				return nil, patchFail(fmt.Sprintf("a %s section names no file", kind))
			}
			body, next := readPatchSection(lines, index+1)
			if kind == "delete" {
				files = append(files, PatchedFile{Kind: kind, Path: target})
			} else if kind == "add" {
				added := make([]string, 0)
				for _, entry := range body {
					if strings.HasPrefix(entry, "+") {
						added = append(added, entry)
					}
				}
				files = append(files, PatchedFile{Kind: kind, Path: target, Added: added})
			} else {
				hunks, err := parseUpdateBody(body)
				if err != nil {
					return nil, err
				}
				files = append(files, PatchedFile{Kind: kind, Path: target, Hunks: hunks})
			}
			index = next
			continue
		}
		index++
	}
	if len(files) == 0 {
		return nil, patchFail("the patch names no files")
	}
	return files, nil
}

// ApplyHunks 计算 hunk 应用后的文件行。
func ApplyHunks(filePath string, original []string, hunks []PatchHunk) ([]string, error) {
	result := append([]string(nil), original...)
	for _, hunk := range hunks {
		if len(hunk.Remove) == 0 {
			if hunk.Context == "" {
				result = append(result, hunk.Add...)
				continue
			}
			contextMatches := make([]int, 0)
			for index, line := range result {
				if strings.Contains(line, hunk.Context) {
					contextMatches = append(contextMatches, index)
				}
			}
			if len(contextMatches) == 0 {
				return nil, hunkFailure(filePath, result, hunk.Context,
					fmt.Sprintf("%s: no line matches the context '%s' - nothing was changed in this file", filePath, hunk.Context))
			}
			if len(contextMatches) > 1 {
				return nil, hunkFailure(filePath, result, hunk.Context,
					fmt.Sprintf("%s: the context '%s' matches %d lines (%s), so where to insert is ambiguous - nothing was changed in this file. Quote a longer, unique context line.",
						filePath, hunk.Context, len(contextMatches), joinLineNumbers(contextMatches, 10)))
			}
			insertAt := contextMatches[0] + 1
			tail := append([]string(nil), result[insertAt:]...)
			result = append(result[:insertAt], append(append([]string(nil), hunk.Add...), tail...)...)
			continue
		}

		matches := findSequences(result, hunk.Remove)
		if len(matches) == 0 {
			return nil, hunkFailure(filePath, result, hunk.Remove[0],
				fmt.Sprintf("%s: the lines to remove were not found, starting at '%s' - nothing was changed in this file", filePath, hunk.Remove[0]))
		}
		if len(matches) > 1 {
			return nil, hunkFailure(filePath, result, hunk.Remove[0],
				fmt.Sprintf("%s: the lines to remove match %d places (starting at lines %s), so which one to replace is ambiguous - nothing was changed in this file. Include more surrounding lines in the hunk to make it unique.",
					filePath, len(matches), joinLineNumbers(matches, 10)))
		}
		start := matches[0]
		end := start + len(hunk.Remove)
		replacement := append([]string(nil), hunk.Add...)
		next := make([]string, 0, len(result)-len(hunk.Remove)+len(replacement))
		next = append(next, result[:start]...)
		next = append(next, replacement...)
		next = append(next, result[end:]...)
		result = next
	}
	return result, nil
}

func joinLineNumbers(matches []int, limit int) string {
	if len(matches) > limit {
		matches = matches[:limit]
	}
	parts := make([]string, 0, len(matches))
	for _, index := range matches {
		parts = append(parts, fmt.Sprintf("%d", index+1))
	}
	return strings.Join(parts, ", ")
}

func findSequences(haystack, needle []string) []int {
	matches := make([]int, 0)
	if len(needle) == 0 {
		return matches
	}
	for start := 0; start+len(needle) <= len(haystack); start++ {
		ok := true
		for offset, line := range needle {
			if haystack[start+offset] != line {
				ok = false
				break
			}
		}
		if ok {
			matches = append(matches, start)
		}
	}
	return matches
}

func describePatchedFiles(files []PatchedFile) string {
	parts := make([]string, 0, len(files))
	for _, file := range files {
		parts = append(parts, fmt.Sprintf("%s %s", file.Kind, file.Path))
	}
	return strings.Join(parts, ", ")
}

func checkedPatchTargets(files []PatchedFile) ([]string, error) {
	targets := make([]string, 0, len(files))
	for _, file := range files {
		resolved := resolveWithinWorkspace(file.Path)
		if resolved == nil || !isWithinWorkspace(*resolved, "") {
			return nil, errors.New(i18n.T("tools.patchOutsideWorkspace", map[string]any{"path": file.Path}))
		}
		targets = append(targets, *resolved)
	}
	return targets, nil
}

type plannedWrite struct {
	kind         string
	path         string
	content      string
	hasContent   bool
	addedLines   int
	removedLines int
}

func planPatchWrites(files []PatchedFile) ([]plannedWrite, error) {
	planned := make([]plannedWrite, 0, len(files))
	for _, file := range files {
		resolved := resolveWithinWorkspace(file.Path)
		if resolved == nil {
			return nil, patchFail(fmt.Sprintf("%s: is outside the workspace", file.Path))
		}
		target := *resolved
		if file.Kind == "delete" {
			if _, err := os.Stat(target); err != nil {
				return nil, patchFail(fmt.Sprintf("%s: there is no file to delete", file.Path))
			}
			existing := ReadWorkspaceTextFileIfExists(context.Background(), target)
			removedLines := 0
			if existing != nil {
				removedLines = len(strings.Split(existing.Content, "\n"))
			}
			planned = append(planned, plannedWrite{kind: "delete", path: target, removedLines: removedLines})
			continue
		}
		if file.Kind == "add" {
			if ReadWorkspaceTextFileIfExists(context.Background(), target) != nil {
				return nil, patchFail(fmt.Sprintf("%s: already exists, so an Add File section would overwrite it", file.Path))
			}
			var b strings.Builder
			for _, line := range file.Added {
				b.WriteString(line[1:])
				b.WriteByte('\n')
			}
			planned = append(planned, plannedWrite{
				kind:       "add",
				path:       target,
				content:    b.String(),
				hasContent: true,
				addedLines: len(file.Added),
			})
			continue
		}
		read := ReadWorkspaceTextFileIfExists(context.Background(), target)
		if read == nil {
			return nil, patchFail(fmt.Sprintf("%s: does not exist, so an Update File section has nothing to change", file.Path))
		}
		current := strings.Split(read.Content, "\n")
		updated, err := ApplyHunks(file.Path, current, file.Hunks)
		if err != nil {
			return nil, err
		}
		addedLines := 0
		removedLines := 0
		for _, hunk := range file.Hunks {
			addedLines += len(hunk.Add)
			removedLines += len(hunk.Remove)
		}
		planned = append(planned, plannedWrite{
			kind:         "update",
			path:         target,
			content:      strings.Join(updated, "\n"),
			hasContent:   true,
			addedLines:   addedLines,
			removedLines: removedLines,
		})
	}
	return planned, nil
}

// ApplyPatchTool 是 ApplyPatch 工具定义。
var ApplyPatchTool = &Tool{
	Name:        "ApplyPatch",
	DisplayName: "Apply Patch",
	Description: `Apply a patch that changes several files in one step, in the shape git apply reads. One call covers the whole change and is approved once, and nothing is written unless every file and every hunk can be applied.

*** Begin Patch
*** Add File: src/new.ts
+export const value = 1;
*** Update File: src/old.ts
@@ const legacy = 0;
-const legacy = 0;
+const legacy = 1;
*** Delete File: src/gone.ts
*** End Patch

A '@@' line names surrounding context. Lines starting with '-' must be found in the file and are replaced by the '+' lines that follow them; '+' lines with no '-' lines are inserted after the context, or appended when there is none. A hunk must match exactly once: lines to remove (or an insertion context) that match several places fail with the candidate line numbers rather than applying to the first. When a hunk cannot be located the result names it, includes the current context and no file is touched. Paths stay inside the workspace, an Add never overwrites, and approved hunks are replayed against the current file contents.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"patch"},
		Properties: map[string]ParameterSchema{
			"patch": {
				Type:        "string",
				Description: "The whole patch, from '*** Begin Patch' to '*** End Patch'",
			},
		},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Preprocess: func(args map[string]any) (PreprocessToolCallResult, error) {
		restored, err := util.RestoreRedactedSecretsForWrite(args)
		if err == nil {
			if m, ok := restored.(map[string]any); ok {
				args = m
			}
		}
		raw := ""
		if v, ok := args["patch"].(string); ok {
			raw = v
		}
		files, parseErr := ParseApplyPatch(raw)
		if parseErr == nil {
			_, parseErr = checkedPatchTargets(files)
		}
		if parseErr != nil {
			return PreprocessToolCallResult{}, errors.New(formatToolError(
				i18n.T("tools.couldNotReadPatch", map[string]any{"message": parseErr.Error()}),
				"the patch is checked whole before approval, so a malformed or out-of-workspace section refuses the call rather than half of it",
				"fix the section named above - paths inside the workspace, one '*** Add/Update/Delete File:' section per file - and resend the whole patch",
			))
		}
		plural := "s"
		if len(files) == 1 {
			plural = ""
		}
		content := fmt.Sprintf("Will apply a patch to %d file%s: %s", len(files), plural, describePatchedFiles(files))
		return PreprocessToolCallResult{
			Args:    map[string]any{"patch": raw},
			Preview: []ToolCallPreview{{Type: "text", Content: content}},
		}, nil
	},
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		restored, restoreErr := util.RestoreRedactedSecretsForWrite(args)
		if restoreErr == nil {
			if m, ok := restored.(map[string]any); ok {
				args = m
			}
		}
		patchText, _ := args["patch"].(string)
		files, parseErr := ParseApplyPatch(patchText)
		var planned []plannedWrite
		if parseErr == nil {
			_, parseErr = checkedPatchTargets(files)
		}
		if parseErr == nil {
			planned, parseErr = planPatchWrites(files)
		}
		if parseErr != nil {
			return nil, errors.New(formatToolError(
				"the patch was not applied; no file was changed",
				parseErr.Error(),
				"read the file(s) named above as they are now, then send a fresh patch against that content",
			))
		}
		done := make([]string, 0, len(planned))
		for _, entry := range planned {
			if entry.kind == "delete" {
				snapshotBeforeWrite(entry.path)
				if err := os.Remove(entry.path); err != nil {
					return nil, err
				}
				markFileAsSeen(entry.path)
				scheduleFileRefresh(entry.path)
				done = append(done, fmt.Sprintf("deleted %s (-%d lines)", entry.path, entry.removedLines))
				continue
			}
			snapshotBeforeWrite(entry.path)
			if _, err := WriteWorkspaceTextFile(context.Background(), entry.path, entry.content, &WorkspaceWriteOptions{CreateParent: true}); err != nil {
				return nil, err
			}
			markFileAsSeen(entry.path)
			scheduleFileRefresh(entry.path)
			action := "updated"
			if entry.kind == "add" {
				action = "created"
			}
			done = append(done, fmt.Sprintf("%s %s (+%d -%d lines)", action, entry.path, entry.addedLines, entry.removedLines))
		}
		lines := make([]string, 0, len(done))
		for _, line := range done {
			lines = append(lines, "- "+line)
		}
		return "Patch applied:\n" + strings.Join(lines, "\n"), nil
	},
}
