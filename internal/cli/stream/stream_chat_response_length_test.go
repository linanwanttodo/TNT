// 长度截断恢复测试：文本续写、截断工具调用作废重发、预算耗尽显式告知。
//
// 来源：extensions/cli/src/stream/streamChatResponse.length.test.ts
package stream_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func lengthTestContext(history []core.ChatHistoryItem) context.Context {
	svc := &testChatHistory{history: history, ready: true}
	return engine.WithEngineServices(context.Background(), &engine.EngineServices{ChatHistory: svc})
}

func TestLengthFinishContinuesTruncatedText(t *testing.T) {
	llm := testScriptedLLM(
		[]apis.ChatCompletionChunk{testChunkWithFinish("first half ", "length")},
		[]apis.ChatCompletionChunk{testChunkWithFinish("second half", "stop")},
	)
	response, err := stream.StreamChatResponse(lengthTestContext(testUserHistory("Write the long answer")), testUserHistory("Write the long answer"), testModel("gpt-4"), llm, context.Background(), nil, false, nil, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 2 {
		t.Fatalf("requests = %d, want 2", llm.requestCount())
	}
	if !strings.Contains(response, "first half second half") {
		t.Fatalf("response = %q", response)
	}
	secondRound := testMessagesText(llm.requestAt(1).Messages)
	if !strings.Contains(secondRound, "first half") || !strings.Contains(secondRound, stream.LengthContinuationInstruction) {
		t.Fatalf("second round messages = %q", secondRound)
	}
}

func TestLengthFinishVoidsTruncatedToolCalls(t *testing.T) {
	name := "Edit"
	args := `{"file_path": "/tmp`
	firstRound := []apis.ChatCompletionChunk{
		testToolCallChunk("call-1", &name, &args),
		testDeltaChunk(apis.ChatCompletionDelta{}, testStr("length")),
	}
	llm := testScriptedLLM(
		firstRound,
		[]apis.ChatCompletionChunk{testChunkWithFinish("done properly", "stop")},
	)
	response, err := stream.StreamChatResponse(lengthTestContext(testUserHistory("Write the long answer")), testUserHistory("Write the long answer"), testModel("gpt-4"), llm, context.Background(), nil, false, nil, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if !strings.Contains(response, "done properly") {
		t.Fatalf("response = %q", response)
	}
	secondRound := fmt.Sprintf("%#v", llm.requestAt(1).Messages)
	if !strings.Contains(secondRound, "call-1") || !strings.Contains(secondRound, stream.LengthToolVoidResult) {
		t.Fatalf("second round missing voided call: %s", secondRound)
	}
}

func TestLengthFinishStopsWhenContinuationsSpent(t *testing.T) {
	llm := testScriptedLLM([]apis.ChatCompletionChunk{testChunkWithFinish("more ", "length")})
	var notices []string
	var terminations []loop.TerminationReason
	response, err := stream.StreamChatResponse(lengthTestContext(testUserHistory("Write the long answer")), testUserHistory("Write the long answer"), testModel("gpt-4"), llm, context.Background(), &stream.StreamCallbacks{
		OnSystemMessage: func(message string) { notices = append(notices, message) },
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			terminations = append(terminations, reason)
		},
	}, false, nil, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 1+stream.MaxLengthTextContinuations {
		t.Fatalf("requests = %d, want %d", llm.requestCount(), 1+stream.MaxLengthTextContinuations)
	}
	found := false
	for _, notice := range notices {
		if strings.Contains(notice, "Response truncated") {
			found = true
		}
	}
	if !found {
		t.Fatalf("notices = %#v", notices)
	}
	if !strings.Contains(response, "Response truncated") {
		t.Fatalf("response = %q", response)
	}
	if len(terminations) != 1 || terminations[0] != loop.TerminationStreamStall {
		t.Fatalf("terminations = %#v", terminations)
	}
}
