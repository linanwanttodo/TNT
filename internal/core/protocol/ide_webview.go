// 定义 webview 与 IDE 之间的协议消息集合。
// 来源：core/protocol/ideWebview.ts
package protocol

// ToIdeFromWebviewProtocol 是 webview 发往 IDE 的消息名。
var ToIdeFromWebviewProtocol = mergeProtocol(ToIdeFromWebviewOrCoreProtocol, Protocol{
	"fim/getSettings":              {},
	"fim/updateSettings":           {},
	"openUrl":                      {},
	"applyToFile":                  {},
	"overwriteFile":                {},
	"showTutorial":                 {},
	"showFile":                     {},
	"toggleDevTools":               {},
	"reloadWindow":                 {},
	"focusEditor":                  {},
	"toggleFullScreen":             {},
	"insertAtCursor":               {},
	"copyText":                     {},
	"jetbrains/isOSREnabled":       {},
	"jetbrains/onLoad":             {},
	"jetbrains/getColors":          {},
	"vscode/openMoveRightMarkdown": {},
	"vscode/openSettings":          {},
	"acceptDiff":                   {},
	"rejectDiff":                   {},
	"edit/sendPrompt":              {},
	"edit/addCurrentSelection":     {},
	"edit/clearDecorations":        {},
	"session/share":                {},
	"workflow/list":                {},
	"workflow/start":               {},
	"workflow/confirmResponse":     {},
	"workflow/stop":                {},
	"workflow/savedManage":         {},
	"attachments/referencePath":    {},
	"attachments/read":             {},
})

// ToWebviewFromIdeProtocol 是 IDE 发往 webview 的消息名。
var ToWebviewFromIdeProtocol = mergeProtocol(ToWebviewFromIdeOrCoreProtocol, Protocol{
	"setInactive":                      {},
	"newSessionWithPrompt":             {},
	"userInput":                        {},
	"focusContinueInput":               {},
	"focusContinueInputWithoutClear":   {},
	"focusContinueInputWithNewSession": {},
	"highlightedCode":                  {},
	"setCodeToEdit":                    {},
	"navigateTo":                       {},
	"addModel":                         {},
	"focusContinueSessionId":           {},
	"newSession":                       {},
	"setTheme":                         {},
	"setPanelTheme":                    {},
	"setColors":                        {},
	"jetbrains/editorInsetRefresh":     {},
	"jetbrains/isOSREnabled":           {},
	"setupApiKey":                      {},
	"setupLocalConfig":                 {},
	"incrementFtc":                     {},
	"openOnboardingCard":               {},
	"applyCodeFromChat":                {},
	"updateApplyState":                 {},
	"exitEditMode":                     {},
	"focusEdit":                        {},
	"addToChat":                        {},
	"workflow/event":                   {},
})

func mergeProtocol(base, extra Protocol) Protocol {
	out := make(Protocol, len(base)+len(extra))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range extra {
		out[k] = v
	}
	return out
}
