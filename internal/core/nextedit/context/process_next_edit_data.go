// 文件用途：一次小编辑发生后，取自动补全上下文、记录带历史的 dev-data，并把本次编辑的 unified diff 存入 LRU 历史。
// 来源：core/nextEdit/context/processNextEditData.ts
package context

import (
	"context"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/data"
	nextedit "github.com/linanwanttodo/TNT/internal/core/nextedit"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ProcessNextEditDataParams 是 ProcessNextEditData 的参数。
type ProcessNextEditDataParams struct {
	FilePath               string
	BeforeContent          string
	AfterContent           string
	CursorPosBeforeEdit    core.Position
	CursorPosAfterPrevEdit core.Position
	IDE                    core.IDE
	ConfigHandler          *config.ConfigHandler
	GetDefinitionsFromLsp  autocomplete.GetLspDefinitionsFunction
	RecentlyEditedRanges   []autocompleteutil.RecentlyEditedRange
	RecentlyVisitedRanges  []autocompleteutil.AutocompleteCodeSnippet
	WorkspaceDir           string
	ModelNameOrInstance    string
}

type filenameAndDiff struct {
	Filename string `json:"filename"`
	Diff     string `json:"diff"`
}

var leadingSlashBackslashRe = regexp.MustCompile(`^[/\\]`)

// ProcessNextEditData 记录一次 next-edit 的上下文与编辑历史。
func ProcessNextEditData(ctx context.Context, params ProcessNextEditDataParams) error {
	result := params.ConfigHandler.LoadConfig(ctx)
	var cfg *core.TntConfig
	if result.Config != nil {
		cfg = result.Config
	}

	var configuredModel core.ILLM
	var autocompleteModel core.ILLM
	if cfg != nil {
		configuredModel = cfg.SelectedModelByRole["autocomplete"]
	}
	if params.ModelNameOrInstance != "" && cfg != nil {
		for _, candidate := range cfg.ModelsByRole["autocomplete"] {
			if llmTitleOf(candidate) == params.ModelNameOrInstance || llmModelNameOf(candidate) == params.ModelNameOrInstance {
				autocompleteModel = candidate
				break
			}
		}
		if autocompleteModel == nil {
			autocompleteModel = configuredModel
		}
	} else {
		autocompleteModel = configuredModel
	}

	modelName := params.ModelNameOrInstance
	if autocompleteModel != nil && llmModelNameOf(autocompleteModel) != "" {
		modelName = llmModelNameOf(autocompleteModel)
	}
	modelProvider := ""
	if autocompleteModel != nil {
		modelProvider = autocompleteModel.ProviderName()
	}

	maxPromptTokens := util.DefaultAutocompleteOpts.MaxPromptTokens
	if cfg != nil && cfg.TabAutocompleteOptions != nil && cfg.TabAutocompleteOptions.MaxPromptTokens != 0 {
		maxPromptTokens = cfg.TabAutocompleteOptions.MaxPromptTokens
	}
	// shortcut: ILLM 接口没有暴露 autocompleteOptions，模型级 maxPromptTokens 暂不上浮，升级点在 batch 06 对齐 LLM 字段后。

	var autocompleteModelArg any
	if autocompleteModel != nil {
		autocompleteModelArg = autocompleteModel
	} else {
		autocompleteModelArg = modelName
	}

	autocompleteContext, err := GetAutocompleteContext(
		ctx,
		params.FilePath,
		params.CursorPosBeforeEdit,
		params.IDE,
		params.ConfigHandler,
		params.GetDefinitionsFromLsp,
		params.RecentlyEditedRanges,
		params.RecentlyVisitedRanges,
		maxPromptTokens,
		params.BeforeContent,
		autocompleteModelArg,
	)
	if err != nil {
		return err
	}

	nextedit.GetNextEditProviderInstance().AddAutocompleteContext(autocompleteContext)

	filenamesAndDiffs := make([]filenameAndDiff, 0)

	timestamp := time.Now().UnixMilli()
	prevEdits := GetPrevEditsDescending() // 从新到旧
	if len(prevEdits) > 0 {
		// 上次编辑在 10 分钟前或换了 workspace，就忘掉这些历史。
		if timestamp-prevEdits[0].Timestamp >= 1000*60*10 ||
			params.WorkspaceDir != prevEdits[0].WorkspaceUri {
			PrevEditCache.Clear()
			prevEdits = nil
		}

		for _, edit := range prevEdits {
			filename := leadingSlashBackslashRe.ReplaceAllString(strings.Replace(edit.FileUri, edit.WorkspaceUri, "", 1), "")
			parts := strings.Split(edit.Unidiff, "\n")
			diffText := ""
			if len(parts) > 4 {
				diffText = strings.Join(parts[4:], "\n")
			}
			filenamesAndDiffs = append(filenamesAndDiffs, filenameAndDiff{Filename: filename, Diff: diffText})
		}
	}

	if len(filenamesAndDiffs) > 0 {
		previousEdits := make([]any, 0, len(filenamesAndDiffs))
		for _, item := range filenamesAndDiffs {
			previousEdits = append(previousEdits, map[string]any{"filename": item.Filename, "diff": item.Diff})
		}
		data.GetDataLoggerInstance().LogDevData(data.DevDataLogEvent{
			Name: "nextEditWithHistory",
			Data: map[string]any{
				"previousEdits":   previousEdits,
				"fileURI":         params.FilePath,
				"workspaceDirURI": params.WorkspaceDir,
				"beforeContent":   params.BeforeContent,
				"afterContent":    params.AfterContent,
				"beforeCursorPos": map[string]any{"line": params.CursorPosBeforeEdit.Line, "character": params.CursorPosBeforeEdit.Character},
				"afterCursorPos":  map[string]any{"line": params.CursorPosAfterPrevEdit.Line, "character": params.CursorPosAfterPrevEdit.Character},
				"context":         autocompleteContext,
				"modelProvider":   modelProvider,
				"modelName":       modelName,
				"modelTitle":      modelName,
			},
		})
	}

	thisEdit := PrevEdit{
		Unidiff: CreateDiff(CreateDiffArgs{
			BeforeContent: params.BeforeContent,
			AfterContent:  params.AfterContent,
			FilePath:      params.FilePath,
			DiffType:      DiffFormatTypeUnified,
			ContextLines:  25, // 多存上下文，供下游再裁剪
			WorkspaceDir:  params.WorkspaceDir,
		}),
		FileUri:      params.FilePath,
		WorkspaceUri: params.WorkspaceDir,
		Timestamp:    timestamp,
	}
	SetPrevEdit(thisEdit)
	return nil
}
