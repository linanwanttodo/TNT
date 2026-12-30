// autocomplete 事件 0.1.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/autocomplete/v0.1.0.ts
package autocomplete

// AutocompleteEventSchema_0_1_0 对应 TS 的 autocompleteEventSchema_0_1_0。
var AutocompleteEventSchema_0_1_0 = AutocompleteEventAllSchema.Pick(
	"disable",
	"useFileSuffix",
	"maxPromptTokens",
	"debounceDelay",
	"maxSuffixPercentage",
	"prefixPercentage",
	"transform",
	"template",
	"multilineCompletions",
	"slidingWindowPrefixPercentage",
	"slidingWindowSize",
	"useCache",
	"onlyMyCode",
	"useRecentlyEdited",
	"disableInFiles",
	"useImports",
	"accepted",
	"time",
	"prefix",
	"suffix",
	"prompt",
	"completion",
	"modelProvider",
	"modelName",
	"completionOptions",
	"cacheHit",
	"filepath",
	"gitRepo",
	"completionId",
	"uniqueId",
	"timestamp",
)

// AutocompleteEventSchema_0_1_0_NoCode 去掉代码相关字段。
var AutocompleteEventSchema_0_1_0_NoCode = AutocompleteEventSchema_0_1_0.Omit(
	"prefix",
	"suffix",
	"prompt",
	"completion",
)
