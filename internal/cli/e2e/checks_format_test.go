// `checks --format` 拒绝无法兑现的取值：根解析器接受的 --format 不能让子命令静默退回文本输出。
// 来源：extensions/cli/e2e/checks-format.test.ts
package e2e

import (
	"strings"
	"testing"
)

func TestChecksFormatRefusal(t *testing.T) {
	ctx := createTestContext(t)
	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"checks", "--format", "json"},
		Timeout: 30_000_000_000,
	})

	if result.ExitCode == 0 {
		t.Fatalf("exit code = 0, want non-zero")
	}
	output := result.Stdout + "\n" + result.Stderr
	if !strings.Contains(output, `Unsupported --format "json" for tnt checks`) {
		t.Errorf("output missing unsupported --format message: %q", output)
	}
	if !strings.Contains(output, "Expected: text") {
		t.Errorf("output missing \"Expected: text\": %q", output)
	}
}
