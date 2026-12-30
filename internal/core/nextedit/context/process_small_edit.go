// 文件用途：小编辑结算后的入口：把本次 diff 加入 next-edit 上下文并异步记录 next-edit 数据。
// 来源：core/nextEdit/context/processSmallEdit.ts
package context

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/autocomplete"
	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	nextedit "github.com/linanwanttodo/TNT/internal/core/nextedit"
)

// SmallEditContextData 是最近一次给小编辑的上下文（TS 里存在 EditAggregator.latestContextData 的普通对象）。
type SmallEditContextData struct {
	ConfigHandler          *config.ConfigHandler
	GetDefsFromLspFunction autocomplete.GetLspDefinitionsFunction
	RecentlyEditedRanges   []autocompleteutil.RecentlyEditedRange
	RecentlyVisitedRanges  []autocompleteutil.AutocompleteCodeSnippet
	WorkspaceDir           string
}

// ProcessSmallEdit 处理一次已结算的小编辑。
func ProcessSmallEdit(
	ctx context.Context,
	beforeAfterdiff BeforeAfterDiff,
	cursorPosBeforeEdit core.Position,
	cursorPosAfterPrevEdit core.Position,
	configHandler *config.ConfigHandler,
	getDefsFromLspFunction autocomplete.GetLspDefinitionsFunction,
	ide core.IDE,
) {
	// 从最近一次消息里取上下文数据；没有就用调用方给的参数。
	currentData := &SmallEditContextData{
		ConfigHandler:          configHandler,
		GetDefsFromLspFunction: getDefsFromLspFunction,
		RecentlyEditedRanges:   []autocompleteutil.RecentlyEditedRange{},
		RecentlyVisitedRanges:  []autocompleteutil.AutocompleteCodeSnippet{},
	}
	if aggregator := GetEditAggregatorInstance(nil, nil); aggregator.LatestContextData != nil {
		if data, ok := aggregator.LatestContextData.(*SmallEditContextData); ok && data != nil {
			currentData = data
		}
	}

	if !indexing.IsSecurityConcern(beforeAfterdiff.FilePath) {
		nextedit.GetNextEditProviderInstance().AddDiffToContext(CreateDiff(CreateDiffArgs{
			BeforeContent: beforeAfterdiff.BeforeContent,
			AfterContent:  beforeAfterdiff.AfterContent,
			FilePath:      beforeAfterdiff.FilePath,
			DiffType:      DiffFormatTypeUnified,
			ContextLines:  3, // 注意：该值会随实验调整
			WorkspaceDir:  currentData.WorkspaceDir,
		}))
	}

	go func() {
		_ = ProcessNextEditData(ctx, ProcessNextEditDataParams{
			FilePath:               beforeAfterdiff.FilePath,
			BeforeContent:          beforeAfterdiff.BeforeContent,
			AfterContent:           beforeAfterdiff.AfterContent,
			CursorPosBeforeEdit:    cursorPosBeforeEdit,
			CursorPosAfterPrevEdit: cursorPosAfterPrevEdit,
			IDE:                    ide,
			ConfigHandler:          currentData.ConfigHandler,
			GetDefinitionsFromLsp:  currentData.GetDefsFromLspFunction,
			RecentlyEditedRanges:   currentData.RecentlyEditedRanges,
			RecentlyVisitedRanges:  currentData.RecentlyVisitedRanges,
			WorkspaceDir:           currentData.WorkspaceDir,
		})
	}()
}
