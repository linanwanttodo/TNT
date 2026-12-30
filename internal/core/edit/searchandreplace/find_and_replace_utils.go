// 查找替换工具：单条编辑参数校验与空行裁剪。
//
// 来源：core/edit/searchAndReplace/findAndReplaceUtils.ts
package searchandreplace

import (
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// Undefined 是 JS undefined 的哨兵，用来区分缺省字段（undefined）与显式 null。
type undefinedType struct{}

// Undefined 只能传给以 any 接收 JS unknown 的校验函数。
var Undefined any = undefinedType{}

// FoundMultipleFindStringsError 是多处匹配但未开启 replace_all 时的提示文案。
const FoundMultipleFindStringsError = "Either provide a more specific string with surrounding context to make it unique, or use replace_all=true to replace all occurrences."

// ValidatedSingleEdit 是校验通过的单条编辑；ReplaceAll 为 nil 等价于 TS 的 undefined。
type ValidatedSingleEdit struct {
	OldString  string
	NewString  string
	ReplaceAll *bool
}

// ValidateSingleEdit 校验单条编辑参数；参数用 any 以对齐 TS 的 unknown 入参。
func ValidateSingleEdit(oldString, newString, replaceAll any, index *int) (ValidatedSingleEdit, error) {
	context := ""
	if index != nil {
		context = fmt.Sprintf("edit at index %d: ", *index)
	}

	old, ok := oldString.(string)
	if !ok {
		return ValidatedSingleEdit{}, util.NewTntError(
			util.TntErrorReasonFindAndReplaceMissingOldString,
			context+"string old_string is required",
		)
	}
	newStr, ok := newString.(string)
	if !ok {
		return ValidatedSingleEdit{}, util.NewTntError(
			util.TntErrorReasonFindAndReplaceMissingNewString,
			context+"string new_string is required",
		)
	}
	if old == newStr {
		return ValidatedSingleEdit{}, util.NewTntError(
			util.TntErrorReasonFindAndReplaceIdenticalOldAndNewStrings,
			context+"old_string and new_string must be different",
		)
	}
	var replaceAllPtr *bool
	if replaceAll != Undefined {
		b, ok := replaceAll.(bool)
		if !ok {
			return ValidatedSingleEdit{}, util.NewTntError(
				util.TntErrorReasonFindAndReplaceInvalidReplaceAll,
				context+"replace_all must be a valid boolean",
			)
		}
		replaceAllPtr = &b
	}
	return ValidatedSingleEdit{OldString: old, NewString: newStr, ReplaceAll: replaceAllPtr}, nil
}

// TrimEmptyLines 从行数组的首端（fromEnd=false）或尾端（fromEnd=true）裁掉空行。
func TrimEmptyLines(lines []string, fromEnd bool) []string {
	work := make([]string, len(lines))
	copy(work, lines)
	if fromEnd {
		for i, j := 0, len(work)-1; i < j; i, j = i+1, j-1 {
			work[i], work[j] = work[j], work[i]
		}
	}
	newLines := make([]string, 0, len(work))
	shouldContinueRemoving := true
	for _, line := range work {
		if shouldContinueRemoving && strings.TrimSpace(line) == "" {
			continue
		}
		shouldContinueRemoving = false
		newLines = append(newLines, line)
	}
	if fromEnd {
		for i, j := 0, len(newLines)-1; i < j; i, j = i+1, j-1 {
			newLines[i], newLines[j] = newLines[j], newLines[i]
		}
	}
	return newLines
}
