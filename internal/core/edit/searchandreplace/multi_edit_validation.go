// 多编辑参数校验：一次遍历校验 edits 数组和每条编辑。
//
// 来源：core/edit/searchAndReplace/multiEditValidation.ts
package searchandreplace

import (
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core/tools/definitions"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ValidateMultiEdit 校验多编辑参数（入参与 TS 一样按 unknown 处理）。
func ValidateMultiEdit(args any) ([]definitions.EditOperation, error) {
	obj, ok := args.(map[string]any)
	if !ok || obj == nil {
		return nil, util.NewTntError(util.TntErrorReasonMultiEditEditsArrayRequired, "invalid multi-edit args")
	}
	rawEdits, exists := obj["edits"]
	if !exists {
		return nil, util.NewTntError(util.TntErrorReasonMultiEditEditsArrayRequired, "invalid multi-edit args")
	}

	var items []any
	switch v := rawEdits.(type) {
	case []any:
		items = v
	case []definitions.EditOperation:
		items = make([]any, len(v))
		for i, e := range v {
			items[i] = e
		}
	default:
		return nil, util.NewTntError(util.TntErrorReasonMultiEditEditsArrayRequired, "edits array is required")
	}

	if len(items) == 0 {
		return nil, util.NewTntError(util.TntErrorReasonMultiEditEditsArrayEmpty, "edits array must contain at least one edit")
	}

	edits := make([]definitions.EditOperation, 0, len(items))
	for i, item := range items {
		edit, err := toEditArgs(item)
		if err != nil {
			return nil, err
		}
		replaceAll := any(Undefined)
		if v, ok := edit["replace_all"]; ok {
			replaceAll = v
		}
		validated, err := ValidateSingleEdit(edit["old_string"], edit["new_string"], replaceAll, &i)
		if err != nil {
			return nil, err
		}
		if i > 0 && validated.OldString == "" {
			return nil, util.NewTntError(
				util.TntErrorReasonFindAndReplaceNonFirstEmptyOldString,
				fmt.Sprintf("Edit at index %d: old_string cannot be empty. Only the first edit can have an empty old_string for insertion at the beginning of the file.", i),
			)
		}
		edits = append(edits, definitions.EditOperation{
			OldString:  validated.OldString,
			NewString:  validated.NewString,
			ReplaceAll: validated.ReplaceAll,
		})
	}
	return edits, nil
}

func toEditArgs(item any) (map[string]any, error) {
	switch v := item.(type) {
	case definitions.EditOperation:
		m := map[string]any{"old_string": v.OldString, "new_string": v.NewString}
		if v.ReplaceAll != nil {
			m["replace_all"] = *v.ReplaceAll
		}
		return m, nil
	case map[string]any:
		return v, nil
	case nil:
		return map[string]any{}, nil
	default:
		return nil, util.NewTntError(util.TntErrorReasonFindAndReplaceMissingOldString, "edit at index: string old_string is required")
	}
}
