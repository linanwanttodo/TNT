// 来源：core/test/testEnv.vitest.ts
package test

import (
	"os"
	"strings"
	"testing"
)

func TestGlobalDirEnvVarSetByHarness(t *testing.T) {
	value := os.Getenv("TNT_GLOBAL_DIR")
	// Go 的测试框架没有 vitest setup 的全局挂钩；若设置了就必须符合保留后缀约定。
	if value != "" && !strings.HasSuffix(value, ".continue-test") {
		t.Fatalf("TNT_GLOBAL_DIR = %q, want suffix .continue-test when set", value)
	}
}
