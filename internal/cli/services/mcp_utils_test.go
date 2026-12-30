// MCP 调用辅助：瞬时错误识别与每次调用共享的 SDK 选项。
// 来源：extensions/cli/src/services/mcpUtils.test.ts
package services

import (
	"context"
	"errors"
	"fmt"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func transportError(code int) error {
	return &coreservices.MCPTransportError{Code: code, Message: fmt.Sprintf("http %d", code)}
}

func TestMCPUtilsIsTransient(t *testing.T) {
	t.Run("calls the retryable HTTP statuses transient", func(t *testing.T) {
		for _, code := range []int{408, 429, 500, 502, 503, 504} {
			if !coreservices.IsTransient(transportError(code)) {
				t.Fatalf("status %d should be transient", code)
			}
		}
	})

	t.Run("does not retry statuses that a repeat cannot fix", func(t *testing.T) {
		for _, code := range []int{400, 401, 403, 404, 501} {
			if coreservices.IsTransient(transportError(code)) {
				t.Fatalf("status %d should not be transient", code)
			}
		}
		if coreservices.IsTransient(&coreservices.MCPTransportError{Code: 501, Message: "not implemented"}) {
			t.Fatalf("501 should not be transient")
		}
	})

	t.Run("recognizes socket resets and timeouts from the error text", func(t *testing.T) {
		cases := []string{
			"socket error: ECONNRESET",
			"read EPIPE",
			"Request timed out",
		}
		for _, message := range cases {
			if !coreservices.IsTransient(errors.New(message)) {
				t.Fatalf("%q should be transient", message)
			}
		}
		wrapped := fmt.Errorf("Request failed: %w", errors.New("ECONNRESET"))
		if !coreservices.IsTransient(wrapped) {
			t.Fatalf("wrapped ECONNRESET should be transient")
		}
	})

	t.Run("leaves plain failures alone", func(t *testing.T) {
		if coreservices.IsTransient(errors.New("tool exploded")) {
			t.Fatalf("plain error should not be transient")
		}
		if coreservices.IsTransient(errors.New("401 Unauthorized")) {
			t.Fatalf("401 text should not be transient")
		}
		if coreservices.IsTransient(nil) {
			t.Fatalf("nil should not be transient")
		}
	})
}

func TestMCPUtilsRequestOptions(t *testing.T) {
	t.Run("defaults to a ten-minute timeout with progress resets", func(t *testing.T) {
		options := coreservices.McpRequestOptions(context.Background())
		if options.Timeout != 600_000 {
			t.Fatalf("expected 600000, got %d", options.Timeout)
		}
		if !options.ResetTimeoutOnProgress {
			t.Fatalf("resetTimeoutOnProgress should be true")
		}
	})

	t.Run("reads the timeout from the environment", func(t *testing.T) {
		t.Setenv("TNT_MCP_CALL_TIMEOUT_MS", "1234")
		options := coreservices.McpRequestOptions(context.Background())
		if options.Timeout != 1234 {
			t.Fatalf("expected 1234, got %d", options.Timeout)
		}
		if !options.ResetTimeoutOnProgress {
			t.Fatalf("resetTimeoutOnProgress should be true")
		}
	})
}
