// `--format json` 在模型回答为空时也必须输出可解析的 JSON 文档。
// 来源：extensions/cli/e2e/headless-json-empty-answer.test.ts
package e2e

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestHeadlessJSONEmptyAnswer(t *testing.T) {
	ctx := createTestContext(t)
	setupMockLLMTest(t, ctx, MockLLMServerOptions{Response: ""})

	result := runCLI(t, ctx, CLIRunOptions{
		Args:    []string{"-p", "--config", ctx.ConfigPath, "--format", "json", "hi"},
		Timeout: 30 * time.Second,
	})

	if result.ExitCode != 0 {
		t.Fatalf("exit code = %d, want 0; stderr=%q", result.ExitCode, result.Stderr)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(result.Stdout), &parsed); err != nil {
		t.Fatalf("stdout is not JSON: %v\n%s", err, result.Stdout)
	}
	response, ok := parsed["response"].(string)
	if !ok || response != "" {
		t.Errorf("parsed.response = %#v, want empty string", parsed["response"])
	}
	if strings.Contains(result.Stdout, "not valid JSON") {
		t.Errorf("stdout = %q, must not claim the answer was not valid JSON", result.Stdout)
	}
}
