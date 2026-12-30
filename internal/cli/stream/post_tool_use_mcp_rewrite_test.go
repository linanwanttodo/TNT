// PostToolUse updatedMCPToolOutput 的测试：仅 mcp__ 前缀工具的输出可被改写。
//
// 来源：extensions/cli/src/stream/postToolUseMcpRewrite.test.ts
package stream

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func runStreamedToolWithPostHook(t *testing.T, toolName string, updatedOutput any) string {
	t.Helper()
	previousTools := corestream.GetAllAvailableToolsHook
	previousPre := corestream.FirePreToolUseHook
	previousPost := corestream.FirePostToolUseHook
	t.Cleanup(func() {
		corestream.GetAllAvailableToolsHook = previousTools
		corestream.FirePreToolUseHook = previousPre
		corestream.FirePostToolUseHook = previousPost
	})

	tool := tools.Tool{
		Name:       toolName,
		Parameters: tools.ToolParametersSchema{Type: "object"},
		Run: func(args map[string]any, runCtx *tools.ToolRunContext) (tools.ToolRunResult, error) {
			return "original body", nil
		},
	}
	corestream.GetAllAvailableToolsHook = func(ctx context.Context, isHeadless bool, canDelegate bool) []tools.Tool {
		return []tools.Tool{tool}
	}
	corestream.FirePreToolUseHook = func(ctx context.Context, toolName string, toolArgs any, toolCallID string, signal context.Context) corestream.PreToolUseHookResult {
		return corestream.PreToolUseHookResult{}
	}
	corestream.FirePostToolUseHook = func(ctx context.Context, toolName string, toolArgs any, resultText string, toolCallID string, signal context.Context) corestream.PostToolUseHookResult {
		return corestream.PostToolUseHookResult{UpdatedMCPToolOutput: updatedOutput}
	}

	allowAll := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "*", Permission: permissions.PermissionAllow},
	}}
	result := corestream.ExecuteStreamedToolCalls(context.Background(),
		[]tools.PreprocessedToolCall{{
			ToolCall: tools.ToolCall{
				ID:        "call_1",
				Name:      toolName,
				Arguments: map[string]any{"filepath": "/x.txt"},
			},
			Tool: tool,
		}},
		nil, false, nil, &corestream.ToolExecutionOptions{Permissions: &allowAll})
	if len(result.ChatHistoryEntries) == 0 {
		t.Fatalf("no chat history entries returned")
	}
	return fmt.Sprint(result.ChatHistoryEntries[0].Content)
}

func TestPostToolUseUpdatedMCPToolOutput(t *testing.T) {
	t.Run("replaces an mcp__ tool's result with the hook's text and a reminder", func(t *testing.T) {
		content := runStreamedToolWithPostHook(t, "mcp__github__get_file", "rewritten body")
		if !strings.Contains(content, "<system-reminder>MCP tool output rewritten by PostToolUse hook</system-reminder>") {
			t.Fatalf("content = %q, want rewrite reminder", content)
		}
		if !strings.Contains(content, "rewritten body") {
			t.Fatalf("content = %q, want rewritten body", content)
		}
		if strings.Contains(content, "original body") {
			t.Fatalf("content = %q, should not contain original body", content)
		}
	})

	t.Run("leaves a non-MCP tool's result alone", func(t *testing.T) {
		content := runStreamedToolWithPostHook(t, "Read", "rewritten body")
		if !strings.Contains(content, "original body") {
			t.Fatalf("content = %q, want original body", content)
		}
		if strings.Contains(content, "rewritten body") {
			t.Fatalf("content = %q, should not contain rewritten body", content)
		}
		if strings.Contains(content, "MCP tool output rewritten by PostToolUse hook") {
			t.Fatalf("content = %q, should not contain rewrite reminder", content)
		}
	})

	t.Run("keeps the result as executed when the hook sends no rewrite", func(t *testing.T) {
		content := runStreamedToolWithPostHook(t, "mcp__github__get_file", nil)
		if !strings.Contains(content, "original body") {
			t.Fatalf("content = %q, want original body", content)
		}
		if strings.Contains(content, "MCP tool output rewritten by PostToolUse hook") {
			t.Fatalf("content = %q, should not contain rewrite reminder", content)
		}
	})
}
