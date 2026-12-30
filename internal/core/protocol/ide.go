// 定义 webview/core 到 IDE 的协议消息集合。
// 来源：core/protocol/ide.ts
package protocol

// GetGhTokenArgs 是获取 GitHub token 的参数。
type GetGhTokenArgs struct {
	Force *bool `json:"force,omitempty"`
}

// ToIdeFromWebviewOrCoreProtocol 是 webview 或 core 发往 IDE 的消息名。
var ToIdeFromWebviewOrCoreProtocol = Protocol{
	"readSecrets":                 {},
	"writeSecrets":                {},
	"getIdeInfo":                  {},
	"getWorkspaceDirs":            {},
	"writeFile":                   {},
	"removeFile":                  {},
	"showVirtualFile":             {},
	"openFile":                    {},
	"openUrl":                     {},
	"runCommand":                  {},
	"getSearchResults":            {},
	"getFileResults":              {},
	"subprocess":                  {},
	"saveFile":                    {},
	"fileExists":                  {},
	"readFile":                    {},
	"getProblems":                 {},
	"getOpenFiles":                {},
	"getCurrentFile":              {},
	"getPinnedFiles":              {},
	"showLines":                   {},
	"getIdeSettings":              {},
	"getBranch":                   {},
	"getRepoName":                 {},
	"showToast":                   {},
	"getGitRootPath":              {},
	"listDir":                     {},
	"getFileStats":                {},
	"gotoDefinition":              {},
	"gotoTypeDefinition":          {},
	"getSignatureHelp":            {},
	"getReferences":               {},
	"getDocumentSymbols":          {},
	"reportError":                 {},
	"closeSidebar":                {},
	"readRangeInFile":             {},
	"isTelemetryEnabled":          {},
	"isWorkspaceRemote":           {},
	"getUniqueId":                 {},
	"getDiff":                     {},
	"getClipboardContent":         {},
	"getTerminalContents":         {},
	"getDebugLocals":              {},
	"getTopLevelCallStackSources": {},
	"getAvailableThreads":         {},
	"getTags":                     {},
	"didChangeActiveTextEditor":   {},
}

// ToWebviewOrCoreFromIdeProtocol 是 IDE 发往 webview 或 core 的消息名。
var ToWebviewOrCoreFromIdeProtocol = Protocol{
	"didChangeActiveTextEditor": {},
}
