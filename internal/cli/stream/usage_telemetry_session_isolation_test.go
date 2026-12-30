// 回合用量账本的会话隔离测试：两个并发会话的轮次账本互不混账。
//
// 来源：extensions/cli/src/stream/usageTelemetry.sessionIsolation.test.ts
package stream_test

import (
	"sync"
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestTurnUsageLedgerSessionIsolation(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())

	// TS 的引擎上下文用 AsyncLocalStorage 给并发会话各自一个会话 id；
	// Go 账本按 CurrentEngineSessionIDHook 取当前会话，这里在每次账本操作时
	// 切换 hook 值，等价覆盖两个会话交错记账的隔离语义。
	var mu sync.Mutex
	current := ""
	previous := corestream.CurrentEngineSessionIDHook
	corestream.CurrentEngineSessionIDHook = func() string {
		mu.Lock()
		defer mu.Unlock()
		return current
	}
	t.Cleanup(func() { corestream.CurrentEngineSessionIDHook = previous })
	withSession := func(id string, fn func()) {
		mu.Lock()
		current = id
		mu.Unlock()
		fn()
	}
	recordRound := func() {
		corestream.RecordRoundAccounting(corestream.RecordRoundAccountingOptions{
			RequestStartTime: 1000,
			ResponseEndTime:  2000,
			InputTokens:      4000,
			OutputTokens:     5,
			Model:            map[string]any{"model": "test-model"},
			FullUsage: map[string]any{
				"prompt_tokens":         4000,
				"completion_tokens":     5,
				"prompt_tokens_details": map[string]any{"cached_tokens": 3900},
			},
		})
	}

	t.Run("keeps two concurrent sessions' round ledgers apart", func(t *testing.T) {
		aPeek, bPeek := 0, 0
		// 两个会话的账本操作交错出现，各自读到并结束自己的账本。
		withSession("A", corestream.BeginTurnUsage)
		withSession("B", corestream.BeginTurnUsage)

		withSession("A", func() {
			recordRound()
			aPeek = corestream.PeekTurnUsage().Rounds
			if ended := corestream.EndTurnUsage(); ended == nil || ended.Rounds != 1 {
				t.Errorf("A endTurnUsage = %+v, want rounds 1", ended)
			}
			if corestream.PeekTurnUsage() != nil {
				t.Error("A peek after end is non-nil")
			}
		})
		withSession("B", func() {
			recordRound()
			recordRound()
			bPeek = corestream.PeekTurnUsage().Rounds
			if ended := corestream.EndTurnUsage(); ended == nil || ended.Rounds != 2 {
				t.Errorf("B endTurnUsage = %+v, want rounds 2", ended)
			}
			if corestream.PeekTurnUsage() != nil {
				t.Error("B peek after end is non-nil")
			}
		})
		if aPeek != 1 {
			t.Fatalf("aPeek = %d, want 1", aPeek)
		}
		if bPeek != 2 {
			t.Fatalf("bPeek = %d, want 2", bPeek)
		}
	})
}
