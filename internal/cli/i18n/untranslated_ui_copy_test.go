// 守卫：UI 渲染文案走 i18n，不出现硬编码英文句子。
// 来源：extensions/cli/src/i18n/untranslatedUiCopy.test.ts
//
// 移植说明：TS 守卫用 typescript AST 扫描 JSX 文本与斜杠命令 handler 的
// output/message/error/notice 字段。Go 侧 TUI 是 Bubble Tea，且 UI 树在
// batch 18-20 尚未落盘；守卫的实现随 TUI 移植一起补上。
package i18n_test

import "testing"

func TestUntranslatedUICopyGuardPendingTUI(t *testing.T) {
	t.Skip("TUI 组件树（batch 18-20）尚未移植，缺少可扫描的渲染源码")
}
