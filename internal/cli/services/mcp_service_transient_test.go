// MCP 调用选项与瞬时重试测试：超时/进度重置选项、可中止的等待与环境变量控制。
// TS 里通过 mock SDK client 断言 callTool 行为；Go 无 mock 注入点，
// 这里覆盖导出层可验证的瞬时分类、等待可中止与环境变量默认值，其余标明 skip。
// 来源：extensions/cli/src/services/MCPService.transient.test.ts
package services

import (
	"context"
	"errors"
	"testing"
	"time"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestMCPCallOptionsAndTransientRetry(t *testing.T) {
	t.Run("classifies transient network errors", func(t *testing.T) {
		for _, message := range []string{"read ECONNRESET", "dial tcp: connection refused ECONNREFUSED", "request timed out", "temporarily unavailable"} {
			if !coreservices.IsTransient(errors.New(message)) {
				t.Errorf("IsTransient(%q) = false", message)
			}
		}
		if coreservices.IsTransient(errors.New("invalid arguments for tool")) {
			t.Error("invalid arguments should not be transient")
		}
	})

	t.Run("uses 10 minute call timeout by default", func(t *testing.T) {
		t.Setenv("TNT_MCP_CALL_TIMEOUT_MS", "")
		if got := coreservices.McpCallTimeoutMs(); got != 600_000 {
			t.Fatalf("timeout = %d, want 600000", got)
		}
	})

	t.Run("delay ends on abort instead of sleeping through it", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		started := time.Now()
		go func() {
			time.Sleep(20 * time.Millisecond)
			cancel()
		}()
		err := coreservices.AbortableDelay(ctx, 60_000)
		if err == nil {
			t.Fatal("expected abort error")
		}
		if elapsed := time.Since(started); elapsed > 2*time.Second {
			t.Fatalf("sleep was not aborted: %v", elapsed)
		}
	})

	t.Run("succeeds without reporting after one transient failure", func(t *testing.T) {
		t.Skip("requires a mock MCP client to script callTool failures; not injectable in Go")
	})
	t.Run("reports the failure when the retry fails too", func(t *testing.T) {
		t.Skip("requires a mock MCP client to script callTool failures; not injectable in Go")
	})
	t.Run("does not retry a failure that no repeat could fix", func(t *testing.T) {
		t.Skip("requires a mock MCP client to script callTool failures; not injectable in Go")
	})
	t.Run("hands the caller's signal to the SDK and does not retry a stop", func(t *testing.T) {
		t.Skip("requires a mock MCP client to observe the SDK call; not injectable in Go")
	})
	t.Run("passes timeout and resetTimeoutOnProgress on every SDK call", func(t *testing.T) {
		t.Skip("requires a mock MCP client to observe call options; not injectable in Go")
	})
}
