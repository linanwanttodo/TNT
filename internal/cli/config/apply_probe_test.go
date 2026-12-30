// 探针测试：确认 config 包导出探测函数（对应 TS 的 automock 探测）。
//
// 来源：extensions/cli/src/config/applyProbe.test.ts
package config

import (
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

func TestProbe(t *testing.T) {
	// TS 用例只验证 automock 保留导出并恒真；Go 侧验证函数可引用。
	_ = coreconfig.ApplyOllamaContextWindow
	if !true {
		t.Fatal("unreachable")
	}
}
