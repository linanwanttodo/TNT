// 循环终止测试：步数上限、短工具轮不误判无进展、超过 128 轮、用户中止、
// 重复输出检测与截断提示。
//
// 来源：extensions/cli/src/stream/streamChatResponse.termination.test.ts
package stream_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/loop"
	stream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

func endlessToolCallStream() *testLlmApi {
	name := "noop"
	args := "{}"
	return &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		return testStreamOf(testToolCallChunk("call_noop", &name, &args))
	}}
}

func maxStepsLimits(steps int) *loop.TurnBudgetLimits {
	return &loop.TurnBudgetLimits{MaxSteps: &steps}
}

func runTerminationScenario(t *testing.T, llm apis.BaseLlmApi, abort context.Context, callbacks *stream.StreamCallbacks, limits *loop.TurnBudgetLimits) (string, error) {
	t.Helper()
	if abort == nil {
		abort = context.Background()
	}
	return stream.StreamChatResponse(context.Background(), testUserHistory("Hello"), testModel("gpt-4"), llm, abort, callbacks, false, limits, nil)
}

func TestTerminationStopsAtStepCeiling(t *testing.T) {
	var reasons []loop.TerminationReason
	_, err := runTerminationScenario(t, endlessToolCallStream(), nil, &stream.StreamCallbacks{
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			reasons = append(reasons, reason)
		},
	}, maxStepsLimits(4))
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(reasons) != 1 || reasons[0] != loop.TerminationMaxSteps {
		t.Fatalf("reasons = %#v", reasons)
	}
}

func TestTerminationKeepsRunningShortToolRounds(t *testing.T) {
	var reasons []loop.TerminationReason
	_, err := runTerminationScenario(t, endlessToolCallStream(), nil, &stream.StreamCallbacks{
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			reasons = append(reasons, reason)
		},
	}, maxStepsLimits(6))
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(reasons) != 1 || reasons[0] != loop.TerminationMaxSteps {
		t.Fatalf("reasons = %#v", reasons)
	}
}

func TestTerminationRunsPast128ToolRoundsWithoutCeiling(t *testing.T) {
	name := "noop"
	args := "{}"
	var llm *testLlmApi
	llm = &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		if llm.requestCount() <= 150 {
			return testStreamOf(testToolCallChunk("call_noop", &name, &args))
		}
		return testStreamOf(testChunkWithFinish("Finished after 150 tool rounds", "stop"))
	}}
	var reasons []loop.TerminationReason
	response, err := runTerminationScenario(t, llm, nil, &stream.StreamCallbacks{
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			reasons = append(reasons, reason)
		},
	}, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if llm.requestCount() != 151 {
		t.Fatalf("requests = %d, want 151", llm.requestCount())
	}
	if len(reasons) != 1 || reasons[0] != loop.TerminationNoToolCalls {
		t.Fatalf("reasons = %#v", reasons)
	}
	if !strings.Contains(response, "Finished after 150 tool rounds") {
		t.Fatalf("response = %q", response)
	}
}

func TestTerminationStopsWhenTurnAborted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var reasons []loop.TerminationReason
	_, err := runTerminationScenario(t, endlessToolCallStream(), ctx, &stream.StreamCallbacks{
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			reasons = append(reasons, reason)
		},
	}, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(reasons) != 1 || reasons[0] != loop.TerminationUserAbort {
		t.Fatalf("reasons = %#v", reasons)
	}
}

func TestTerminationReturnsContentBeforeAbort(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	llm := &testLlmApi{onChat: func(context.Context, apis.ChatCompletionCreateParams) apis.Stream[apis.ChatCompletionChunk] {
		ch := make(chan apis.ChatCompletionChunk)
		errCh := make(chan error, 1)
		go func() {
			ch <- testContentChunk("partial answer")
			cancel()
			time.Sleep(5 * time.Millisecond)
			ch <- testContentChunk("discarded after abort")
			close(ch)
			errCh <- nil
		}()
		return apis.Stream[apis.ChatCompletionChunk]{Ch: ch, Err: errCh}
	}}
	var reasons []loop.TerminationReason
	response, err := runTerminationScenario(t, llm, ctx, &stream.StreamCallbacks{
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			reasons = append(reasons, reason)
		},
	}, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(reasons) != 1 || reasons[0] != loop.TerminationUserAbort {
		t.Fatalf("reasons = %#v", reasons)
	}
	if !strings.Contains(response, "partial answer") || strings.Contains(response, "discarded after abort") {
		t.Fatalf("response = %q", response)
	}
}

func TestTerminationEndsNormallyWhenModelStopsCallingTools(t *testing.T) {
	llm := testScriptedLLM([]apis.ChatCompletionChunk{testChunkWithFinish("All done", "stop")})
	var reasons []loop.TerminationReason
	response, err := runTerminationScenario(t, llm, nil, &stream.StreamCallbacks{
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			reasons = append(reasons, reason)
		},
	}, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(reasons) != 1 || reasons[0] != loop.TerminationNoToolCalls {
		t.Fatalf("reasons = %#v", reasons)
	}
	if !strings.Contains(response, "All done") {
		t.Fatalf("response = %q", response)
	}
}

func TestTerminationStopsOnRepeatedOutput(t *testing.T) {
	stuck := "the build fails because the generated client is missing the required export"
	llm := testScriptedLLM([]apis.ChatCompletionChunk{testChunkWithFinish(stuck+"\n"+stuck+"\n"+stuck+"\n", "stop")})
	var reasons []loop.TerminationReason
	_, err := runTerminationScenario(t, llm, nil, &stream.StreamCallbacks{
		OnTurnTerminated: func(reason loop.TerminationReason, _ *stream.TurnTerminatedDetail) {
			reasons = append(reasons, reason)
		},
	}, nil)
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(reasons) != 1 || reasons[0] != loop.TerminationLoopDetected {
		t.Fatalf("reasons = %#v", reasons)
	}
}

func TestTerminationGivesNoticeForTruncatedTurn(t *testing.T) {
	var notices []string
	_, err := runTerminationScenario(t, endlessToolCallStream(), nil, &stream.StreamCallbacks{
		OnTurnTerminated: func(_ loop.TerminationReason, detail *stream.TurnTerminatedDetail) {
			if detail != nil && detail.Notice != nil {
				notices = append(notices, *detail.Notice)
			}
		},
	}, maxStepsLimits(2))
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	if len(notices) == 0 || !strings.Contains(notices[0], "step limit") || !strings.Contains(notices[0], "may be incomplete") {
		t.Fatalf("notices = %#v", notices)
	}
}

func TestTerminationStopsWithoutObserver(t *testing.T) {
	response, err := runTerminationScenario(t, endlessToolCallStream(), nil, nil, maxStepsLimits(2))
	if err != nil {
		t.Fatalf("stream failed: %v", err)
	}
	_ = response
}
