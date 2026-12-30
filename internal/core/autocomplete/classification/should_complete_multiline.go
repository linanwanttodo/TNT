// 判断一次补全是否允许多行：按配置项、编辑器已选补全、单行注释与语言规则依次决定。
//
// 来源：core/autocomplete/classification/shouldCompleteMultiline.ts
package classification

import (
	"strings"

	autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// isMidlineCompletion 判断光标是否处于行中（TS 中已注释掉，保留作说明）。
func isMidlineCompletion(prefix, suffix string) bool {
	return !strings.HasPrefix(suffix, "\n")
}

func shouldCompleteMultilineBasedOnLanguage(language util.LanguageInfo, prefix, suffix string) bool {
	if language.UseMultiline == nil {
		return true
	}
	return language.UseMultiline(prefix, suffix)
}

// ShouldCompleteMultiline 返回本次补全是否应产出多行内容。
func ShouldCompleteMultiline(helper *autocompleteutil.HelperVars) bool {
	switch helper.Options.MultilineCompletions {
	case "always":
		return true
	case "never":
		return false
	}

	// 选中了 intellisense 补全项时保持单行。
	if helper.Input.SelectedCompletionInfo != nil {
		return true
	}

	// 单行注释内不做多行补全。
	if helper.Lang.SingleLineComment != "" {
		lines := strings.Split(helper.FullPrefix, "\n")
		lastLine := lines[len(lines)-1]
		if strings.HasPrefix(strings.TrimLeftFunc(lastLine, isSpace), helper.Lang.SingleLineComment) {
			return false
		}
	}

	return shouldCompleteMultilineBasedOnLanguage(helper.Lang, helper.PrunedPrefix, helper.PrunedSuffix)
}

func isSpace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\v' || r == '\f'
}
