// 连接 core 与 IDE 的协议别名。
// 来源：core/protocol/ideCore.ts
package protocol

// ToIdeFromCoreProtocol 是 core 发往 IDE 的消息名（与 webview 共用同一集合）。
var ToIdeFromCoreProtocol = ToIdeFromWebviewOrCoreProtocol

// ToCoreFromIdeProtocol 是 IDE 发往 core 的消息名（与 webview 共用同一集合）。
var ToCoreFromIdeProtocol = ToCoreFromIdeOrWebviewProtocol
