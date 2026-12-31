// 后台压缩准备的测试：准备、合并、失效、失败重试、取消、超时与放弃。
//
// 来源：extensions/cli/src/compaction/asyncCompaction.test.ts
package compaction

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
)

func asyncItem(role, content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: role, Content: content}, ContextItems: []core.ContextItemWithID{}}
}

func asyncResult(history []core.ChatHistoryItem) *corecompaction.CompactionResult {
	return &corecompaction.CompactionResult{
		CompactedHistory:  history,
		CompactionIndex:   1,
		CompactionContent: "summary",
	}
}

func waitPrepared(prepared *corecompaction.PreparedCompaction) {
	if prepared != nil {
		prepared.Wait()
	}
}

func TestAsyncCompactionPreparesInBackgroundAndMergesLaterItems(t *testing.T) {
	manager := corecompaction.NewAsyncCompactionManager()
	session := struct{ name string }{"s"}
	snapshot := []core.ChatHistoryItem{asyncItem("system", "s"), asyncItem("user", "a")}
	summary := asyncItem("assistant", "summary")
	// 用闸门把后台准备卡在 preparing，避免 goroutine 抢在断言前跑完。
	release := make(chan struct{})
	prepared := manager.MaybePrepare(session, snapshot, func(ctx context.Context) (*corecompaction.CompactionResult, error) {
		<-release
		return asyncResult([]core.ChatHistoryItem{snapshot[0], summary}), nil
	}, nil)
	if got := manager.Status(session).Status; got != corecompaction.AsyncCompactionPreparing {
		close(release)
		t.Fatalf("status while preparing = %q", got)
	}
	close(release)
	waitPrepared(prepared)
	if got := manager.Status(session).Status; got != corecompaction.AsyncCompactionReady {
		t.Fatalf("status after prepare = %q", got)
	}

	tail := []core.ChatHistoryItem{asyncItem("user", "b"), asyncItem("assistant", "c")}
	current := append(append([]core.ChatHistoryItem{}, snapshot...), tail...)
	merged := corecompaction.MergePreparedCompaction(prepared, current)
	want := append([]core.ChatHistoryItem{snapshot[0], summary}, tail...)
	if !reflect.DeepEqual(merged, want) {
		t.Fatalf("merged = %#v, want %#v", merged, want)
	}
}

func TestAsyncCompactionDoesNotStartSecondPreparationWhileReady(t *testing.T) {
	manager := corecompaction.NewAsyncCompactionManager()
	session := struct{ name string }{"s"}
	var calls atomic.Int32
	run := func(ctx context.Context) (*corecompaction.CompactionResult, error) {
		calls.Add(1)
		return asyncResult(nil), nil
	}
	manager.MaybePrepare(session, []core.ChatHistoryItem{asyncItem("user", "a")}, run, nil)
	// 让第一次准备完成并进入 ready 状态。
	deadline := time.Now().Add(time.Second)
	for manager.Status(session).Status != corecompaction.AsyncCompactionReady && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	manager.MaybePrepare(session, []core.ChatHistoryItem{asyncItem("user", "a"), asyncItem("user", "b")}, run, nil)
	if got := calls.Load(); got != 1 {
		t.Fatalf("run calls = %d, want 1", got)
	}
}

func TestAsyncCompactionDiscardsSnapshotThatNoLongerPrefixesHistory(t *testing.T) {
	manager := corecompaction.NewAsyncCompactionManager()
	session := struct{ name string }{"s"}
	snapshot := []core.ChatHistoryItem{asyncItem("user", "a")}
	prepared := manager.MaybePrepare(session, snapshot, func(ctx context.Context) (*corecompaction.CompactionResult, error) {
		return asyncResult([]core.ChatHistoryItem{asyncItem("assistant", "summary")}), nil
	}, nil)
	waitPrepared(prepared)
	if merged := corecompaction.MergePreparedCompaction(prepared, []core.ChatHistoryItem{asyncItem("user", "edited")}); merged != nil {
		t.Fatalf("merge = %#v, want nil", merged)
	}
	if corecompaction.HistoryExtendsSnapshot(snapshot, []core.ChatHistoryItem{}) {
		t.Fatal("empty history must not extend a non-empty snapshot")
	}
}

func TestAsyncCompactionFailureRecordedAndRetriedOnlyAfterHistoryGrows(t *testing.T) {
	manager := corecompaction.NewAsyncCompactionManager()
	session := struct{ name string }{"s"}
	var calls atomic.Int32
	run := func(ctx context.Context) (*corecompaction.CompactionResult, error) {
		calls.Add(1)
		return nil, errors.New("summarizer down")
	}
	first := manager.MaybePrepare(session, []core.ChatHistoryItem{asyncItem("user", "a")}, run, nil)
	waitPrepared(first)
	if got := manager.Status(session).Status; got != corecompaction.AsyncCompactionFailed {
		t.Fatalf("status = %q, want failed", got)
	}
	manager.MaybePrepare(session, []core.ChatHistoryItem{asyncItem("user", "a")}, run, nil)
	if got := calls.Load(); got != 1 {
		t.Fatalf("run calls after same snapshot = %d, want 1", got)
	}
	retried := manager.MaybePrepare(session, []core.ChatHistoryItem{asyncItem("user", "a"), asyncItem("user", "b")}, run, nil)
	waitPrepared(retried)
	if got := calls.Load(); got != 2 {
		t.Fatalf("run calls after history grew = %d, want 2", got)
	}
}

func TestAsyncCompactionDeclinedRunIsBlockedNotFailed(t *testing.T) {
	manager := corecompaction.NewAsyncCompactionManager()
	session := struct{ name string }{"s"}
	prepared := manager.MaybePrepare(session, []core.ChatHistoryItem{asyncItem("user", "a")}, func(ctx context.Context) (*corecompaction.CompactionResult, error) {
		return nil, nil
	}, nil)
	waitPrepared(prepared)
	if got := manager.Status(session).Status; got != corecompaction.AsyncCompactionBlocked {
		t.Fatalf("status = %q, want blocked", got)
	}
}

func TestAsyncCompactionCancelAbortsBackgroundRun(t *testing.T) {
	manager := corecompaction.NewAsyncCompactionManager()
	session := struct{ name string }{"s"}
	var aborted atomic.Bool
	prepared := manager.MaybePrepare(session, []core.ChatHistoryItem{asyncItem("user", "a")}, func(ctx context.Context) (*corecompaction.CompactionResult, error) {
		<-ctx.Done()
		aborted.Store(true)
		return nil, nil
	}, nil)
	if !manager.Cancel(session) {
		t.Fatal("cancel = false, want true")
	}
	waitPrepared(prepared)
	if !aborted.Load() {
		t.Fatal("background run was not aborted")
	}
	if got := manager.Status(session).Status; got != corecompaction.AsyncCompactionIdle {
		t.Fatalf("status after cancel = %q, want idle", got)
	}
}

func TestAsyncCompactionTimeoutAbortsHungSummarizer(t *testing.T) {
	manager := corecompaction.NewAsyncCompactionManager()
	session := struct{ name string }{"s"}
	timeoutMs := 10
	prepared := manager.MaybePrepare(session, []core.ChatHistoryItem{asyncItem("user", "a")}, func(ctx context.Context) (*corecompaction.CompactionResult, error) {
		<-ctx.Done()
		return nil, nil
	}, &corecompaction.AsyncCompactionPrepareOptions{TimeoutMs: &timeoutMs})
	waitPrepared(prepared)
	if got := manager.Status(session).Status; got != corecompaction.AsyncCompactionFailed {
		t.Fatalf("status after timeout = %q, want failed", got)
	}
}

func TestAsyncCompactionAbandonedSummaryNeverMerges(t *testing.T) {
	manager := corecompaction.NewAsyncCompactionManager()
	session := struct{ name string }{"s"}
	snapshot := []core.ChatHistoryItem{asyncItem("user", "a")}
	prepared := manager.MaybePrepare(session, snapshot, func(ctx context.Context) (*corecompaction.CompactionResult, error) {
		result := asyncResult(snapshot)
		result.Abandoned = true
		return result, nil
	}, nil)
	waitPrepared(prepared)
	if merged := corecompaction.MergePreparedCompaction(prepared, snapshot); merged != nil {
		t.Fatalf("abandoned merge = %#v, want nil", merged)
	}
}
