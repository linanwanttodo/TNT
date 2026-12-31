// 文件用途：countTokens 的等价测试（extractToolSequence 行为 + 基础计数）。
// 来源：core/llm/countTokens.vitest.ts
package llm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func userMsg(content string) core.ChatMessage {
	return core.ChatMessage{Role: "user", Content: content}
}

func assistantMsg(content string, calls ...core.ToolCall) core.ChatMessage {
	deltas := make([]core.ToolCallDelta, 0, len(calls))
	for _, call := range calls {
		fn := call.Function
		deltas = append(deltas, core.ToolCallDelta{ID: call.ID, Type: call.Type, Function: &fn})
	}
	return core.ChatMessage{Role: "assistant", Content: content, ToolCalls: deltas}
}

func toolMsg(content, toolCallID string) core.ChatMessage {
	return core.ChatMessage{Role: "tool", Content: content, ToolCallID: toolCallID}
}

func toolCallOf(id, name, args string) core.ToolCall {
	return core.ToolCall{ID: id, Type: "function", Function: core.ToolCallFunction{Name: name, Arguments: args}}
}

func TestExtractToolSequence(t *testing.T) {
	t.Run("single user message", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{userMsg("Hello world!")})
		if err != nil || len(seq) != 1 || seq[0].Role != "user" || seq[0].Content != "Hello world!" || len(remaining) != 0 {
			t.Fatalf("seq=%+v remaining=%d err=%v", seq, len(remaining), err)
		}
	})

	t.Run("single tool message with assistant", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{
			assistantMsg("I'll read the file for you.", toolCallOf("tc_1", "read_file", `{"path":"test.txt"}`)),
			toolMsg("File contents here", "tc_1"),
		})
		if err != nil || len(seq) != 2 || seq[0].Role != "assistant" || seq[1].Role != "tool" || seq[1].ToolCallID != "tc_1" || len(remaining) != 0 {
			t.Fatalf("seq=%+v remaining=%d err=%v", seq, len(remaining), err)
		}
	})

	t.Run("multiple consecutive tool messages", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{
			assistantMsg("I'll read and write files.", toolCallOf("tc_1", "read_file", `{}`), toolCallOf("tc_2", "write_file", `{}`)),
			toolMsg("File contents 1", "tc_1"),
			toolMsg("File written successfully", "tc_2"),
		})
		if err != nil || len(seq) != 3 || seq[1].ToolCallID != "tc_1" || seq[2].ToolCallID != "tc_2" || len(remaining) != 0 {
			t.Fatalf("seq=%+v remaining=%d err=%v", seq, len(remaining), err)
		}
	})

	t.Run("tool sequence with previous context", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{
			userMsg("What's in the codebase?"),
			assistantMsg("Let me search for you.", toolCallOf("tc_1", "search", `{}`)),
			toolMsg("Search results here", "tc_1"),
		})
		if err != nil || len(seq) != 2 || len(remaining) != 1 || remaining[0].Role != "user" {
			t.Fatalf("seq=%+v remaining=%+v err=%v", seq, remaining, err)
		}
	})

	t.Run("throws when tool message has no matching tool call", func(t *testing.T) {
		_, _, err := ExtractToolSequence([]core.ChatMessage{
			assistantMsg("I'll read the file for you.", toolCallOf("tc_1", "read_file", `{}`)),
			toolMsg("File contents here", "tc_2"),
		})
		if err == nil || !strings.Contains(err.Error(), `no tool call found to match tool output for id "tc_2"`) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("trailing assistant message", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{userMsg("Hello"), assistantMsg("Hi there!")})
		if err != nil || len(seq) != 1 || seq[0].Role != "assistant" || len(remaining) != 1 || remaining[0].Role != "user" {
			t.Fatalf("seq=%+v remaining=%+v err=%v", seq, remaining, err)
		}
	})

	t.Run("trailing thinking message", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{
			userMsg("Hello"),
			{Role: "thinking", Content: "Let me think about this..."},
		})
		if err != nil || len(seq) != 1 || seq[0].Role != "thinking" || len(remaining) != 1 {
			t.Fatalf("seq=%+v remaining=%d err=%v", seq, len(remaining), err)
		}
	})

	t.Run("collects full trailing thinking+assistant turn", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{
			userMsg("Hello"),
			{Role: "thinking", Content: "Let me think..."},
			assistantMsg("Hi there!"),
		})
		if err != nil || len(seq) != 2 || seq[0].Role != "thinking" || seq[1].Role != "assistant" || len(remaining) != 1 {
			t.Fatalf("seq=%+v remaining=%d err=%v", seq, len(remaining), err)
		}
	})

	t.Run("throws when messages array is empty", func(t *testing.T) {
		_, _, err := ExtractToolSequence(nil)
		if err == nil || !strings.Contains(err.Error(), "no user/tool message found") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("tool sequence without assistant message", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{toolMsg("Orphaned tool message", "tc_1")})
		if err != nil || len(seq) != 1 || seq[0].Role != "tool" || seq[0].ToolCallID != "tc_1" || len(remaining) != 0 {
			t.Fatalf("seq=%+v remaining=%d err=%v", seq, len(remaining), err)
		}
	})

	t.Run("complex tool sequence with multiple tool calls", func(t *testing.T) {
		seq, remaining, err := ExtractToolSequence([]core.ChatMessage{
			userMsg("Merge these files"),
			assistantMsg("I'll read both files and merge them.",
				toolCallOf("tc_1", "read_file", `{}`), toolCallOf("tc_2", "read_file", `{}`), toolCallOf("tc_3", "write_file", `{}`)),
			toolMsg("Contents of file1", "tc_1"),
			toolMsg("Contents of file2", "tc_2"),
			toolMsg("Files merged successfully", "tc_3"),
		})
		if err != nil || len(seq) != 4 || seq[1].ToolCallID != "tc_1" || seq[2].ToolCallID != "tc_2" || seq[3].ToolCallID != "tc_3" || len(remaining) != 1 {
			t.Fatalf("seq=%+v remaining=%d err=%v", seq, len(remaining), err)
		}
	})
}

func TestCountTokensAsyncBasic(t *testing.T) {
	ctx := context.Background()
	n, err := CountTokensAsync(ctx, "Hello world!", "gpt-4")
	if err != nil || n <= 0 {
		t.Fatalf("string count = %d err=%v", n, err)
	}
	n, err = CountTokensAsync(ctx, []core.MessagePart{{Type: "text", Text: "Hello world!"}}, "gpt-4")
	if err != nil || n <= 0 {
		t.Fatalf("part count = %d err=%v", n, err)
	}
	if err := CleanupAsyncEncoders(); err != nil {
		t.Fatalf("cleanup: %v", err)
	}
}

func TestCompileChatMessages(t *testing.T) {
	known := 100_000
	report, err := CompileChatMessages(CompileChatMessagesArgs{
		ModelName:          "gpt-4",
		Msgs:               []core.ChatMessage{{Role: "system", Content: "rules"}, userMsg("hello")},
		KnownContextLength: &known,
		MaxTokens:          4096,
		SupportsImages:     false,
	})
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	if report.DidPrune {
		t.Fatalf("short conversation should not prune")
	}
	if len(report.CompiledChatMessages) != 2 || report.CompiledChatMessages[0].Role != "system" {
		t.Fatalf("compiled = %+v", report.CompiledChatMessages)
	}
	if report.TokenBreakdown == nil || report.TokenBreakdown.ContextLength != known {
		t.Fatalf("breakdown = %+v", report.TokenBreakdown)
	}

	small := 10
	if _, err := CompileChatMessages(CompileChatMessagesArgs{
		ModelName:          "gpt-4",
		Msgs:               []core.ChatMessage{userMsg("hello")},
		KnownContextLength: &small,
		MaxTokens:          4096,
	}); err == nil {
		t.Fatalf("expected an error when there is no room for output")
	}

	t.Run("keeps only the first system message", func(t *testing.T) {
		report, err := CompileChatMessages(CompileChatMessagesArgs{
			ModelName: "gpt-4",
			Msgs: []core.ChatMessage{
				{Role: "system", Content: "rules"},
				userMsg("hello"),
				{Role: "system", Content: "second system prompt"},
				{Role: "assistant", Content: "hi"},
			},
			KnownContextLength: &known,
			MaxTokens:          4096,
			SupportsImages:     false,
		})
		if err != nil {
			t.Fatalf("compile: %v", err)
		}
		systems := 0
		for _, msg := range report.CompiledChatMessages {
			if msg.Role == "system" {
				systems++
			}
		}
		if systems != 1 || report.CompiledChatMessages[0].Content != "rules" {
			t.Fatalf("compiled should carry only the first system message: %+v", report.CompiledChatMessages)
		}
		if report.TokenBreakdown.SystemPrompt != countChatMessageTokens("gpt-4", core.ChatMessage{Role: "system", Content: "rules"}) {
			t.Fatalf("system tokens should count the first system message only: %+v", report.TokenBreakdown)
		}
	})

	t.Run("materializes attachments to path text when images are unsupported", func(t *testing.T) {
		attachmentsRoot := t.TempDir()
		t.Setenv("TNT_ATTACHMENTS_DIR", attachmentsRoot)
		attachmentPath := filepath.Join(attachmentsRoot, "notes.md")
		if err := os.WriteFile(attachmentPath, []byte("hello"), 0o600); err != nil {
			t.Fatalf("write attachment: %v", err)
		}
		report, err := CompileChatMessages(CompileChatMessagesArgs{
			ModelName: "gpt-4",
			Msgs: []core.ChatMessage{{
				Role: "user",
				Content: []core.MessagePart{{
					Type:       "attachment",
					Attachment: &core.AttachmentRef{Kind: "file", Path: attachmentPath},
				}},
			}},
			KnownContextLength: &known,
			MaxTokens:          4096,
			SupportsImages:     false,
		})
		if err != nil {
			t.Fatalf("compile: %v", err)
		}
		wantPath, err := filepath.EvalSymlinks(attachmentPath)
		if err != nil {
			t.Fatalf("resolve attachment path: %v", err)
		}
		text, _ := report.CompiledChatMessages[0].Content.(string)
		if !strings.Contains(text, wantPath) {
			t.Fatalf("attachment path should survive materialization, got %q", text)
		}
	})
}
