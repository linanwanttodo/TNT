// 编辑重放：预处理的改动在落盘前文件已被外部修改时，按原配方在当前内容上重放，
// 而不是用过期内容整体覆盖。
//
// 来源：core/tools/editRebase.ts
package tools

import (
	"github.com/linanwanttodo/TNT/internal/core/edit/searchandreplace"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func toCoreEditOperations(edits []EditOperation) []searchandreplace.EditOperation {
	out := make([]searchandreplace.EditOperation, len(edits))
	for i, edit := range edits {
		out[i] = searchandreplace.EditOperation{
			OldString:  edit.OldString,
			NewString:  edit.NewString,
			ReplaceAll: edit.ReplaceAll,
		}
	}
	return out
}

func fromCoreEditOperations(edits []searchandreplace.EditOperation) []EditOperation {
	out := make([]EditOperation, len(edits))
	for i, edit := range edits {
		out[i] = EditOperation{
			OldString:  edit.OldString,
			NewString:  edit.NewString,
			ReplaceAll: edit.ReplaceAll,
		}
	}
	return out
}

func validateSingleEdit(oldString, newString, replaceAll any, index *int) (SingleEditRecipe, error) {
	if replaceAll == nil {
		replaceAll = searchandreplace.Undefined
	}
	validated, err := searchandreplace.ValidateSingleEdit(oldString, newString, replaceAll, index)
	if err != nil {
		return SingleEditRecipe{}, err
	}
	replaceAllValue := validated.ReplaceAll != nil && *validated.ReplaceAll
	return SingleEditRecipe{
		OldString:  validated.OldString,
		NewString:  validated.NewString,
		ReplaceAll: replaceAllValue,
	}, nil
}

func executeFindAndReplace(fileContent, oldString, newString string, replaceAll bool, editIndex int) (string, error) {
	return searchandreplace.ExecuteFindAndReplace(fileContent, oldString, newString, replaceAll, editIndex)
}

// validateMultiEditArgs 校验整份 MultiEdit 参数（保留缺字段的原始错误）。
func validateMultiEditArgs(edits any) ([]EditOperation, error) {
	validated, err := searchandreplace.ValidateMultiEdit(map[string]any{"edits": edits})
	if err != nil {
		return nil, err
	}
	return fromCoreEditOperations(validated), nil
}

func executeMultiFindAndReplace(fileContent string, edits []EditOperation) (string, error) {
	return searchandreplace.ExecuteMultiFindAndReplace(fileContent, toCoreEditOperations(edits))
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
	validated, err := searchandreplace.ValidateMultiEdit(map[string]any{"edits": toCoreEditOperations(plan.Edits)})
	if err != nil {
		return "", editRebaseFailed(err, plan.CurrentContent, plan.Edits[0].OldString)
	}
	result, err := executeMultiFindAndReplace(plan.CurrentContent, fromCoreEditOperations(validated))
	if err != nil {
		return "", editRebaseFailed(err, plan.CurrentContent, plan.Edits[0].OldString)
	}
	return result, nil
}

// RebaseSingleEdit 是 rebaseSingleEdit 的导出别名（沿 TS 导出面）。
func RebaseSingleEdit(plan RebasePlan) (string, error) { return rebaseSingleEdit(plan) }

// RebaseMultiEdit 是 rebaseMultiEdit 的导出别名（沿 TS 导出面）。
func RebaseMultiEdit(plan RebasePlan) (string, error) { return rebaseMultiEdit(plan) }
