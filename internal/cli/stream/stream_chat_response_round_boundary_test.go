// 轮边界交付测试：工具轮后触发 OnRoundBoundary，最终回答后不触发。
//
// 来源：extensions/cli/src/stream/streamChatResponse.roundBoundary.test.ts
package stream_test

import (
	"context"
	"testing"

	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func roundBoundaryStreams(toolRounds int) *testLlmApi {
	var llm *testLlmApi
	llm = &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		if llm.requestCount() <= toolRounds {
			name := "Read"
			args := `{"filepath":"/x.txt"}`
			return testStreamOf(testToolCallChunk("call_1", &name, &args))
		}
		return testStreamOf(testContentChunk("Done"))
	}}
	return llm
}

func roundBoundaryFixture(t *testing.T) {
	t.Helper()
	tool := testReadTool()
	tool.Run = func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
		return "ok", nil
	}
	setupTestToolSelection(t, tool)
	prev := stream.FirePreToolUseHook
	stream.FirePreToolUseHook = func(_ context.Context, _ string, args any, _ string, _ context.Context) stream.PreToolUseHookResult {
		return stream.PreToolUseHookResult{UpdatedInput: args.(map[string]any)}
	}
	t.Cleanup(func() { stream.FirePreToolUseHook = prev })
}

func TestRoundBoundaryFiresAfterToolRoundNotFinalAnswer(t *testing.T) {
	roundBoundaryFixture(t)
	calls := 0
	_, err := stream.StreamChatResponse(
		context.Background(),
		testUserHistory("Hello"),
		testModel("gpt-4"),
		roundBoundaryStreams(1),
		context.Background(),
		&stream.StreamCallbacks{OnRoundBoundary: func(context.Context) (bool, error) {
			calls++
			return false, nil
		}},
		false,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if calls != 1 {
		t.Fatalf("boundary calls = %d, want 1", calls)
	}
}

func TestRoundBoundaryWaitsForContinuingRounds(t *testing.T) {
	roundBoundaryFixture(t)
	calls := 0
	llm := roundBoundaryStreams(2)
	_, err := stream.StreamChatResponse(
		context.Background(),
		testUserHistory("Hello"),
		testModel("gpt-4"),
		llm,
		context.Background(),
		&stream.StreamCallbacks{OnRoundBoundary: func(context.Context) (bool, error) {
			calls++
			return calls == 1, nil
		}},
		false,
		nil,
		nil,
	)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if calls != 2 || llm.requestCount() != 3 {
		t.Fatalf("calls = %d, requests = %d", calls, llm.requestCount())
	}
}
