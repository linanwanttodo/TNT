// 上下文溢出恢复测试：强制压缩后重试同一轮，耗尽次数时带 provider 原因报错。
//
// 来源：extensions/cli/src/stream/streamChatResponse.overflow.test.ts
package stream_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/loop"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

const overflowMessage = "400 prompt is too long: 210000 tokens > 200000 maximum"

func overflowHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{
		{Message: core.ChatMessage{Role: "user", Content: "Hello"}},
		{Message: core.ChatMessage{Role: "assistant", Content: "Hi"}},
		{Message: core.ChatMessage{Role: "user", Content: "Keep going"}},
	}
}

func overflowThenAnswer() *testLlmApi {
	var llm *testLlmApi
	llm = &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		if llm.requestCount() == 1 {
			return testStreamError(errors.New(overflowMessage))
		}
		return testStreamOf(testChunkWithFinish("recovered after shrinking", "stop"))
	}}
	return llm
}

func alwaysOverflow() *testLlmApi {
	return &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamError(errors.New(overflowMessage))
	}}
}

func TestOverflowCompactsAndRetriesRefusedRound(t *testing.T) {
	llm := overflowThenAnswer()
	response, err := stream.StreamChatResponse(context.Background(), overflowHistory(), testModel("gpt-4"), llm, context.Background(), nil, false, nil, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if !strings.Contains(response, "recovered after shrinking") {
		t.Fatalf("response = %q", response)
	}
	if llm.requestCount() < 2 {
		t.Fatalf("requests = %d, want at least 2", llm.requestCount())
	}
}

func TestOverflowAnnouncesCompactionRetry(t *testing.T) {
	llm := overflowThenAnswer()
	var notices []string
	response, err := stream.StreamChatResponse(context.Background(), overflowHistory(), testModel("gpt-4"), llm, context.Background(), &stream.StreamCallbacks{
		OnSystemMessage: func(message string) { notices = append(notices, message) },
	}, false, nil, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if !strings.Contains(response, "recovered after shrinking") {
		t.Fatalf("response = %q", response)
	}
	found := false
	for _, notice := range notices {
		if strings.Contains(notice, "Context window overflow") && strings.Contains(notice, "1/"+itoa(loop.OverflowRecoveries)) {
			found = true
		}
	}
	if !found {
		t.Fatalf("notices = %#v", notices)
	}
}

func TestOverflowGivesUpAfterBoundedAttempts(t *testing.T) {
	llm := alwaysOverflow()
	_, err := stream.StreamChatResponse(context.Background(), overflowHistory(), testModel("gpt-4"), llm, context.Background(), nil, false, nil, nil)
	if err == nil || !strings.Contains(err.Error(), "prompt is too long") {
		t.Fatalf("error = %v", err)
	}
	if llm.requestCount() < 1+loop.OverflowRecoveries {
		t.Fatalf("requests = %d, want at least %d", llm.requestCount(), 1+loop.OverflowRecoveries)
	}
}
