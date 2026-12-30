// 用户停止回合后的工具派发测试：已批准的调用不再执行，等待闸门的调用被取消。
//
// 来源：extensions/cli/src/stream/toolDispatch.abort.test.ts
package stream_test

import (
	"context"
	"sync/atomic"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func abortApprovedCall(id string, run func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error)) tools.PreprocessedToolCall {
	call := tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{ID: id, Name: "Write", Arguments: map[string]any{}, ArgumentsStr: "{}"},
		Tool:     tools.Tool{Name: "Write"},
	}
	if run != nil {
		call.Tool.Run = run
	} else {
		call.Tool.Run = func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) { return "", nil }
	}
	return call
}

func TestDispatchAfterUserStopsTurn(t *testing.T) {
	t.Run("does not execute an approved call when the signal is already aborted", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		var executed atomic.Int32
		call := abortApprovedCall("call-1", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			executed.Add(1)
			return "", nil
		})
		entries := map[int]corestream.ToolResultWithStatus{}
		corestream.DispatchApprovedCall(corestream.DispatchApprovedCallOptions{
			Ctx:            context.Background(),
			Index:          0,
			Call:           call,
			EffectiveCall:  call,
			PlannedKeys:    []string{},
			ParallelCount:  1,
			EntriesByIndex: entries,
			Signal:         ctx,
		})
		if executed.Load() != 0 {
			t.Fatalf("tool executed %d times, want 0", executed.Load())
		}
		if entries[0].Status != "canceled" {
			t.Fatalf("entries[0].Status = %q, want canceled", entries[0].Status)
		}
	})

	t.Run("does not execute a call that was waiting on the gate when the stop lands", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		firstStarted := make(chan struct{})
		releaseFirst := make(chan struct{})
		var executed atomic.Int32
		first := abortApprovedCall("call-1", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			executed.Add(1)
			close(firstStarted)
			<-releaseFirst
			return "first done", nil
		})
		second := abortApprovedCall("call-2", func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
			executed.Add(1)
			return "second done", nil
		})
		entries := map[int]corestream.ToolResultWithStatus{}
		sharedKey := []string{"write:/tmp/x"}

		firstDone := make(chan struct{})
		go func() {
			defer close(firstDone)
			corestream.DispatchApprovedCall(corestream.DispatchApprovedCallOptions{
				Ctx: context.Background(), Index: 0, Call: first, EffectiveCall: first,
				PlannedKeys: sharedKey, ParallelCount: 2, EntriesByIndex: entries, Signal: ctx,
			})
		}()
		<-firstStarted
		secondDone := make(chan struct{})
		go func() {
			defer close(secondDone)
			corestream.DispatchApprovedCall(corestream.DispatchApprovedCallOptions{
				Ctx: context.Background(), Index: 1, Call: second, EffectiveCall: second,
				PlannedKeys: sharedKey, ParallelCount: 2, EntriesByIndex: entries, Signal: ctx,
			})
		}()

		// 第一个调用已占住闸门，此时停止回合。
		cancel()
		close(releaseFirst)
		<-firstDone
		<-secondDone

		if executed.Load() != 1 {
			t.Fatalf("executed = %d, want 1", executed.Load())
		}
		if entries[1].Status != "canceled" {
			t.Fatalf("entries[1].Status = %q, want canceled", entries[1].Status)
		}
	})
}
