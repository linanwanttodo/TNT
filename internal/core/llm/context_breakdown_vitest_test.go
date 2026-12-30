// 文件用途：compileChatMessages 的 token 明细与工具结果压缩裁剪测试。
// 来源：core/llm/contextBreakdown.vitest.ts
package llm

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func makeTool(name, description, uri string) core.Tool {
	return core.Tool{
		Type:         "function",
		DisplayTitle: name,
		Readonly:     true,
		Group:        "test",
		URI:          uri,
		Function: core.ToolFunction{
			Name:        name,
			Description: description,
			Parameters: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{"type": "string", "description": "Search query"},
				},
			},
		},
	}
}

var breakdownMessages = []core.ChatMessage{
	{Role: "system", Content: "You are a helpful assistant."},
	{Role: "user", Content: "How are models resolved?"},
	{Role: "assistant", Content: "They live in selectedModelByRole."},
}

func intPtr(v int) *int { return &v }

func TestCompileChatMessagesTokenBreakdown(t *testing.T) {
	t.Run("splits the input tokens into the reported categories", func(t *testing.T) {
		tools := []core.Tool{
			makeTool("read_file", "Read a file from disk", ""),
			makeTool("mcp_search", "Search the MCP server", "mcp://docs/search"),
			makeTool(readSkillToolName, "Read a skill by name", ""),
		}
		result, err := CompileChatMessages(CompileChatMessagesArgs{
			ModelName:          "gpt-4",
			Msgs:               breakdownMessages,
			KnownContextLength: intPtr(128_000),
			MaxTokens:          4096,
			SupportsImages:     false,
			Tools:              tools,
		})
		if err != nil {
			t.Fatalf("compile: %v", err)
		}
		breakdown := result.TokenBreakdown
		if breakdown == nil {
			t.Fatalf("breakdown missing")
		}
		if breakdown.SystemPrompt <= 0 || breakdown.Tools <= 0 || breakdown.MCP <= 0 || breakdown.Skills <= 0 || breakdown.Conversation <= 0 {
			t.Fatalf("all buckets should be positive: %+v", breakdown)
		}
		if breakdown.Used != breakdown.SystemPrompt+breakdown.Tools+breakdown.MCP+breakdown.Skills+breakdown.Conversation {
			t.Fatalf("used does not sum to the buckets: %+v", breakdown)
		}
		if breakdown.Available <= 0 || breakdown.ContextLength != 128_000 {
			t.Fatalf("available/contextLength = %+v", breakdown)
		}
		want := float64(breakdown.Used) / float64(breakdown.Available)
		if math.Abs(result.ContextPercentage-want) > 1e-9 {
			t.Fatalf("contextPercentage = %v, want %v", result.ContextPercentage, want)
		}
	})

	t.Run("reports an empty tool bucket when no tools are active", func(t *testing.T) {
		result, err := CompileChatMessages(CompileChatMessagesArgs{
			ModelName:          "gpt-4",
			Msgs:               breakdownMessages,
			KnownContextLength: intPtr(128_000),
			MaxTokens:          4096,
			SupportsImages:     false,
		})
		if err != nil {
			t.Fatalf("compile: %v", err)
		}
		b := result.TokenBreakdown
		if b.Tools != 0 || b.MCP != 0 || b.Skills != 0 {
			t.Fatalf("tool buckets should be zero: %+v", b)
		}
		if b.Used != b.SystemPrompt+b.Conversation {
			t.Fatalf("used should be system + conversation: %+v", b)
		}
	})

	t.Run("records bounded tool-result compaction as context pruning", func(t *testing.T) {
		longOutput := strings.Repeat("0123456789abcdef", 1280)
		toolMessages := make([]core.ChatMessage, 0, 12)
		for i := 0; i < 6; i++ {
			id := fmt.Sprintf("call-%d", i)
			fn := core.ToolCallFunction{Name: "read_file", Arguments: "{}"}
			toolMessages = append(toolMessages,
				core.ChatMessage{Role: "assistant", Content: "", ToolCalls: []core.ToolCallDelta{{ID: id, Type: "function", Function: &fn}}},
				core.ChatMessage{Role: "tool", Content: fmt.Sprintf("recent output %d", i), ToolCallID: id},
			)
		}
		toolMessages[1].Content = longOutput
		msgs := append([]core.ChatMessage{{Role: "user", Content: "Start"}}, toolMessages...)
		msgs = append(msgs, core.ChatMessage{Role: "user", Content: "Continue"}, core.ChatMessage{Role: "assistant", Content: "Done"})

		result, err := CompileChatMessages(CompileChatMessagesArgs{
			ModelName:          "gpt-4",
			Msgs:               msgs,
			KnownContextLength: intPtr(5000),
			MaxTokens:          512,
			SupportsImages:     false,
		})
		if err != nil {
			t.Fatalf("compile: %v", err)
		}
		if !result.DidPrune {
			t.Fatalf("expected didPrune to be true")
		}
		found := false
		for _, message := range result.CompiledChatMessages {
			if message.Role == "tool" {
				if text, ok := message.Content.(string); ok && util.ToolOutputExcerptMarkerPattern.MatchString(text) {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("expected an excerpt marker in a tool message")
		}
	})
}
