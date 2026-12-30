// 定义 IDE/Webview 到 Core 的协议消息集合与基础载荷类型。
// 来源：core/protocol/core.ts
//
// TS 里这份协议是「消息名 -> [请求, 响应]」的纯类型映射；Go 用 Protocol
// （map[string][Pair]any）保留全部消息名，载荷类型复用 internal/core。
package protocol

// Palette 消息对：[0] 请求载荷，[1] 响应载荷。
type Pair [2]any

// OnboardingModes 的取值。
const (
	OnboardingModeAPIKey = "API Key"
	OnboardingModeLocal  = "Local"
)

// ListHistoryOptions 是列会话的过滤/分页选项。
type ListHistoryOptions struct {
	Offset             *int   `json:"offset,omitempty"`
	Limit              *int   `json:"limit,omitempty"`
	WorkspaceDirectory string `json:"workspaceDirectory,omitempty"`
}

// ToCoreFromIdeOrWebviewProtocol 是 IDE 或 webview 发给 core 的全部消息名。
var ToCoreFromIdeOrWebviewProtocol = Protocol{
	"ping":                                 {},
	"abort":                                {},
	"cancelApply":                          {},
	"history/list":                         {},
	"history/delete":                       {},
	"history/load":                         {},
	"history/save":                         {},
	"history/share":                        {},
	"history/clear":                        {},
	"scheduled/list":                       {},
	"scheduled/upsert":                     {},
	"scheduled/delete":                     {},
	"scheduled/runNow":                     {},
	"scheduled/history":                    {},
	"scheduled/preview":                    {},
	"devdata/log":                          {},
	"config/addOpenAiKey":                  {},
	"config/addModel":                      {},
	"config/addLocalWorkspaceBlock":        {},
	"config/addGlobalRule":                 {},
	"config/deleteRule":                    {},
	"config/newPromptFile":                 {},
	"config/newAssistantFile":              {},
	"config/ideSettingsUpdate":             {},
	"config/getSerializedProfileInfo":      {},
	"config/deleteModel":                   {},
	"config/refreshProfiles":               {},
	"config/openProfile":                   {},
	"config/updateSharedConfig":            {},
	"config/updateSelectedModel":           {},
	"context/getContextItems":              {},
	"mcp/reloadServer":                     {},
	"mcp/setServerEnabled":                 {},
	"mcp/getPrompt":                        {},
	"mcp/startAuthentication":              {},
	"mcp/removeAuthentication":             {},
	"context/getSymbolsForFiles":           {},
	"context/loadSubmenuItems":             {},
	"autocomplete/complete":                {},
	"context/addDocs":                      {},
	"context/removeDocs":                   {},
	"context/indexDocs":                    {},
	"autocomplete/cancel":                  {},
	"autocomplete/accept":                  {},
	"nextEdit/predict":                     {},
	"nextEdit/reject":                      {},
	"nextEdit/accept":                      {},
	"nextEdit/startChain":                  {},
	"nextEdit/deleteChain":                 {},
	"nextEdit/isChainAlive":                {},
	"nextEdit/queue/getProcessedCount":     {},
	"nextEdit/queue/dequeueProcessed":      {},
	"nextEdit/queue/processOne":            {},
	"nextEdit/queue/clear":                 {},
	"nextEdit/queue/abort":                 {},
	"llm/complete":                         {},
	"llm/listModels":                       {},
	"llm/streamChat":                       {},
	"streamDiffLines":                      {},
	"getDiffLines":                         {},
	"llm/compileChat":                      {},
	"chatDescriber/describe":               {},
	"conversation/compact":                 {},
	"stats/getTokensPerDay":                {},
	"stats/getTokensPerModel":              {},
	"usage/getStats":                       {},
	"rtk/getGain":                          {},
	"rtk/install":                          {},
	"rtk/upgrade":                          {},
	"skills/list":                          {},
	"skills/openFile":                      {},
	"tts/kill":                             {},
	"index/setPaused":                      {},
	"index/forceReIndex":                   {},
	"index/indexingProgressBarInitialized": {},
	"onboarding/complete":                  {},
	"files/changed":                        {},
	"files/opened":                         {},
	"files/created":                        {},
	"files/deleted":                        {},
	"files/closed":                         {},
	"files/smallEdit":                      {},
	"indexing/reindex":                     {},
	"indexing/abort":                       {},
	"docs/getSuggestedDocs":                {},
	"docs/initStatuses":                    {},
	"docs/getDetails":                      {},
	"docs/getIndexedPages":                 {},
	"addAutocompleteModel":                 {},
	"tools/call":                           {},
	"tools/evaluatePolicy":                 {},
	"tools/preprocessArgs":                 {},
	"clipboardCache/add":                   {},
	"isItemTooBig":                         {},
	"process/markAsBackgrounded":           {},
	"process/isBackgrounded":               {},
	"process/killTerminalProcess":          {},
	"models/fetch":                         {},
}
