// `--request-timeout` 限制一个永不回话的 provider：进程自行结束、事件流说明是截止而非 Ctrl+C、结果是失败。
// 来源：extensions/cli/e2e/headless-request-timeout.test.ts
package e2e

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHeadlessRequestTimeout(t *testing.T) {
	ctx := createTestContext(t)
	stop := make(chan struct{})
	setupMockLLMTest(t, ctx, MockLLMServerOptions{
		CustomHandler: func(w http.ResponseWriter, r *http.Request) {
			// 不读请求也不应答：socket 像卡死的上游一样挂着；用例结束时放行以便服务器关闭。
			select {
			case <-r.Context().Done():
			case <-stop:
			}
		},
	})
	// 后注册先执行：先放行挂起的 handler，再让 mock 服务器关闭。
	t.Cleanup(func() { close(stop) })
	settingsDir := filepath.Join(ctx.TestDir, ".tnt")
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatalf("mkdir .tnt: %v", err)
	}
	writeFileT(t, filepath.Join(settingsDir, "settings.json"), `{"locale":"en"}`)

	started := time.Now()
	result := runCLI(t, ctx, CLIRunOptions{
		Args: []string{
			"--request-timeout", "2", "-p", "--config", ctx.ConfigPath,
			"--format", "stream-json", "hi",
		},
		Timeout:     60 * time.Second,
		ExpectError: true,
	})

	events := parseEventsStrict(t, result.Stdout)
	// 是截止时间结束了运行，而不是调用方的预算。
	if elapsed := time.Since(started); elapsed >= 30*time.Second {
		t.Errorf("run took %s, want < 30s", elapsed)
	}
	if !hasEvent(events, "turn-end", "reason", "request_timeout") {
		t.Errorf("missing turn-end request_timeout event: %q", result.Stdout)
	}
	if !hasEvent(events, "result", "subtype", "error") {
		t.Errorf("missing result error event: %q", result.Stdout)
	}
	if result.ExitCode != 1 {
		t.Errorf("exit code = %d, want 1", result.ExitCode)
	}
}
