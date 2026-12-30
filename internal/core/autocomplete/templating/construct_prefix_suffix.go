// 构造当前文件的完整前后缀（仅转出：实现位于 internal/core/autocomplete/util 以避免包循环）。
// 来源：core/autocomplete/templating/constructPrefixSuffix.ts
package templating

import autocompleteutil "github.com/linanwanttodo/TNT/internal/core/autocomplete/util"

// ConstructInitialPrefixSuffix 构造完整前后缀；TS 签名中的 AutocompleteInput 在这里对应 util.AutocompleteInput。
func ConstructInitialPrefixSuffix(input autocompleteutil.AutocompleteInput, fileContents string) (string, string) {
	return autocompleteutil.ConstructInitialPrefixSuffix(input, fileContents)
}
