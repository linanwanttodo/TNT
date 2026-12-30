// TUIChat setup 夹具的冒烟守卫（对应 TS 的 defined 断言）。
//
// 来源：extensions/cli/test-utils/TUIChat.setup.test.ts
package test_utils

import "testing"

func TestTUIChatSetup(t *testing.T) {
	t.Run("setup should export required functions", func(t *testing.T) {
		props := CreateProps(nil)
		if props["config"] == nil {
			t.Fatal("CreateProps did not include config")
		}
		if MockAssistant == nil {
			t.Fatal("MockAssistant is not defined")
		}
	})
}
