// autocomplete 事件 0.2.0 版本的 all/noCode schema。
//
// 来源：packages/config-yaml/src/schemas/data/autocomplete/v0.2.0.ts
package autocomplete

// AutocompleteEventSchema_0_2_0 对应 TS 的 autocompleteEventSchema_0_2_0。
var AutocompleteEventSchema_0_2_0 = AutocompleteEventAllSchema.Pick(
	// base
	"timestamp",
	"userId",
	"userAgent",
	"selectedProfileId",
	"eventName",
	"schema",

	// autocomplete-specific
	"disable",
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
	"useImports",
	"accepted",
	"time",
	"prefix",
	"suffix",
	"prompt",
	"completion",
	"modelProvider",
	"modelName",
	"cacheHit",
	"filepath",
	"gitRepo",
	"completionId",
	"uniqueId",

	// For static contextualization.
	"enabledStaticContextualization",
)

// AutocompleteEventSchema_0_2_0_NoCode 去掉代码相关字段。
var AutocompleteEventSchema_0_2_0_NoCode = AutocompleteEventSchema_0_2_0.Omit(
	"prefix",
	"suffix",
	"prompt",
	"completion",
)
