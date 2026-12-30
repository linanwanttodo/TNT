// 文件用途：next-edit provider 的公共基类：处理整文件/部分文件 diff 结果、构造 outcome、按 token 预算算可编辑区。
// 来源：core/nextEdit/providers/BaseNextEditProvider.ts
package providers

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/diff"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	nextedit "github.com/linanwanttodo/TNT/internal/core/nextedit"
	nexteditdiff "github.com/linanwanttodo/TNT/internal/core/nextedit/diff"
)

// BaseNextEditModelProvider 是模型专属 provider 的公共实现。
type BaseNextEditModelProvider struct {
	ModelName string
}

// NewBaseNextEditModelProvider 记录模型名。
func NewBaseNextEditModelProvider(modelName string) *BaseNextEditModelProvider {
	return &BaseNextEditModelProvider{ModelName: modelName}
}

// CreateNextEditOutcomeParams 是构造 outcome 的参数。
type CreateNextEditOutcomeParams struct {
	Helper                  *autocompleteutil.HelperVars
	StartTime               int64
	LLM                     core.ILLM
	PromptContent           string
	Completion              string
	FinalCursorPosition     core.Position
	EditableRegionStartLine int
	EditableRegionEndLine   int
	UserEdits               string
	UserExcerpts            string
	OriginalEditableRange   string
	CursorPosition          *core.Position
	CompletionID            string
	DiffLines               []core.DiffLine
	IDE                     core.IDE
}

// HandlePartialFileDiff 处理“模型只返回可编辑区新内容”的结果：直接按可编辑区计算最终光标位置。
func (b *BaseNextEditModelProvider) HandlePartialFileDiff(
	ctx context.Context,
	params nextedit.HandleDiffParams,
) (*nextedit.NextEditOutcome, error) {
	helper := params.Helper
	oldEditRangeSlice := strings.Join(
		sliceLines(helper.FileLines, params.EditableRegionStartLine, params.EditableRegionEndLine+1),
		"\n",
	)

	finalCursorPos := nexteditdiff.CalculateFinalCursorPosition(
		helper.Pos,
		params.EditableRegionStartLine,
		oldEditRangeSlice,
		params.NextCompletion,
	)

	return b.CreateNextEditOutcome(ctx, CreateNextEditOutcomeParams{
		Helper:                  helper,
		StartTime:               params.StartTime,
		LLM:                     params.LLM,
		PromptContent:           params.PromptMetadata.Prompt.Content,
		Completion:              params.NextCompletion,
		FinalCursorPosition:     finalCursorPos,
		EditableRegionStartLine: params.EditableRegionStartLine,
		EditableRegionEndLine:   params.EditableRegionEndLine,
		UserEdits:               params.PromptMetadata.UserEdits,
		UserExcerpts:            params.PromptMetadata.UserExcerpts,
		OriginalEditableRange:   oldEditRangeSlice,
		DiffLines:               []core.DiffLine{},
		IDE:                     params.IDE,
	})
}

// HandleFullFileDiff 处理整文件 diff 结果：按 hunk 分组，光标所在组作为结果，其余组进入预取队列。
func (b *BaseNextEditModelProvider) HandleFullFileDiff(
	ctx context.Context,
	params nextedit.HandleDiffParams,
) (*nextedit.NextEditOutcome, error) {
	helper := params.Helper
	fileSlice := strings.Join(
		sliceLines(helper.FileLines, params.EditableRegionStartLine, params.EditableRegionEndLine+1),
		"\n",
	)

	diffLines := diff.MyersDiff(fileSlice, params.NextCompletion)
	maxGroupSize := 5
	allGroups := nexteditdiff.GroupDiffLines(diffLines, params.EditableRegionStartLine, &maxGroupSize)
	diffGroups := make([]nexteditdiff.DiffGroup, 0, len(allGroups))
	for _, group := range allGroups {
		if !nextedit.IsWhitespaceOnlyDeletion(group.Lines) {
			diffGroups = append(diffGroups, group)
		}
	}

	currentLine := helper.Pos.Line
	prefetchQueue := nextedit.GetPrefetchQueueInstance(3)

	cursorLocalDiffGroup := b.processDiffGroups(ctx, params, diffGroups, currentLine, prefetchQueue)

	if cursorLocalDiffGroup != nil {
		return b.createOutcomeFromDiffGroup(ctx, params, *cursorLocalDiffGroup, helper.Input.CompletionID, true)
	}
	return nil, nil
}

// processDiffGroups 找出包含光标的 diff 组，其余组交给预取队列。
func (b *BaseNextEditModelProvider) processDiffGroups(
	ctx context.Context,
	params nextedit.HandleDiffParams,
	diffGroups []nexteditdiff.DiffGroup,
	currentLine int,
	prefetchQueue *nextedit.PrefetchQueue,
) *nexteditdiff.DiffGroup {
	var cursorGroup *nexteditdiff.DiffGroup

	for i := range diffGroups {
		group := diffGroups[i]
		if currentLine >= group.StartLine && currentLine <= group.EndLine {
			copied := group
			cursorGroup = &copied
		} else {
			b.addDiffGroupToPrefetchQueue(ctx, params, group, prefetchQueue)
		}
	}
	return cursorGroup
}

// addDiffGroupToPrefetchQueue 把非光标所在的 diff 组生成为带新 ID 的预取项。
func (b *BaseNextEditModelProvider) addDiffGroupToPrefetchQueue(
	ctx context.Context,
	params nextedit.HandleDiffParams,
	group nexteditdiff.DiffGroup,
	prefetchQueue *nextedit.PrefetchQueue,
) {
	helper := params.Helper
	groupContent := joinedLinesOfType(group.Lines, "old")

	lastLineLength := 0
	if len(group.Lines) > 0 {
		lastLineLength = len([]rune(group.Lines[len(group.Lines)-1].Line))
	}
	rangeInFile := core.RangeInFile{
		Filepath: helper.Filepath,
		Range: core.Range{
			Start: core.Position{Line: group.StartLine, Character: 0},
			End:   core.Position{Line: group.EndLine, Character: lastLineLength},
		},
	}

	originalContent := joinedLinesOfType(group.Lines, "new")

	groupOutcome, err := b.CreateNextEditOutcome(ctx, CreateNextEditOutcomeParams{
		Helper:                  helper,
		StartTime:               params.StartTime,
		LLM:                     params.LLM,
		PromptContent:           params.PromptMetadata.Prompt.Content,
		Completion:              groupContent,
		FinalCursorPosition:     core.Position{Line: group.EndLine, Character: lastLineLength},
		EditableRegionStartLine: group.StartLine,
		EditableRegionEndLine:   group.EndLine,
		UserEdits:               params.PromptMetadata.UserEdits,
		UserExcerpts:            params.PromptMetadata.UserExcerpts,
		OriginalEditableRange:   originalContent,
		CursorPosition:          &core.Position{Line: group.StartLine, Character: 0},
		CompletionID:            uuid.NewString(),
		DiffLines:               group.Lines,
		IDE:                     params.IDE,
	})
	if err != nil {
		return
	}
	prefetchQueue.EnqueueProcessed(nextedit.ProcessedItem{Location: rangeInFile, Outcome: *groupOutcome})
}

// createOutcomeFromDiffGroup 为光标所在的 diff 组构造 outcome。
func (b *BaseNextEditModelProvider) createOutcomeFromDiffGroup(
	ctx context.Context,
	params nextedit.HandleDiffParams,
	diffGroup nexteditdiff.DiffGroup,
	completionID string,
	isCurrentCursorGroup bool,
) (*nextedit.NextEditOutcome, error) {
	helper := params.Helper
	groupContent := joinedLinesOfType(diffGroup.Lines, "old")
	originalContent := joinedLinesOfType(diffGroup.Lines, "new")

	cursorPos := core.Position{Line: diffGroup.StartLine, Character: 0}
	if isCurrentCursorGroup {
		cursorPos = helper.Pos
	}

	finalCursorPos := nexteditdiff.CalculateFinalCursorPosition(
		cursorPos,
		diffGroup.StartLine,
		originalContent,
		groupContent,
	)

	return b.CreateNextEditOutcome(ctx, CreateNextEditOutcomeParams{
		Helper:                  helper,
		StartTime:               params.StartTime,
		LLM:                     params.LLM,
		PromptContent:           params.PromptMetadata.Prompt.Content,
		Completion:              groupContent,
		FinalCursorPosition:     finalCursorPos,
		EditableRegionStartLine: diffGroup.StartLine,
		EditableRegionEndLine:   diffGroup.EndLine,
		UserEdits:               params.PromptMetadata.UserEdits,
		UserExcerpts:            params.PromptMetadata.UserExcerpts,
		OriginalEditableRange:   originalContent,
		CursorPosition:          &cursorPos,
		CompletionID:            completionID,
		DiffLines:               diffGroup.Lines,
		IDE:                     params.IDE,
	})
}

// CreateNextEditOutcome 汇总一次补全的 outcome（含模型、仓库、唯一 ID、选项展开）。
func (b *BaseNextEditModelProvider) CreateNextEditOutcome(
	ctx context.Context,
	outcomeCtx CreateNextEditOutcomeParams,
) (*nextedit.NextEditOutcome, error) {
	helper := outcomeCtx.Helper

	completionID := outcomeCtx.CompletionID
	if completionID == "" {
		completionID = helper.Input.CompletionID
	}
	cursorPosition := helper.Pos
	if outcomeCtx.CursorPosition != nil {
		cursorPosition = *outcomeCtx.CursorPosition
	}
	workspaceDirURI := filepath.Dir(helper.Filepath)
	if len(helper.WorkspaceUris) > 0 {
		workspaceDirURI = helper.WorkspaceUris[0]
	}

	gitRepo := ""
	if repo, err := outcomeCtx.IDE.GetRepoName(ctx, helper.Filepath); err == nil {
		gitRepo = repo
	}
	uniqueID := ""
	if id, err := outcomeCtx.IDE.GetUniqueID(ctx); err == nil {
		uniqueID = id
	}

	outcome := &nextedit.NextEditOutcome{
		Elapsed:                 nowMillis() - outcomeCtx.StartTime,
		ModelProvider:           outcomeCtx.LLM.UnderlyingProviderName(),
		ModelName:               llmModelName(outcomeCtx.LLM),
		CompletionOptions:       nil,
		CompletionID:            completionID,
		GitRepo:                 gitRepo,
		UniqueID:                uniqueID,
		RequestID:               llmLastRequestID(outcomeCtx.LLM),
		Timestamp:               nowMillis(),
		FileURI:                 helper.Filepath,
		WorkspaceDirURI:         workspaceDirURI,
		Prompt:                  outcomeCtx.PromptContent,
		UserEdits:               outcomeCtx.UserEdits,
		UserExcerpts:            outcomeCtx.UserExcerpts,
		OriginalEditableRange:   outcomeCtx.OriginalEditableRange,
		Completion:              outcomeCtx.Completion,
		CursorPosition:          cursorPosition,
		FinalCursorPosition:     outcomeCtx.FinalCursorPosition,
		EditableRegionStartLine: outcomeCtx.EditableRegionStartLine,
		EditableRegionEndLine:   outcomeCtx.EditableRegionEndLine,
		DiffLines:               outcomeCtx.DiffLines,
		TabAutocompleteOptions:  helper.Options,
	}
	return outcome, nil
}

// CalculateOptimalEditableRegion 从光标行向上下交替扩展，直到超过 maxTokens。
func (b *BaseNextEditModelProvider) CalculateOptimalEditableRegion(
	helper *autocompleteutil.HelperVars,
	maxTokens int,
	heuristic string,
) nextedit.EditableRegion {
	cursorLine := helper.Pos.Line
	fileLines := helper.FileLines

	editableRegionStartLine := cursorLine
	editableRegionEndLine := cursorLine

	if len(fileLines) == 0 {
		return nextedit.EditableRegion{}
	}
	if cursorLine >= len(fileLines) {
		cursorLine = len(fileLines) - 1
		editableRegionStartLine = cursorLine
		editableRegionEndLine = cursorLine
	}

	currentContent := fileLines[cursorLine]
	totalTokens := countTokensByHeuristic(currentContent, helper.ModelName, heuristic)

	addingAbove := true
	for totalTokens < maxTokens {
		addedLine := false
		if addingAbove {
			if editableRegionStartLine > 0 {
				editableRegionStartLine--
				lineContent := fileLines[editableRegionStartLine]
				totalTokens += countTokensByHeuristic(lineContent, helper.ModelName, heuristic)
				addedLine = true
			}
		} else {
			if editableRegionEndLine < len(fileLines)-1 {
				editableRegionEndLine++
				lineContent := fileLines[editableRegionEndLine]
				totalTokens += countTokensByHeuristic(lineContent, helper.ModelName, heuristic)
				addedLine = true
			}
		}

		if !addedLine {
			if editableRegionStartLine == 0 && editableRegionEndLine == len(fileLines)-1 {
				break
			}
			addingAbove = !addingAbove
			continue
		}

		if totalTokens > maxTokens {
			if addingAbove {
				editableRegionStartLine++
			} else {
				editableRegionEndLine--
			}
			break
		}

		addingAbove = !addingAbove
	}

	return nextedit.EditableRegion{
		EditableRegionStartLine: editableRegionStartLine,
		EditableRegionEndLine:   editableRegionEndLine,
	}
}

// ShouldInjectUniqueToken 默认不注入唯一 token。
func (b *BaseNextEditModelProvider) ShouldInjectUniqueToken() bool { return false }

// GetUniqueToken 默认没有唯一 token。
func (b *BaseNextEditModelProvider) GetUniqueToken() *string { return nil }

// countTokensByHeuristic 按 tokenizer 或“每 4 字符 1 token”估算行 token 数。
func countTokensByHeuristic(line, modelName, heuristic string) int {
	if heuristic == "tokenizer" {
		return llm.CountTokens(line, modelName)
	}
	return (len([]rune(line)) + 3) / 4
}

// joinedLinesOfType 拼接非 excludedType 的行（对应 TS 的 filter(l => l.type !== ...)）。
func joinedLinesOfType(lines []core.DiffLine, excludedType string) string {
	parts := make([]string, 0, len(lines))
	for _, line := range lines {
		if line.Type != excludedType {
			parts = append(parts, line.Line)
		}
	}
	return strings.Join(parts, "\n")
}

// sliceLines 等价于 JS 的 slice(start, end)（越界自动截断）。
func sliceLines(lines []string, start, end int) []string {
	if start < 0 {
		start = 0
	}
	if end > len(lines) {
		end = len(lines)
	}
	if start >= end {
		return nil
	}
	return lines[start:end]
}

// llmModelName 从 ILLM 上取模型名（读取配置层包装暴露的元信息）。
func llmModelName(l core.ILLM) string {
	if l == nil {
		return ""
	}
	if meta, ok := l.(interface{ ConfigModel() string }); ok {
		return meta.ConfigModel()
	}
	return ""
}

// llmTitle 从 ILLM 上取标题（用于日志与能力判断）。
func llmTitle(l core.ILLM) string {
	if l == nil {
		return ""
	}
	if meta, ok := l.(interface{ ConfigTitle() string }); ok {
		return meta.ConfigTitle()
	}
	return ""
}

// llmLastRequestID 取最近一次请求 ID。
// shortcut: core.ILLM 未暴露 requestId 字段，先返回空串；batch 06 给 ILLM 增加访问方法后补上。
func llmLastRequestID(l core.ILLM) string {
	return ""
}

// nowMillis 返回当前毫秒时间戳（对应 Date.now()）。
func nowMillis() int64 {
	return time.Now().UnixMilli()
}
