// 响应分片与展示收尾测试：推理通道转发与完成回调。
//
// 来源：extensions/cli/src/stream/responseChunks.test.ts
package stream_test

import (
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func TestProcessChunkForwardsReasoningContentToOnReasoning(t *testing.T) {
	var received []string
	reasoning := "weighing the options"
	chunk := apis.ChatCompletionChunk{
		Choices: []apis.ChatCompletionChunkChoice{{
			Delta: apis.ChatCompletionDelta{ReasoningContent: &reasoning},
		}},
	}
	result := stream.ProcessChunk(stream.ProcessChunkOptions{
		Chunk:        chunk,
		AiResponse:   "",
		ToolCallsMap: map[string]*stream.ToolCall{},
		IndexToIDMap: map[int]string{},
		Callbacks: &stream.StreamCallbacks{
			OnReasoning: func(delta string) { received = append(received, delta) },
		},
	})
	if len(received) != 1 || received[0] != "weighing the options" {
		t.Fatalf("onReasoning calls = %#v", received)
	}
	if result.ReasoningDelta == nil || *result.ReasoningDelta != "weighing the options" {
		t.Fatalf("reasoningDelta = %#v", result.ReasoningDelta)
	}
	if result.AiResponse != "" {
		t.Fatalf("aiResponse = %q, want empty", result.AiResponse)
	}
}

func TestHandleContentDisplayAnnouncesReasoningCompleteEvenWithNoContent(t *testing.T) {
	reasoningComplete := 0
	contentComplete := 0
	stream.HandleContentDisplay("", &stream.StreamCallbacks{
		OnReasoningComplete: func() { reasoningComplete++ },
		OnContentComplete:   func(string) { contentComplete++ },
	}, false)
	if reasoningComplete != 1 {
		t.Fatalf("onReasoningComplete calls = %d, want 1", reasoningComplete)
	}
	if contentComplete != 0 {
		t.Fatalf("onContentComplete calls = %d, want 0", contentComplete)
	}
}

func TestHandleContentDisplayReportsFinishedContent(t *testing.T) {
	var received []string
	stream.HandleContentDisplay("answer", &stream.StreamCallbacks{
		OnContentComplete: func(content string) { received = append(received, content) },
	}, false)
	if len(received) != 1 || received[0] != "answer" {
		t.Fatalf("onContentComplete calls = %#v", received)
	}
}
