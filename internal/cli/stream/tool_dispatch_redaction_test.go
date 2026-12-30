// 工具结果脱敏测试：输出、hook 追加内容与失败文本里的密钥都先脱敏再交给模型与回调。
//
// 来源：extensions/cli/src/stream/toolDispatch.redaction.test.ts
package stream_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func redactionBashCall(run func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error)) tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID: "call-1", Name: "Bash",
			Arguments: map[string]any{"command": "env"}, ArgumentsStr: `{"command":"env"}`,
		},
		Tool: tools.Tool{Name: "Bash", Run: run},
	}
}

func dispatchRedactionCall(t *testing.T, run func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error), callbacks *corestream.StreamCallbacks) corestream.ToolResultWithStatus {
	t.Helper()
	call := redactionBashCall(run)
	entries := map[int]corestream.ToolResultWithStatus{}
	corestream.DispatchApprovedCall(corestream.DispatchApprovedCallOptions{
		Ctx: context.Background(), Index: 0, Call: call, EffectiveCall: call,
		PlannedKeys: []string{}, ParallelCount: 1, EntriesByIndex: entries,
		Callbacks: callbacks,
	})
	return entries[0]
}

func TestToolResultSecretRedaction(t *testing.T) {
	prevPost := corestream.FirePostToolUseHook
	prevFail := corestream.FirePostToolUseFailureHook
	t.Cleanup(func() {
		corestream.FirePostToolUseHook = prevPost
		corestream.FirePostToolUseFailureHook = prevFail
	})
	corestream.FirePostToolUseHook = func(context.Context, string, any, string, string, context.Context) corestream.PostToolUseHookResult {
		return corestream.PostToolUseHookResult{}
	}

	t.Run("redacts tool output before it reaches the model and callbacks", func(t *testing.T) {
		secret := "sk-" + "testkeyabc123456789"
		var callbackResult string
		entry := dispatchRedactionCall(t, func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return "OPENAI_API_KEY=" + secret + "\nplain", nil
		}, &corestream.StreamCallbacks{
			OnToolResult: func(result, toolName string, status core.ToolStatus, toolCallID string, toolArgs any) {
				callbackResult = result
			},
		})
		content, _ := entry.Content.(string)
		if strings.Contains(content, secret) {
			t.Fatalf("entry content leaked secret: %q", content)
		}
		if !strings.Contains(content, "[REDACTED:api_key:") {
			t.Fatalf("entry content = %q, want api_key redaction marker", content)
		}
		if strings.Contains(callbackResult, secret) {
			t.Fatalf("callback leaked secret: %q", callbackResult)
		}
		if !strings.Contains(callbackResult, "[REDACTED:api_key:") {
			t.Fatalf("callback = %q, want api_key redaction marker", callbackResult)
		}
	})

	t.Run("redacts secrets appended by hooks", func(t *testing.T) {
		secret := "sk-" + "testkeydef987654321"
		corestream.FirePostToolUseHook = func(context.Context, string, any, string, string, context.Context) corestream.PostToolUseHookResult {
			return corestream.PostToolUseHookResult{AdditionalContext: "token=" + secret}
		}
		entry := dispatchRedactionCall(t, func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return "done", nil
		}, nil)
		content, _ := entry.Content.(string)
		if strings.Contains(content, secret) {
			t.Fatalf("entry content leaked secret: %q", content)
		}
		if !strings.Contains(content, "[REDACTED:api_key:") {
			t.Fatalf("entry content = %q, want api_key redaction marker", content)
		}
	})

	t.Run("redacts secrets in tool failures", func(t *testing.T) {
		secret := "sk-" + "testkeyghi456789012"
		var callbackError string
		entry := dispatchRedactionCall(t, func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return nil, errors.New("command failed: " + secret)
		}, &corestream.StreamCallbacks{
			OnToolError: func(errText string, toolName string) {
				callbackError = errText
			},
		})
		content, _ := entry.Content.(string)
		if strings.Contains(content, secret) {
			t.Fatalf("entry content leaked secret: %q", content)
		}
		if !strings.Contains(content, "[REDACTED:api_key:") {
			t.Fatalf("entry content = %q, want api_key redaction marker", content)
		}
		if strings.Contains(callbackError, secret) {
			t.Fatalf("callback leaked secret: %q", callbackError)
		}
	})
}
