// autocomplete 事件的全部版本字段 schema。
//
// 来源：packages/config-yaml/src/schemas/data/autocomplete/index.ts
package autocomplete

import "github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas/data"

// AutocompleteEventAllSchema 对应 TS 的 autocompleteEventAllSchema。
var AutocompleteEventAllSchema = data.BaseDevDataAllSchema.Extend(data.Schema{
	"disable":                       data.Bool(),
	"useFileSuffix":                 data.Bool(),
	"maxPromptTokens":               data.Num(),
	"debounceDelay":                 data.Num(),
	"maxSuffixPercentage":           data.Num(),
	"prefixPercentage":              data.Num(),
	"transform":                     data.Bool().Opt(),
	"template":                      data.Str().Opt(),
	"multilineCompletions":          data.Enum("always", "never", "auto"),
	"slidingWindowPrefixPercentage": data.Num(),
	"slidingWindowSize":             data.Num(),
	"useCache":                      data.Bool(),
	"onlyMyCode":                    data.Bool(),
	"useRecentlyEdited":             data.Bool(),
	"useImports":                    data.Bool().Opt(),

	"accepted":      data.Bool().Opt(),
	"time":          data.Num(),
	"prefix":        data.Str(),
	"suffix":        data.Str(),
	"prompt":        data.Str(),
	"completion":    data.Str(),
	"modelProvider": data.Str(),
	"modelName":     data.Str(),
	"cacheHit":      data.Bool(),
	"filepath":      data.Str(),
	"gitRepo":       data.Str().Opt(),
	"completionId":  data.Str(),
	"uniqueId":      data.Str(),
	"timestamp":     data.Str(),

	"enabledStaticContextualization": data.Bool().Opt(),

	// 0.1.0 之后不再有嵌套对象，字段均为扁平值。
	"completionOptions": data.Obj(data.CompletionOptionsSchema).Opt(),
	"disableInFiles":    data.Arr(data.Str()).Opt(),
})
