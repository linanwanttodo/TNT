// finish_reason=length 的长度恢复测试：续写与截断工具调用作废。
//
// 来源：extensions/cli/src/stream/lengthRecovery.test.ts
package stream

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestClassifyLengthFinish(t *testing.T) {
	t.Run("ignores a clean finish", func(t *testing.T) {
		state := corestream.CreateLengthRecoveryState()
		got := corestream.ClassifyLengthFinish(strPtr("stop"), 0, &state)
		if got.Kind != corestream.LengthRecoveryNone {
			t.Fatalf("got %+v, want none", got)
		}
		if got := corestream.ClassifyLengthFinish(nil, 2, &state); got.Kind != corestream.LengthRecoveryNone {
			t.Fatalf("got %+v, want none", got)
		}
	})

	t.Run("continues truncated text up to the bound, then reports exhaustion", func(t *testing.T) {
		state := corestream.CreateLengthRecoveryState()
		for i := 0; i < corestream.MaxLengthTextContinuations; i++ {
			got := corestream.ClassifyLengthFinish(strPtr("length"), 0, &state)
			want := corestream.LengthRecovery{Kind: corestream.LengthRecoveryContinueText, Attempt: i + 1}
			if got != want {
				t.Fatalf("attempt %d: got %+v, want %+v", i+1, got, want)
			}
			state.TextContinuations++
		}
		got := corestream.ClassifyLengthFinish(strPtr("length"), 0, &state)
		want := corestream.LengthRecovery{Kind: corestream.LengthRecoveryExhausted, WithToolCalls: false}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})

	t.Run("voids truncated tool calls up to the bound, then reports exhaustion", func(t *testing.T) {
		state := corestream.CreateLengthRecoveryState()
		for i := 0; i < corestream.MaxLengthToolRetries; i++ {
			got := corestream.ClassifyLengthFinish(strPtr("length"), 1, &state)
			want := corestream.LengthRecovery{Kind: corestream.LengthRecoveryVoidTools, Attempt: i + 1}
			if got != want {
				t.Fatalf("attempt %d: got %+v, want %+v", i+1, got, want)
			}
			state.ToolRetries++
		}
		got := corestream.ClassifyLengthFinish(strPtr("length"), 1, &state)
		want := corestream.LengthRecovery{Kind: corestream.LengthRecoveryExhausted, WithToolCalls: true}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestIsLengthFinishReason(t *testing.T) {
	t.Run("recognizes the finish reasons providers use for a truncated reply", func(t *testing.T) {
		for _, reason := range []string{"length", "max_tokens", "max_output_tokens"} {
			if !corestream.IsLengthFinishReason(strPtr(reason)) {
				t.Fatalf("isLengthFinishReason(%q) = false, want true", reason)
			}
		}
		if corestream.IsLengthFinishReason(strPtr("stop")) {
			t.Fatalf("isLengthFinishReason(stop) = true, want false")
		}
		if corestream.IsLengthFinishReason(nil) {
			t.Fatalf("isLengthFinishReason(undefined) = true, want false")
		}
	})

	t.Run("continues a reply truncated with a non-OpenAI finish reason", func(t *testing.T) {
		state := corestream.CreateLengthRecoveryState()
		got := corestream.ClassifyLengthFinish(strPtr("max_tokens"), 0, &state)
		want := corestream.LengthRecovery{Kind: corestream.LengthRecoveryContinueText, Attempt: 1}
		if got != want {
			t.Fatalf("got %+v, want %+v", got, want)
		}
	})
}

func TestVoidTruncatedToolCalls(t *testing.T) {
	t.Run("records the calls with a synthetic failure instead of executing them", func(t *testing.T) {
		history := []core.ChatHistoryItem{{
			Message:      core.ChatMessage{Role: "user", Content: "edit the file"},
			ContextItems: []core.ContextItemWithID{},
		}}
		result := corestream.VoidTruncatedToolCalls(context.Background(), corestream.VoidTruncatedToolCallsOptions{
			ToolCalls: []corestream.ToolCall{{
				ID:           "call-1",
				Name:         "Edit",
				Arguments:    map[string]any{},
				ArgumentsStr: `{"file_path": "/tmp/x", "new_str": "truncat`,
			}},
			ChatHistory: history,
			Content:     "Editing now",
		})

		if len(result) != 2 {
			t.Fatalf("history length = %d, want 2", len(result))
		}
		assistant := result[1]
		if assistant.Message.Role != "assistant" {
			t.Fatalf("role = %q, want assistant", assistant.Message.Role)
		}
		if len(assistant.ToolCallStates) != 1 {
			t.Fatalf("toolCallStates = %d, want 1", len(assistant.ToolCallStates))
		}
		state := assistant.ToolCallStates[0]
		if state.Status != "errored" {
			t.Fatalf("status = %q, want errored", state.Status)
		}
		if len(state.Output) == 0 || state.Output[0].Content != corestream.LengthToolVoidResult {
			t.Fatalf("output = %+v, want LengthToolVoidResult", state.Output)
		}
		// 截断的参数文本保留下来，让模型看到自己断在哪里。
		if len(assistant.Message.ToolCalls) == 0 {
			t.Fatalf("assistant message has no tool calls")
		}
		arguments := assistant.Message.ToolCalls[0].Function.Arguments
		if !strings.Contains(arguments, "truncat") {
			t.Fatalf("arguments = %q, want it to contain truncat", arguments)
		}
	})
}

func TestAppendLengthContinuation(t *testing.T) {
	t.Run("appends the synthetic continue instruction as a user message", func(t *testing.T) {
		history := []core.ChatHistoryItem{{
			Message:      core.ChatMessage{Role: "assistant", Content: "partial"},
			ContextItems: []core.ContextItemWithID{},
		}}
		result := corestream.AppendLengthContinuation(context.Background(), history)
		if len(result) != 2 {
			t.Fatalf("history length = %d, want 2", len(result))
		}
		want := core.ChatMessage{Role: "user", Content: corestream.LengthContinuationInstruction}
		got := result[1].Message
		if got.Role != want.Role || got.Content != want.Content {
			t.Fatalf("message = %+v, want %+v", got, want)
		}
	})
}
