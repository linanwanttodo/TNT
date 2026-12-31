// 工具并发调度测试：只读并行、写工具独占、结果按调用顺序回填、失败取消兄弟。
package stream

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func schedulerPermissions() *permissions.ToolPermissions {
	return &permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "*", Permission: permissions.PermissionAllow},
	}}
}

func schedulerCall(
	id string,
	name string,
	readonly bool,
	run func(args map[string]any, runCtx *tools.ToolRunContext) (tools.ToolRunResult, error),
) tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{ID: id, Name: name, Arguments: map[string]any{}},
		Tool: tools.Tool{
			Name:     name,
			Readonly: readonly,
			Run:      run,
		},
	}
}

func TestReadOnlyToolsRunInParallel(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	var once sync.Once
	barrier := func(runCtx *tools.ToolRunContext) error {
		started <- struct{}{}
		once.Do(func() {
			go func() {
				for i := 0; i < 2; i++ {
					select {
					case <-started:
					case <-runCtx.Signal.Done():
						close(release)
						return
					}
				}
				close(release)
			}()
		})
		select {
		case <-release:
			return nil
		case <-runCtx.Signal.Done():
			return tools.ThrowIfAborted(runCtx.Signal)
		case <-time.After(3 * time.Second):
			return errors.New("read-only tools did not run in parallel")
		}
	}

	calls := []tools.PreprocessedToolCall{
		schedulerCall("call_a", "Read", true, func(_ map[string]any, runCtx *tools.ToolRunContext) (tools.ToolRunResult, error) {
			if err := barrier(runCtx); err != nil {
				return nil, err
			}
			return "a", nil
		}),
		schedulerCall("call_b", "Read", true, func(_ map[string]any, runCtx *tools.ToolRunContext) (tools.ToolRunResult, error) {
			if err := barrier(runCtx); err != nil {
				return nil, err
			}
			return "b", nil
		}),
	}
	result := ExecuteStreamedToolCalls(context.Background(), calls, nil, true, nil, &ToolExecutionOptions{Permissions: schedulerPermissions()})
	if len(result.ChatHistoryEntries) != 2 {
		t.Fatalf("entries = %d, want 2", len(result.ChatHistoryEntries))
	}
	for _, entry := range result.ChatHistoryEntries {
		if entry.Status != "done" {
			t.Fatalf("entry %s status = %s, want done", entry.ToolCallID, entry.Status)
		}
	}
}

func TestWriteToolIsExclusiveAndOrdered(t *testing.T) {
	var mu sync.Mutex
	events := []string{}
	record := func(event string) {
		mu.Lock()
		events = append(events, event)
		mu.Unlock()
	}
	readRun := func(value string) func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
		return func(_ map[string]any, _ *tools.ToolRunContext) (tools.ToolRunResult, error) {
			record("read-start:" + value)
			time.Sleep(20 * time.Millisecond)
			record("read-end:" + value)
			return value, nil
		}
	}
	writeRun := func(value string) func(map[string]any, *tools.ToolRunContext) (tools.ToolRunResult, error) {
		return func(_ map[string]any, _ *tools.ToolRunContext) (tools.ToolRunResult, error) {
			record("write-start:" + value)
			time.Sleep(20 * time.Millisecond)
			record("write-end:" + value)
			return value, nil
		}
	}

	calls := []tools.PreprocessedToolCall{
		schedulerCall("call_read", "Read", true, readRun("r")),
		schedulerCall("call_write", "Write", false, writeRun("w")),
	}
	ExecuteStreamedToolCalls(context.Background(), calls, nil, true, nil, &ToolExecutionOptions{Permissions: schedulerPermissions()})

	mu.Lock()
	defer mu.Unlock()
	want := []string{"read-start:r", "read-end:r", "write-start:w", "write-end:w"}
	if len(events) != len(want) {
		t.Fatalf("events = %v, want %v", events, want)
	}
	for i := range want {
		if events[i] != want[i] {
			t.Fatalf("events = %v, want %v", events, want)
		}
	}
}

func TestResultsFillBackInCallOrder(t *testing.T) {
	started := make(chan struct{})
	var mu sync.Mutex
	order := []string{}
	callbacks := &StreamCallbacks{
		OnToolResult: func(_ string, _ string, _ core.ToolStatus, toolCallID string, _ any) {
			mu.Lock()
			order = append(order, toolCallID)
			mu.Unlock()
		},
	}

	slow := schedulerCall("call_slow", "Read", true, func(_ map[string]any, runCtx *tools.ToolRunContext) (tools.ToolRunResult, error) {
		close(started)
		select {
		case <-time.After(40 * time.Millisecond):
		case <-runCtx.Signal.Done():
			return nil, tools.ThrowIfAborted(runCtx.Signal)
		}
		return "slow", nil
	})
	fast := schedulerCall("call_fast", "Read", true, func(_ map[string]any, _ *tools.ToolRunContext) (tools.ToolRunResult, error) {
		<-started
		return "fast", nil
	})

	result := ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{slow, fast}, callbacks, true, nil, &ToolExecutionOptions{Permissions: schedulerPermissions()})
	if len(result.ChatHistoryEntries) != 2 {
		t.Fatalf("entries = %d, want 2", len(result.ChatHistoryEntries))
	}
	if result.ChatHistoryEntries[0].ToolCallID != "call_slow" || result.ChatHistoryEntries[1].ToolCallID != "call_fast" {
		t.Fatalf("entries out of order: %s, %s", result.ChatHistoryEntries[0].ToolCallID, result.ChatHistoryEntries[1].ToolCallID)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 2 || order[0] != "call_slow" || order[1] != "call_fast" {
		t.Fatalf("callback order = %v, want [call_slow call_fast]", order)
	}
}

func TestSiblingCancelledWhenBatchCallFails(t *testing.T) {
	var startedCount sync.WaitGroup
	startedCount.Add(2)
	waitBoth := func() {
		startedCount.Done()
		done := make(chan struct{})
		go func() {
			startedCount.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}

	failing := schedulerCall("call_fail", "Read", true, func(_ map[string]any, _ *tools.ToolRunContext) (tools.ToolRunResult, error) {
		waitBoth()
		return nil, errors.New("boom")
	})
	waiting := schedulerCall("call_wait", "Read", true, func(_ map[string]any, runCtx *tools.ToolRunContext) (tools.ToolRunResult, error) {
		waitBoth()
		select {
		case <-runCtx.Signal.Done():
			return nil, tools.ThrowIfAborted(runCtx.Signal)
		case <-time.After(3 * time.Second):
			return "not cancelled", nil
		}
	})
	result := ExecuteStreamedToolCalls(context.Background(), []tools.PreprocessedToolCall{waiting, failing}, nil, true, nil, &ToolExecutionOptions{Permissions: schedulerPermissions()})
	if len(result.ChatHistoryEntries) != 2 {
		t.Fatalf("entries = %d, want 2", len(result.ChatHistoryEntries))
	}
	byID := map[string]ToolResultWithStatus{}
	for _, entry := range result.ChatHistoryEntries {
		byID[entry.ToolCallID] = entry
	}
	if byID["call_fail"].Status != "errored" {
		t.Fatalf("failing status = %s, want errored", byID["call_fail"].Status)
	}
	if byID["call_wait"].Status != "canceled" {
		t.Fatalf("waiting status = %s, want canceled", byID["call_wait"].Status)
	}
}
