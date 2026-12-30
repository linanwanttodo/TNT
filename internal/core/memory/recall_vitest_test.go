// 记忆打分与召回排序的单元测试（翻译自 core/memory/recall.vitest.ts）。
package memory

import (
	"fmt"
	"math"
	"reflect"
	"testing"
)

const recallToday = "2026-12-24"

func recallHeader(slug string, mutate func(*MemoryHeader)) MemoryHeader {
	header := MemoryHeader{
		Slug:       slug,
		FilePath:   "/memory/" + slug + ".md",
		Scope:      MemoryScopeGlobal,
		Type:       MemoryHeaderTypeProject,
		Tags:       []string{},
		Updated:    recallToday,
		Supersedes: []string{},
	}
	if mutate != nil {
		mutate(&header)
	}
	return header
}

func recallOrder(index MemoryIndex, text string) []string {
	ranked := RankMemories(index, RecallQuery{Text: text}, recallToday)
	slugs := make([]string, 0, len(ranked))
	for _, entry := range ranked {
		slugs = append(slugs, entry.Header.Slug)
	}
	return slugs
}

func TestMemoryScoring(t *testing.T) {
	index := BuildMemoryIndex([]MemoryHeader{
		recallHeader("flaky-ci", func(h *MemoryHeader) { h.Updated = "2026-06-01" }),
		recallHeader("other", func(h *MemoryHeader) {
			h.Description = "flaky"
			h.Updated = "2026-06-01"
		}),
		recallHeader("third", func(h *MemoryHeader) {
			h.Tags = []string{"flaky"}
			h.Updated = "2026-06-01"
		}),
	})
	if got := recallOrder(index, "flaky"); !reflect.DeepEqual(got, []string{"other", "third", "flaky-ci"}) {
		t.Errorf("order = %v", got)
	}

	index = BuildMemoryIndex([]MemoryHeader{
		recallHeader("one-word", func(h *MemoryHeader) {
			h.Description = "vitest pool"
			h.Updated = "2026-06-01"
		}),
		recallHeader("two-words", func(h *MemoryHeader) {
			h.Description = "vitest pool forks"
			h.Updated = "2026-06-01"
		}),
	})
	if got := recallOrder(index, "vitest pool forks"); !reflect.DeepEqual(got, []string{"two-words", "one-word"}) {
		t.Errorf("order = %v", got)
	}

	index = BuildMemoryIndex([]MemoryHeader{
		recallHeader("old", func(h *MemoryHeader) {
			h.Description = "deploy rollback"
			h.Updated = "2025-01-01"
		}),
		recallHeader("new", func(h *MemoryHeader) { h.Description = "deploy rollback" }),
		recallHeader("unrelated", func(h *MemoryHeader) { h.Description = "unrelated topic" }),
	})
	if got := recallOrder(index, "deploy rollback"); !reflect.DeepEqual(got, []string{"new", "old"}) {
		t.Errorf("order = %v", got)
	}

	index = BuildMemoryIndex([]MemoryHeader{
		recallHeader("a", func(h *MemoryHeader) { h.Description = "deploy" }),
	})
	if got := recallOrder(index, "kubernetes dashboard"); len(got) != 0 {
		t.Errorf("expected no matches, got %v", got)
	}
	if got := recallOrder(index, ""); len(got) != 0 {
		t.Errorf("expected no matches for empty query, got %v", got)
	}
}

func TestMemoryScoringAgeDecay(t *testing.T) {
	normalized := NormalizeTokens("deploy", 96)
	tokens := make(map[string]struct{}, len(normalized))
	for _, token := range normalized {
		tokens[token] = struct{}{}
	}
	fresh := ScoreMemory(recallHeader("fresh", func(h *MemoryHeader) { h.Description = "deploy" }), tokens, recallToday, "", nil)
	halfLife := ScoreMemory(recallHeader("half", func(h *MemoryHeader) {
		h.Description = "deploy"
		h.Updated = "2026-11-09"
	}), tokens, recallToday, "", nil)
	ancient := ScoreMemory(recallHeader("ancient", func(h *MemoryHeader) {
		h.Description = "deploy"
		h.Updated = "2020-01-01"
	}), tokens, recallToday, "", nil)

	ageTerm := func(entry ScoredMemory) float64 { return entry.Score - entry.Relevance }
	if ageTerm(fresh) <= 1 {
		t.Errorf("fresh age term = %v", ageTerm(fresh))
	}
	if math.Abs(ageTerm(halfLife)-0.6) > 0.01 {
		t.Errorf("half-life age term = %v", ageTerm(halfLife))
	}
	if ageTerm(ancient) >= 0.01 {
		t.Errorf("ancient age term = %v", ageTerm(ancient))
	}
	oneWord := ScoreMemory(recallHeader("one", func(h *MemoryHeader) {
		h.Description = "deploy"
		h.Updated = "2020-01-01"
	}), tokens, recallToday, "", nil)
	if oneWord.Score <= MinScore {
		t.Errorf("one word score = %v", oneWord.Score)
	}
	if RecencyHalfLifeDays != 45 {
		t.Errorf("half life = %v", RecencyHalfLifeDays)
	}
}

func TestMemoryScoringProfiles(t *testing.T) {
	index := BuildMemoryIndex([]MemoryHeader{
		recallHeader("note", func(h *MemoryHeader) {
			h.Type = MemoryHeaderTypeReference
			h.Description = "flaky test"
		}),
		recallHeader("lesson", func(h *MemoryHeader) {
			h.Type = MemoryHeaderTypeFeedback
			h.Description = "flaky test"
		}),
		recallHeader("plan", func(h *MemoryHeader) { h.Description = "flaky test" }),
	})
	debugSlugs := func() []string {
		ranked := RankMemories(index, RecallQuery{Text: "flaky test", Profile: MemoryProfileDebug}, recallToday)
		out := make([]string, 0, len(ranked))
		for _, entry := range ranked {
			out = append(out, entry.Header.Slug)
		}
		return out
	}
	if got := debugSlugs(); !reflect.DeepEqual(got, []string{"lesson", "plan", "note"}) {
		t.Errorf("debug order = %v", got)
	}
	reviewSlugs := func() []string {
		ranked := RankMemories(index, RecallQuery{Text: "flaky test", Profile: MemoryProfileReview}, recallToday)
		out := make([]string, 0, len(ranked))
		for _, entry := range ranked {
			out = append(out, entry.Header.Slug)
		}
		return out
	}
	if got := reviewSlugs(); !reflect.DeepEqual(got, []string{"note", "plan", "lesson"}) {
		t.Errorf("review order = %v", got)
	}
}

func TestMemoryScoringCapsAndDeterminism(t *testing.T) {
	many := "alpha beta gamma delta epsilon zeta"
	normalized := NormalizeTokens(many, 96)
	tokens := make(map[string]struct{}, len(normalized))
	for _, token := range normalized {
		tokens[token] = struct{}{}
	}
	score := ScoreMemory(recallHeader("long", func(h *MemoryHeader) { h.Description = many }), tokens, recallToday, "", nil)
	if score.Relevance != 6 {
		t.Errorf("relevance = %v, want 6", score.Relevance)
	}

	headers := make([]MemoryHeader, 0, 30)
	for index := 0; index < 30; index++ {
		description := "shared topic"
		if index%2 != 0 {
			description = "shared topic extra"
		}
		headers = append(headers, recallHeader(fmt.Sprintf("memory-%d", index), func(h *MemoryHeader) {
			h.Description = description
			h.Updated = fmt.Sprintf("2026-12-%02d", (index%20)+1)
		}))
	}
	first := recallOrder(BuildMemoryIndex(headers), "shared topic extra")
	reversed := make([]MemoryHeader, len(headers))
	for i := range headers {
		reversed[i] = headers[len(headers)-1-i]
	}
	second := recallOrder(BuildMemoryIndex(reversed), "shared topic extra")
	if !reflect.DeepEqual(first, second) {
		t.Errorf("order not deterministic: %v vs %v", first, second)
	}
}

func TestMemorySelection(t *testing.T) {
	index := BuildMemoryIndex([]MemoryHeader{
		recallHeader("a", func(h *MemoryHeader) { h.Description = "deploy pipeline" }),
		recallHeader("b", func(h *MemoryHeader) { h.Description = "deploy pipeline cache" }),
		recallHeader("c", func(h *MemoryHeader) { h.Description = "deploy pipeline rollback" }),
	})
	if got := SelectMemories(index, RecallQuery{Text: "deploy pipeline"}, recallToday, 2); len(got) != 2 {
		t.Errorf("limit 2 returned %d", len(got))
	}
	if got := SelectMemories(index, RecallQuery{Text: "deploy pipeline"}, recallToday, 0); len(got) != 0 {
		t.Errorf("limit 0 returned %d", len(got))
	}
	if got := BuildQueryText("/home/lin/code/my-service", "platform", "green CI"); got != "code my service platform green CI" {
		t.Errorf("query text = %q", got)
	}
	if got := BuildQueryText("/srv/app", "", ""); got != "srv app" {
		t.Errorf("query text = %q", got)
	}
}
