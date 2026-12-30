// 空回复分类与恢复测试：瞬时空回复重试、仅推理与缺工具调用提示、内容过滤立即停止。
//
// 来源：extensions/cli/src/stream/streamChatResponse.emptyResponse.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/loop"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func runEmptyResponseScenario(t *testing.T, llm apis.BaseLlmApi, callbacks *stream.StreamCallbacks) (string, error) {
	t.Helper()
	return stream.StreamChatResponse(
		context.Background(),
		testUserHistory("Explain the failure"),
		testModel("gpt-4"),
		llm,
		context.Background(),
		callbacks,
		false,
		nil,
		nil,
	)
}

func emptyChunk(finish string, reasoning string) apis.ChatCompletionChunk {
	delta := apis.ChatCompletionDelta{}
	if reasoning != "" {
		delta.ReasoningContent = &reasoning
	}
	return testDeltaChunk(delta, &finish)
}

func TestEmptyResponseRetriesTransientStop(t *testing.T) {
	llm := testScriptedLLM(
		[]apis.ChatCompletionChunk{emptyChunk("stop", "")},
		[]apis.ChatCompletionChunk{testChunkWithFinish("recovered answer", "stop")},
	)
	var notices []string
	response, err := runEmptyResponseScenario(t, llm, &stream.StreamCallbacks{
		OnSystemMessage: func(message string) { notices = append(notices, message) },
	})
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 2 {
		t.Fatalf("requests = %d, want 2", llm.requestCount())
	}
	if !strings.Contains(response, "recovered answer") {
		t.Fatalf("response = %q", response)
	}
	found := false
	for _, notice := range notices {
		if strings.Contains(notice, "empty reply") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notices = %#v", notices)
	}
}

func TestEmptyResponseNudgesReasoningOnlyReply(t *testing.T) {
	llm := testScriptedLLM(
		[]apis.ChatCompletionChunk{emptyChunk("stop", "I am still thinking")},
		[]apis.ChatCompletionChunk{testChunkWithFinish("final answer", "stop")},
	)
	response, err := runEmptyResponseScenario(t, llm, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if !strings.Contains(response, "final answer") {
		t.Fatalf("response = %q", response)
	}
	if !strings.Contains(testMessagesText(llm.requestAt(1).Messages), stream.ReasoningOnlyNudge) {
		t.Fatal("second request missing reasoning-only nudge")
	}
}

func TestEmptyResponseNudgesMissingToolCall(t *testing.T) {
	llm := testScriptedLLM(
		[]apis.ChatCompletionChunk{emptyChunk("tool_calls", "")},
		[]apis.ChatCompletionChunk{testChunkWithFinish("calling properly", "stop")},
	)
	_, err := runEmptyResponseScenario(t, llm, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 2 {
		t.Fatalf("requests = %d, want 2", llm.requestCount())
	}
	if !strings.Contains(testMessagesText(llm.requestAt(1).Messages), stream.ToolBlockedNudge) {
		t.Fatal("second request missing tool-blocked nudge")
	}
}

func TestEmptyResponseStopsOnContentFilter(t *testing.T) {
	llm := testScriptedLLM([]apis.ChatCompletionChunk{emptyChunk("content_filter", "")})
	var notices []string
	var terminations []loop.TerminationReason
	_, err := runEmptyResponseScenario(t, llm, &stream.StreamCallbacks{
		OnSystemMessage: func(message string) { notices = append(notices, message) },
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			terminations = append(terminations, reason)
		},
	})
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 1 {
		t.Fatalf("requests = %d, want 1", llm.requestCount())
	}
	if len(terminations) != 1 || terminations[0] != loop.TerminationContentFiltered {
		t.Fatalf("terminations = %#v", terminations)
	}
	found := false
	for _, notice := range notices {
		if strings.Contains(notice, "content filter") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notices = %#v", notices)
	}
}

func TestEmptyResponseDoesNotRetryUnknownFinishReason(t *testing.T) {
	llm := testScriptedLLM([]apis.ChatCompletionChunk{emptyChunk("mystery", "")})
	var terminations []loop.TerminationReason
	_, err := runEmptyResponseScenario(t, llm, &stream.StreamCallbacks{
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			terminations = append(terminations, reason)
		},
	})
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 1 {
		t.Fatalf("requests = %d, want 1", llm.requestCount())
	}
	if len(terminations) != 1 || terminations[0] != loop.TerminationEmptyResponse {
		t.Fatalf("terminations = %#v", terminations)
	}
}

func TestEmptyResponseGivesUpAfterBoundedRetries(t *testing.T) {
	llm := testScriptedLLM([]apis.ChatCompletionChunk{emptyChunk("stop", "")})
	var notices []string
	var terminations []loop.TerminationReason
	_, err := runEmptyResponseScenario(t, llm, &stream.StreamCallbacks{
		OnSystemMessage: func(message string) { notices = append(notices, message) },
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			terminations = append(terminations, reason)
		},
	})
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 1+stream.MaxEmptyResponseRetries {
		t.Fatalf("requests = %d, want %d", llm.requestCount(), 1+stream.MaxEmptyResponseRetries)
	}
	if len(terminations) != 1 || terminations[0] != loop.TerminationNoToolCalls {
		t.Fatalf("terminations = %#v", terminations)
	}
	if len(notices) == 0 || !strings.Contains(notices[len(notices)-1], "after retries") {
		t.Fatalf("notices = %#v", notices)
	}
}
