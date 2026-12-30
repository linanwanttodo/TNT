// 超大工具结果经工具循环的处理：模型收到短摘录和可达路径，完整字节与 hook 备注都不丢。
//
// 来源：extensions/cli/src/stream/streamChatResponse.toolResultSpill.test.ts
package stream_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func TestOversizedResultThroughToolLoop(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("TNT_MAX_TOOL_RESULT_CHARS", "100")

	prevSession := stream.CurrentSessionIDHook
	prevPost := stream.FirePostToolUseHook
	t.Cleanup(func() {
		stream.CurrentSessionIDHook = prevSession
		stream.FirePostToolUseHook = prevPost
	})
	stream.CurrentSessionIDHook = func() string { return "test-session" }
	stream.FirePostToolUseHook = func(context.Context, string, any, string, string, context.Context) stream.PostToolUseHookResult {
		return stream.PostToolUseHookResult{AdditionalContext: "the failing target is listed at the end"}
	}

	buildLog := "build started\n" + strings.Repeat("l", 60_000)
	call := tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:           "call_spill",
			Name:         "Bash",
			Arguments:    map[string]any{"command": "make"},
			ArgumentsStr: `{"command":"make"}`,
		},
		Tool: tools.Tool{
			Name: "Bash",
			Run: func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
				return buildLog, nil
			},
		},
	}

	result := stream.ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{call},
		nil, false, nil, &stream.ToolExecutionOptions{Permissions: ptrPermissions(allowAllPermissions())})
	if len(result.ChatHistoryEntries) != 1 {
		t.Fatalf("entries = %#v", result.ChatHistoryEntries)
	}
	content, _ := result.ChatHistoryEntries[0].Content.(string)
	if len(content) >= len(buildLog)/10 {
		t.Fatalf("content length = %d, want < %d", len(content), len(buildLog)/10)
	}
	for _, want := range []string{
		"build started",
		"<system-reminder>PostToolUse:Bash hook additional context: the failing target is listed at the end</system-reminder>",
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("content = %q, want %q", content, want)
		}
	}

	stored := filepath.Join(globalDir, "sessions", "test-session", "tool-results", "result-call_spill.txt")
	if !strings.Contains(content, stored) {
		t.Fatalf("content = %q, want path %q", content, stored)
	}
	raw, err := os.ReadFile(stored)
	if err != nil {
		t.Fatalf("read stored: %v", err)
	}
	if string(raw) != buildLog {
		t.Fatalf("stored content length = %d, want %d", len(raw), len(buildLog))
	}
}
