// 定义 IDE/Core 到 Webview 的协议消息集合。
// 来源：core/protocol/webview.ts
package protocol

// ToWebviewFromIdeOrCoreProtocol 是 IDE 或 core 发往 webview 的消息名。
var ToWebviewFromIdeOrCoreProtocol = Protocol{
	"configUpdate":            {},
	"getDefaultModelTitle":    {},
	"indexProgress":           {},
	"indexing/statusUpdate":   {},
	"refreshSubmenuItems":     {},
	"didCloseFiles":           {},
	"isContinueInputFocused":  {},
	"addContextItem":          {},
	"setTTSActive":            {},
	"getWebviewHistoryLength": {},
	"getCurrentSessionId":     {},
	"jetbrains/setColors":     {},
	"sessionUpdate":           {},
	"toolCallPartialOutput":   {},
}
