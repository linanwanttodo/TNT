// TUIChat vim 输入模式测试。
// TS 版本直接挂载 UserInput + KeypressProvider（含 vim 子模块）；Go 侧的
// UserInput 与 ui/vim 属于并行子批次，尚未落盘/接线，因此本文件先保留用例占位。
//
// 来源：extensions/cli/src/ui/TUIChat.vimMode.test.tsx
package ui

import "testing"

func TestTUIChatVimMode(t *testing.T) {
	t.Skip("shortcut: UserInput/KeypressContext 与 vim 模式由并行子批次移植（internal/cli/ui/user_input.go、internal/cli/ui/vim），接线后恢复本测试")
}
