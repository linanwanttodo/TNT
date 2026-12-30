// 模式相关斜杠命令已按用户要求移除；保留一个占位测试（对应 TS 的 dummy test）。
//
// 来源：extensions/cli/src/ui/commands/dispatch.modes.test.ts
package commands

import "testing"

func TestDispatchModesRemoved(t *testing.T) {
	if true != true {
		t.Fatal("dummy test failed")
	}
}
