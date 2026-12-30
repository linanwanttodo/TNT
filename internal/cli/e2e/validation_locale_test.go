// E2E：参数校验错误跟随存储的 locale。
//
// 字典守卫能证明两种语言都有每个 key，却没人证明 CLI 在用户选了中文时会读中文侧；而
// 翻译过的 flag 错误保持英文原文逐字节一致，所以英文断言分不出两种语言。本用例带存储的
// zh-CN locale 启动 CLI，断言用户看到的错误。
//
// 来源：extensions/cli/e2e/validation-locale.test.ts
package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestE2EValidationFollowsLocale(t *testing.T) {
	context := hostCreateContext(t)
	defer context.cleanup()

	globalDir := context.globalDir()
	if err := os.MkdirAll(globalDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), []byte(`{"locale":"zh-CN"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	result := context.run([]string{"--mode", "bogus", "-p", "hi"}, map[string]string{
		"TNT_GLOBAL_DIR": globalDir,
	}, 30*time.Second)
	if result.ExitCode == 0 {
		t.Error("exit code = 0, want non-zero")
	}
	output := result.Stdout + "\n" + result.Stderr
	if !strings.Contains(output, "无效的 --mode") {
		t.Errorf("output = %q, want it to contain 无效的 --mode", output)
	}
	if !strings.Contains(output, "bogus") {
		t.Errorf("output = %q, want it to contain bogus", output)
	}
}
