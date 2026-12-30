// 工具结果落盘前仍会脱敏：直接调用 spillOversizedToolResult 的路径也不能泄漏密钥。
//
// 来源：core/stream/toolResultStorage.redaction.vitest.ts
package stream

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

func TestSpillOversizedToolResultRedactsSecretsEvenWhenCalledDirectly(t *testing.T) {
	util.ClearSecretRedactionVault()
	t.Cleanup(util.ClearSecretRedactionVault)

	secret := strings.Join([]string{"sk-", "testkey", "1234567890"}, "")
	content := strings.Repeat("x", 30_000) + "\nOPENAI_API_KEY=" + secret + "\n"
	output := SpillOversizedToolResult(SpillOversizedToolResultOptions{
		ToolName: "Bash",
		CallID:   "call-redact",
		Content:  content,
	})
	if strings.Contains(output, secret) {
		t.Fatalf("output contains unredacted secret: %q", secret)
	}
}
