// 汇总各方向的协议消息集合。
// 来源：core/protocol/index.ts
package protocol

// IProtocol 是协议映射：消息名 -> [请求, 响应]。
type IProtocol = map[string]Pair

// Protocol 是 IProtocol 的简写。
type Protocol = map[string]Pair

// ToIdeProtocol 是 webview 或 core 发往 IDE 的完整协议。
var ToIdeProtocol = mergeProtocol(ToIdeFromWebviewProtocol, ToIdeFromCoreProtocol)

// FromIdeProtocol 是 IDE 发出的完整协议。
var FromIdeProtocol = mergeProtocol(mergeProtocol(ToWebviewFromIdeProtocol, ToCoreFromIdeProtocol), ToWebviewOrCoreFromIdeProtocol)

// ToWebviewProtocol 是 IDE 或 core 发往 webview 的完整协议。
var ToWebviewProtocol = mergeProtocol(mergeProtocol(ToWebviewFromIdeProtocol, ToWebviewFromCoreProtocol), ToWebviewOrCoreFromIdeProtocol)

// FromWebviewProtocol 是 webview 发出的完整协议。
var FromWebviewProtocol = mergeProtocol(ToIdeFromWebviewProtocol, ToCoreFromWebviewProtocol)

// ToCoreProtocol 是 IDE 或 webview 发往 core 的完整协议。
var ToCoreProtocol = mergeProtocol(mergeProtocol(ToCoreFromIdeProtocol, ToCoreFromWebviewProtocol), ToWebviewOrCoreFromIdeProtocol)

// FromCoreProtocol 是 core 发出的完整协议。
var FromCoreProtocol = mergeProtocol(ToWebviewFromCoreProtocol, ToIdeFromCoreProtocol)
