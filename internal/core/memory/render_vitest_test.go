// 记忆索引块与召回块渲染的单元测试（翻译自 core/memory/render.vitest.ts）。
package memory

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"
)

const renderToday = "2026-12-24"

func renderHeader(slug string, mutate func(*MemoryHeader)) MemoryHeader {
	header := MemoryHeader{
		Slug:        slug,
		FilePath:    "/memory/" + slug + ".md",
		Scope:       MemoryScopeGlobal,
		Type:        MemoryHeaderTypeProject,
		Description: slug + " description",
		Tags:        []string{},
		Updated:     renderToday,
		Supersedes:  []string{},
	}
	if mutate != nil {
		mutate(&header)
	}
	return header
}

func renderEntry(slug string, mutate func(*MemoryEntry)) MemoryEntry {
	entry := MemoryEntry{MemoryHeader: renderHeader(slug, nil), Body: "A rule."}
	if mutate != nil {
		mutate(&entry)
	}
	return entry
}

func TestMemoryIndexBlock(t *testing.T) {
	if got := RenderMemoryIndex(nil, renderToday); got != "" {
		t.Errorf("empty index = %q", got)
	}

	text := RenderMemoryIndex([]MemoryHeader{
		renderHeader("vitest-pool", func(h *MemoryHeader) {
			h.Type = MemoryHeaderTypeFeedback
			h.Updated = "2026-12-21"
			h.Tags = []string{"ci"}
		}),
		renderHeader("release", func(h *MemoryHeader) { h.Description = "Tag before the changelog" }),
	}, renderToday)
	if !strings.Contains(text, `<context name="memory-index">`) {
		t.Error("missing context header")
	}
	if !strings.Contains(text, "vitest-pool | feedback | 3 days ago | vitest-pool description") {
		t.Errorf("missing index line: %s", text)
	}
	if !strings.Contains(text, "release | project | today | Tag before the changelog") {
		t.Errorf("missing release line: %s", text)
	}
	if !strings.HasSuffix(strings.TrimRight(text, " \n\r\t"), "</context>") {
		t.Error("missing context end")
	}

	many := make([]MemoryHeader, 0, 200)
	for index := 0; index < 200; index++ {
		many = append(many, renderHeader(fmt.Sprintf("memory-%03d", index), func(h *MemoryHeader) {
			h.Description = strings.Repeat("x", 110)
		}))
	}
	budgetText := RenderMemoryIndex(many, renderToday)
	if utf8.RuneCountInString(budgetText) > MaxIndexChars {
		t.Errorf("index over budget: %d", utf8.RuneCountInString(budgetText))
	}
	if !containsSubstring(budgetText, "more memories are not listed here") {
		t.Errorf("missing omitted note: %s", budgetText)
	}

	long := RenderMemoryIndex([]MemoryHeader{
		renderHeader("long", func(h *MemoryHeader) {
			h.Description = strings.Repeat("word ", 80) + "end-marker"
		}),
	}, renderToday)
	if strings.Contains(long, "end-marker") {
		t.Error("long description should be truncated")
	}
	for _, line := range strings.Split(long, "\n") {
		if utf8.RuneCountInString(line) > 200 {
			t.Errorf("line too long: %d", utf8.RuneCountInString(line))
		}
	}
}

func containsSubstring(text, sub string) bool {
	return strings.Contains(text, sub)
}

func TestMemoryRecallBlock(t *testing.T) {
	text := RenderMemoryRecallEntry(RecallTextEntryOf(renderEntry("flaky", func(e *MemoryEntry) {
		e.Description = "Flaky CI test"
		e.Updated = "2026-12-01"
		e.Tags = []string{"ci"}
	}), 23), renderToday)
	if !strings.Contains(text, `<context name="memory-recall" source="flaky">`) {
		t.Error("missing context header")
	}
	if !strings.Contains(text, "## flaky (updated 23 days ago)") {
		t.Errorf("missing header line: %s", text)
	}
	if !strings.Contains(text, "tags: ci") {
		t.Error("missing tags")
	}
	if !strings.Contains(text, "snapshot from when the memory was written") {
		t.Error("missing snapshot warning")
	}
	if !strings.Contains(text, "file: /memory/flaky.md") {
		t.Error("missing file line")
	}
	if !strings.HasSuffix(strings.TrimRight(text, " \n\r\t"), "</context>") {
		t.Error("missing context end")
	}

	nowText := RenderMemoryRecallEntry(RecallTextEntryOf(renderEntry("now", nil), 0), renderToday)
	if strings.Contains(nowText, "snapshot") {
		t.Error("today's memory must not be a snapshot")
	}
	if !strings.Contains(nowText, "(updated today)") {
		t.Error("missing today wording")
	}

	body := strings.Repeat("y", MaxRecallBodyChars+500)
	longText := RenderMemoryRecallEntry(RecallTextEntryOf(renderEntry("long", func(e *MemoryEntry) { e.Body = body }), 0), renderToday)
	if !strings.Contains(longText, "Body truncated: 500 characters") {
		t.Errorf("missing truncation note: %s", longText)
	}
	if utf8.RuneCountInString(longText) >= MaxRecallBodyChars+700 {
		t.Errorf("block too long: %d", utf8.RuneCountInString(longText))
	}

	bigText := RenderMemoryRecallEntry(RecallTextEntryOf(renderEntry("big", func(e *MemoryEntry) {
		e.Body = strings.Repeat("z", 20_000)
	}), 0), renderToday)
	if utf8.RuneCountInString(bigText) >= 2000 {
		t.Errorf("block too long: %d", utf8.RuneCountInString(bigText))
	}
}
