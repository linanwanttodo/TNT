// 编辑重放：预处理的改动在落盘前文件已被外部修改时，按原配方在当前内容上重放，
// 而不是用过期内容整体覆盖。
//
// 来源：core/tools/editRebase.ts
package tools

import (
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// 以下函数由 12 批次的 internal/core/edit/searchandreplace 提供；落盘后在此接线。
// shortcut: 搜索替换核心未落盘时返回明确错误，待 searchandreplace 包落盘后替换为直接调用。
var (
	validateSingleEditFn         func(oldString, newString, replaceAll any, index *int) (SingleEditRecipe, error)
	executeFindAndReplaceFn      func(fileContent, oldString, newString string, replaceAll bool, editIndex int) (string, error)
	validateMultiEditFn          func(edits []EditOperation) ([]EditOperation, error)
	executeMultiFindAndReplaceFn func(fileContent string, edits []EditOperation) (string, error)
)

func validateSingleEdit(oldString, newString, replaceAll any, index *int) (SingleEditRecipe, error) {
	if validateSingleEditFn == nil {
		return SingleEditRecipe{}, util.NewTntError(util.TntErrorReasonUnspecified, "validateSingleEdit is unavailable: the search-and-replace module has not been ported yet")
	}
	return validateSingleEditFn(oldString, newString, replaceAll, index)
}

func executeFindAndReplace(fileContent, oldString, newString string, replaceAll bool, editIndex int) (string, error) {
	if executeFindAndReplaceFn == nil {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, "executeFindAndReplace is unavailable: the search-and-replace module has not been ported yet")
	}
	return executeFindAndReplaceFn(fileContent, oldString, newString, replaceAll, editIndex)
}

func validateMultiEdit(edits []EditOperation) ([]EditOperation, error) {
	if validateMultiEditFn == nil {
		return nil, util.NewTntError(util.TntErrorReasonUnspecified, "validateMultiEdit is unavailable: the search-and-replace module has not been ported yet")
	}
	return validateMultiEditFn(edits)
}

func executeMultiFindAndReplace(fileContent string, edits []EditOperation) (string, error) {
	if executeMultiFindAndReplaceFn == nil {
		return "", util.NewTntError(util.TntErrorReasonUnspecified, "executeMultiFindAndReplace is unavailable: the search-and-replace module has not been ported yet")
	}
	return executeMultiFindAndReplaceFn(fileContent, edits)
}

func editRebaseUnavailable() error {
	return util.NewTntError(
		util.TntErrorReasonEditToolFileNotRead,
		i18n.T("tools.editRebaseUnavailable", nil),
	)
}

func editRebaseFailed(err error, currentContent, anchor string) error {
	reason := util.TntErrorReasonFileWriteError
	if tntErr, ok := err.(*util.TntError); ok {
		reason = tntErr.Reason
	}
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	return util.NewTntError(
		reason,
		i18n.T("tools.editRebaseFailed", map[string]any{
			"reason":  detail,
			"context": describeSearchFailure(currentContent, anchor),
		}),
	)
}

// rebaseSingleEdit 在当前内容上重放单次编辑；文件没变时直接返回计划内容。
func rebaseSingleEdit(plan RebasePlan) (string, error) {
	if plan.CurrentContent == plan.BaseContent {
		return plan.PlannedContent, nil
	}
	if plan.Recipe == nil {
		return "", editRebaseUnavailable()
	}
	validated, err := validateSingleEdit(plan.Recipe.OldString, plan.Recipe.NewString, plan.Recipe.ReplaceAll, nil)
	if err != nil {
		return "", editRebaseFailed(err, plan.CurrentContent, plan.Recipe.OldString)
	}
	result, err := executeFindAndReplace(
		plan.CurrentContent,
		validated.OldString,
		validated.NewString,
		validated.ReplaceAll,
		0,
	)
	if err != nil {
		return "", editRebaseFailed(err, plan.CurrentContent, plan.Recipe.OldString)
	}
	return result, nil
}

// rebaseMultiEdit 在当前内容上重放多次编辑。
func rebaseMultiEdit(plan RebasePlan) (string, error) {
	if plan.CurrentContent == plan.BaseContent {
		return plan.PlannedContent, nil
	}
	if len(plan.Edits) == 0 {
		return "", editRebaseUnavailable()
	}
	edits, err := validateMultiEdit(plan.Edits)
	if err != nil {
		return "", editRebaseFailed(err, plan.CurrentContent, plan.Edits[0].OldString)
	}
	result, err := executeMultiFindAndReplace(plan.CurrentContent, edits)
	if err != nil {
		return "", editRebaseFailed(err, plan.CurrentContent, plan.Edits[0].OldString)
	}
	return result, nil
}

// RebaseSingleEdit 是 rebaseSingleEdit 的导出别名（沿 TS 导出面）。
func RebaseSingleEdit(plan RebasePlan) (string, error) { return rebaseSingleEdit(plan) }

// RebaseMultiEdit 是 rebaseMultiEdit 的导出别名（沿 TS 导出面）。
func RebaseMultiEdit(plan RebasePlan) (string, error) { return rebaseMultiEdit(plan) }
