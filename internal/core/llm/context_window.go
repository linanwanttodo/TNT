// 文件用途：进程级上下文窗口覆盖值，以及统一的窗口优先级解析。
// 来源：core/llm/contextWindow.ts
package llm

import (
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

func init() {
	config.SetGlobalContextWindowHook = SetGlobalContextWindow
}

// SetGlobalContextWindow 设置全局上下文窗口；非法值（非数字或越界）会被忽略并清空。
// 状态统一存在 settings 包：由 settings.Load 写入，llm 读取的是同一个值。
func SetGlobalContextWindow(value any) {
	settings.SetGlobalContextWindow(value)
}

// GetGlobalContextWindow 返回全局上下文窗口覆盖值；未设置时返回 0。
func GetGlobalContextWindow() int {
	value, ok := settings.GetGlobalContextWindow()
	if !ok {
		return 0
	}
	return value
}

// positive 返回正数，非正数视为未设置（0）。
func positive(value int) int {
	if value > 0 {
		return value
	}
	return 0
}

// ContextWindowLengthInput 是窗口解析的输入。
type ContextWindowLengthInput struct {
	DeclaredContextLength  int
	GlobalContextWindow    int
	CatalogueContextLength int
	FallbackTokens         int
}

// ResolveContextWindowLength 按统一优先级解析窗口：模型覆盖 → 全局设置 → 目录元数据 → 回退值。
func ResolveContextWindowLength(input ContextWindowLengthInput) int {
	if v := positive(input.DeclaredContextLength); v > 0 {
		return v
	}
	global := input.GlobalContextWindow
	if global <= 0 {
		global = GetGlobalContextWindow()
	}
	if v := positive(global); v > 0 {
		return v
	}
	if v := positive(input.CatalogueContextLength); v > 0 {
		return v
	}
	return input.FallbackTokens
}
