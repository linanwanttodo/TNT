// 本文件：空的对话补全响应常量（适配器出错或占位时返回）。
// 来源：packages/openai-adapters/src/util/emptyChatCompletion.ts
package util

import "github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"

// EMPTY_CHAT_COMPLETION 是空补全响应；内容为 null、模型为 UNSPECIFIED。
var EMPTY_CHAT_COMPLETION = apis.EmptyChatCompletion()
