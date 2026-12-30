// 会话级系统提示词序列测试：同一对话跨轮共享状态，不同对话与委托覆盖互相隔离。
//
// 来源：extensions/cli/src/stream/systemPromptSeries.test.ts
package stream_test

import (
	"testing"

	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestSessionScopedSystemPromptSeries(t *testing.T) {
	t.Run("hands the same state back across turns of one conversation", func(t *testing.T) {
		corestream.ResetSystemPromptSeries("s1")
		first := corestream.SystemPromptSeriesState("s1", "")
		head := "the cached head"
		first.Previous = &head
		if corestream.SystemPromptSeriesState("s1", "") != first {
			t.Fatal("state was not shared across turns")
		}
	})

	t.Run("keeps conversations apart", func(t *testing.T) {
		corestream.ResetSystemPromptSeries("a")
		corestream.ResetSystemPromptSeries("b")
		if corestream.SystemPromptSeriesState("a", "") == corestream.SystemPromptSeriesState("b", "") {
			t.Fatal("different conversations share a series")
		}
	})

	t.Run("gives a delegated override its own series, not the parent's", func(t *testing.T) {
		corestream.ResetSystemPromptSeries("parent")
		parent := corestream.SystemPromptSeriesState("parent", "")
		child := corestream.SystemPromptSeriesState("parent", "you are a subagent")
		if child == parent {
			t.Fatal("override shares the parent series")
		}
		childHead := "child head"
		child.Previous = &childHead
		if parent.Previous != nil {
			t.Fatalf("parent.previous = %v, want nil", *parent.Previous)
		}
	})

	t.Run("drops every series of a conversation on reset, overrides included", func(t *testing.T) {
		corestream.SystemPromptSeriesState("s2", "")
		corestream.SystemPromptSeriesState("s2", "subagent prompt")
		corestream.ResetSystemPromptSeries("s2")
		if got := corestream.SystemPromptSeriesState("s2", "").Previous; got != nil {
			t.Fatalf("previous = %v, want nil", *got)
		}
	})

	t.Run("keeps the conversation making rounds and evicts only stale entries", func(t *testing.T) {
		corestream.ResetSystemPromptSeries("live")
		live := corestream.SystemPromptSeriesState("live", "")
		head := "the live head"
		live.Previous = &head
		for i := 0; i < 40; i++ {
			corestream.SystemPromptSeriesState("filler-"+itoaSmall(i), "")
			if corestream.SystemPromptSeriesState("live", "") != live {
				t.Fatalf("live series evicted at filler %d", i)
			}
		}
	})

	t.Run("clears one series' section baselines without touching the series itself", func(t *testing.T) {
		corestream.ResetSystemPromptSeries("rewind")
		state := corestream.SystemPromptSeriesState("rewind", "")
		baselines := corestream.CreateSectionBaselines()
		baselines.ByID["base"] = corestream.SectionBaseline{
			Prefix: corestream.SectionPrefixBaseline{
				Snapshot: corestream.SectionSnapshot{ID: "base", Hash: "h", Text: "BASE"},
			},
			Told: corestream.SectionToldBaseline{
				Snapshot: corestream.SectionSnapshot{ID: "base", Hash: "h", Text: "BASE"},
				Via:      "prefix",
			},
		}
		state.Sections = baselines
		head := "the remembered head"
		state.Previous = &head

		corestream.ClearSeriesSectionBaselines("rewind", "")

		if len(baselines.ByID) != 0 {
			t.Fatalf("baselines.ByID size = %d, want 0", len(baselines.ByID))
		}
		if state.Previous == nil || *state.Previous != "the remembered head" {
			t.Fatalf("previous = %v, want remembered head", state.Previous)
		}
		// 幂等，且对从未规划 section 的序列安全。
		corestream.ClearSeriesSectionBaselines("rewind", "")
		corestream.ClearSeriesSectionBaselines("never-planned", "")
	})
}

func itoaSmall(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}
