// 已结束的 reasoning 块构造：ChatHistory 存储的形状。
// CLI 从不把进行中的思考写进历史（实时思考是 UI 叠层），回合结束时才落盘；
// endAt 仍要记录，否则读取方会把没有 endAt 的块当成仍在流式输出。
//
// 来源：core/utils/reasoning.ts
package utils

import "github.com/linanwanttodo/TNT/internal/core"

// CompletedReasoning 返回一个已结束的 reasoning 块；now 为毫秒时间戳。
func CompletedReasoning(text string, now int64) core.Reasoning {
	endAt := now
	return core.Reasoning{Active: false, Text: text, StartAt: now, EndAt: &endAt}
}
