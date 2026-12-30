// 自动补全与检索的默认参数常量。
//
// 来源：core/util/parameters.ts
package util

import "github.com/linanwanttodo/TNT/internal/core"

// 自动补全默认选项（对应 TS 的 DEFAULT_AUTOCOMPLETE_OPTS）。
var DefaultAutocompleteOpts = core.TabAutocompleteOptions{
	Disable:                                   false,
	MaxPromptTokens:                           1024,
	PrefixPercentage:                          0.3,
	MaxSuffixPercentage:                       0.2,
	DebounceDelay:                             350,
	ModelTimeout:                              150,
	MultilineCompletions:                      "auto",
	SlidingWindowPrefixPercentage:             0.75,
	SlidingWindowSize:                         500,
	UseCache:                                  true,
	OnlyMyCode:                                true,
	UseRecentlyEdited:                         true,
	UseRecentlyOpened:                         true,
	DisableInFiles:                            nil,
	UseImports:                                parametersBoolPtr(true),
	Transform:                                 parametersBoolPtr(true),
	ShowWhateverWeHaveAtXMs:                   parametersIntPtr(300),
	ExperimentalIncludeClipboard:              false,
	ExperimentalIncludeRecentlyVisitedRanges:  true,
	ExperimentalIncludeRecentlyEditedRanges:   true,
	ExperimentalIncludeDiff:                   true,
	ExperimentalEnableStaticContextualization: false,
}

// 被拒绝的补全计数阈值。
const (
	CountCompletionRejectedAfter = 10_000
	DoNotCountRejectedBefore     = 250
)

// RetrievalParams 是检索默认阈值（对应 TS 的 RETRIEVAL_PARAMS）。
var RetrievalParams = struct {
	RerankThreshold                float64
	NFinal                         int
	NRetrieve                      int
	Bm25Threshold                  float64
	NResultsToExpandWithEmbeddings int
	NEmbeddingsExpandTo            int
}{
	RerankThreshold:                0.3,
	NFinal:                         20,
	NRetrieve:                      50,
	Bm25Threshold:                  -2.5,
	NResultsToExpandWithEmbeddings: 5,
	NEmbeddingsExpandTo:            5,
}

func parametersBoolPtr(value bool) *bool { return &value }
func parametersIntPtr(value int) *int    { return &value }
