// 文件用途：工具运行时契约（core/tools/types.ts）的 Go 移植。
// 参数 schema、预览、运行上下文与 Tool 结构体的基础定义已由同包 built_in.go
// 内联提供；本文件补齐 ToolCall / PreprocessedToolCall 与 linkedAbortController，
// 并提供缺失 i18n key 时的英文回退 helper。
//
// 来源：core/tools/types.ts
package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// ToolCall 是模型发起的一次工具调用（运行时形态，与 core.ToolCall 不同）。
type ToolCall struct {
	ID            string
	Name          string
	Arguments     any
	ArgumentsStr  string
	StartNotified bool
	// ArgScan 是流式参数解析在结构上的位置，跨分片复用避免整段重读。
	ArgScan      *ArgScanState
	ExtraContent map[string]any
}

// ArgScanState 是流式参数解析状态。
type ArgScanState struct {
	Depth    int
	InString bool
	Escaped  bool
}

// PreprocessedToolCall 是预处理后的工具调用。
type PreprocessedToolCall struct {
	ToolCall
	Tool             Tool
	PreprocessResult *PreprocessToolCallResult
}

// LinkedAbortContext 创建跟随父级取消信号的子 context。
// 前景委派必须用它而不是新建 context：未关联父级的子任务会在父轮次停止后继续跑完整循环。
func LinkedAbortContext(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	ctx, cancel := context.WithCancelCause(parent)
	if parent.Err() != nil {
		cancel(context.Cause(parent))
	}
	return ctx, func() { cancel(nil) }
}

// toolText 取 i18n 文案；Go 字典尚未补的 key 回退到 TS 英文原文并做占位符替换。
// 待 internal/core/i18n 补齐对应 key 后会自动生效，无需改调用点。
func toolText(key, english string, params map[string]any) string {
	if i18n.HasKey(key) {
		return i18n.T(key, params)
	}
	text := english
	for name, value := range params {
		text = strings.ReplaceAll(text, "{"+name+"}", fmt.Sprint(value))
	}
	return text
}
