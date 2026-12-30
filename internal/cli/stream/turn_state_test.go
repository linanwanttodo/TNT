// 单回合状态测试：跨轮沿用同一系统提示词序列，并记录压缩与请求完成后的标志。
//
// 来源：extensions/cli/src/stream/turnState.test.ts
package stream_test

import (
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestStateOneTurnOwns(t *testing.T) {
	t.Run("continues the same system prompt series across turns", func(t *testing.T) {
		corestream.ResetSystemPromptSeries("series-test")
		first := corestream.CreateTurnState(nil, "series-test", "")
		previous := "sent earlier"
		request := "sent earlier"
		first.SystemPrompt.Previous = &previous
		first.SystemPrompt.Request = &request
		first.SystemPrompt.Updates = []string{"update"}

		next := corestream.CreateTurnState(nil, "series-test", "")
		if next.SystemPrompt != first.SystemPrompt {
			t.Fatal("next turn did not borrow the same series object")
		}
	})

	t.Run("remembers that a compaction rewrote the history", func(t *testing.T) {
		state := corestream.CreateTurnState(nil, "", "")
		corestream.NoteCompaction(state)
		if !state.CompactionOccurred {
			t.Fatal("compactionOccurred = false, want true")
		}
		if !state.HistoryRewritten {
			t.Fatal("historyRewritten = false, want true")
		}
	})

	t.Run("clears the rewritten flag once a request has gone out", func(t *testing.T) {
		state := corestream.CreateTurnState(nil, "", "")
		corestream.NoteCompaction(state)
		corestream.NoteRequestCompleted(state)
		if state.ColdTurn {
			t.Fatal("coldTurn = true, want false")
		}
		if state.HistoryRewritten {
			t.Fatal("historyRewritten = true, want false")
		}
	})
}
