// 冒烟：headless 模式对真实 Anthropic API 完成一次往返。
// 未设 ANTHROPIC_API_KEY 时跳过（对应 TS 的 describe.skipIf）。
//
// 来源：extensions/cli/smoke-api/headless-anthropic.test.ts
package smoke_api

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestSmokeHeadlessAnthropic(t *testing.T) {
	apiKey := os.Getenv("ANTHROPIC_API_KEY")
	if apiKey == "" {
		t.Skip("ANTHROPIC_API_KEY is not set; live Anthropic smoke test skipped")
	}
	ctx, err := CreateSmokeContext()
	if err != nil {
		t.Fatal(err)
	}
	defer CleanupSmokeContext(ctx)
	if _, err := WriteAnthropicConfig(&ctx, apiKey); err != nil {
		t.Fatal(err)
	}

	result, err := RunHeadless(ctx, []string{
		"-p",
		"--config",
		ctx.ConfigPath,
		"Reply with exactly the word 'hello' and nothing else.",
	}, 60*time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.ExitCode != 0 {
		t.Errorf("exit code = %d, want 0\nstderr: %s", result.ExitCode, result.Stderr)
	}
	if !strings.Contains(strings.ToLower(result.Stdout), "hello") {
		t.Errorf("stdout = %q, want it to contain hello", result.Stdout)
	}
}
