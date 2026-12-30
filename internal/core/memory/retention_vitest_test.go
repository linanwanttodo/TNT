// 记忆保留计划与重复检测的单元测试（翻译自 core/memory/retention.vitest.ts）。
package memory

import (
	"fmt"
	"reflect"
	"testing"
)

const testToday = "2026-12-24"

func retentionHeader(slug string, mutate func(*MemoryHeader)) MemoryHeader {
	return testHeader(slug, func(h *MemoryHeader) {
		h.Description = slug + " description"
		h.Updated = testToday
		if mutate != nil {
			mutate(h)
		}
	})
}

func TestMemoryExpiry(t *testing.T) {
	if !IsExpired(retentionHeader("a", func(h *MemoryHeader) { h.Expires = testToday }), testToday) {
		t.Error("expiring today should be expired")
	}
	if IsExpired(retentionHeader("a", func(h *MemoryHeader) { h.Expires = "2026-12-25" }), testToday) {
		t.Error("expiring tomorrow should be active")
	}
	if IsExpired(retentionHeader("a", nil), testToday) {
		t.Error("no expiry should be active")
	}

	plan := PlanRetention([]MemoryHeader{
		retentionHeader("keeper", nil),
		retentionHeader("stale", func(h *MemoryHeader) { h.Expires = "2026-01-01" }),
	}, testToday, nil)
	if got := headerSlugs(plan.Active); !reflect.DeepEqual(got, []string{"keeper"}) {
		t.Errorf("active = %v", got)
	}
	if len(plan.Archived) != 1 || plan.Archived[0].Header.Slug != "stale" || plan.Archived[0].Reason != ArchiveReasonExpired {
		t.Errorf("archived = %+v", plan.Archived)
	}
}

func headerSlugs(headers []MemoryHeader) []string {
	out := make([]string, 0, len(headers))
	for _, header := range headers {
		out = append(out, header.Slug)
	}
	return out
}

func TestMemorySuperseding(t *testing.T) {
	plan := PlanRetention([]MemoryHeader{
		retentionHeader("old-advice", nil),
		retentionHeader("new-advice", func(h *MemoryHeader) { h.Supersedes = []string{"old-advice"} }),
	}, testToday, nil)
	if got := headerSlugs(plan.Active); !reflect.DeepEqual(got, []string{"new-advice"}) {
		t.Errorf("active = %v", got)
	}
	if len(plan.Archived) != 1 || plan.Archived[0].Header.Slug != "old-advice" || plan.Archived[0].Reason != ArchiveReasonSuperseded {
		t.Errorf("archived = %+v", plan.Archived)
	}

	headers := []MemoryHeader{
		retentionHeader("old-advice", nil),
		retentionHeader("new-advice", func(h *MemoryHeader) {
			h.Supersedes = []string{"old-advice"}
			h.Expires = "2026-01-01"
		}),
	}
	if replaced := SupersededSlugs(headers, testToday); len(replaced) != 0 {
		t.Errorf("expired claim should replace nothing: %v", replaced)
	}
	plan = PlanRetention(headers, testToday, nil)
	if got := headerSlugs(plan.Active); !reflect.DeepEqual(got, []string{"old-advice"}) {
		t.Errorf("active = %v", got)
	}

	if replaced := SupersededSlugs([]MemoryHeader{
		retentionHeader("self", func(h *MemoryHeader) { h.Supersedes = []string{"self"} }),
	}, testToday); len(replaced) != 0 {
		t.Errorf("self-supersede should be ignored: %v", replaced)
	}
}

func TestMemoryCapacity(t *testing.T) {
	headers := make([]MemoryHeader, 0, 205)
	for index := 0; index < 205; index++ {
		headers = append(headers, retentionHeader(fmt.Sprintf("memory-%03d", index), func(h *MemoryHeader) {
			h.Updated = fmt.Sprintf("2026-11-%02d", (index%28)+1)
		}))
	}
	plan := PlanRetention(headers, testToday, nil)
	if len(plan.Active) != DefaultMaxActive {
		t.Errorf("active len = %d", len(plan.Active))
	}
	if len(plan.Archived) != 5 {
		t.Errorf("archived len = %d", len(plan.Archived))
	}
	names := make(map[string]struct{})
	for _, header := range plan.Active {
		names[header.Slug] = struct{}{}
	}
	for _, archived := range plan.Archived {
		if archived.Reason != ArchiveReasonOverCapacity {
			t.Errorf("reason = %s", archived.Reason)
		}
		names[archived.Header.Slug] = struct{}{}
	}
	if len(names) != len(headers) {
		t.Errorf("every memory should be active or archived, got %d of %d", len(names), len(headers))
	}
	oldestActive := plan.Active[len(plan.Active)-1].Updated
	for _, archived := range plan.Archived {
		if archived.Header.Updated > oldestActive {
			t.Errorf("archived %s is newer than oldest active %s", archived.Header.Updated, oldestActive)
		}
	}

	explicit := 1
	plan = PlanRetention([]MemoryHeader{
		retentionHeader("a", func(h *MemoryHeader) { h.Updated = "2026-12-01" }),
		retentionHeader("b", func(h *MemoryHeader) { h.Updated = "2026-12-02" }),
	}, testToday, &explicit)
	if got := headerSlugs(plan.Active); !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("active = %v", got)
	}
	if len(plan.Archived) != 1 || plan.Archived[0].Header.Slug != "a" {
		t.Errorf("archived = %+v", plan.Archived)
	}

	plan = PlanRetention([]MemoryHeader{
		retentionHeader("b", func(h *MemoryHeader) { h.Updated = "2026-12-01" }),
		retentionHeader("a", func(h *MemoryHeader) { h.Updated = "2026-12-20" }),
	}, testToday, nil)
	if got := headerSlugs(plan.Active); !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("sorted active = %v", got)
	}
}

func TestDuplicateGroups(t *testing.T) {
	groups := DuplicateGroups([]MemoryHeader{
		retentionHeader("vitest-pool", func(h *MemoryHeader) { h.Description = "Use the forks pool for CI" }),
		retentionHeader("ci-vitest", func(h *MemoryHeader) { h.Description = "use the  forks pool for CI " }),
		retentionHeader("other", func(h *MemoryHeader) { h.Description = "Something else" }),
	})
	want := []DuplicateGroup{{Description: "use the forks pool for ci", Slugs: []string{"ci-vitest", "vitest-pool"}}}
	if !reflect.DeepEqual(groups, want) {
		t.Errorf("groups = %+v", groups)
	}

	empty := DuplicateGroups([]MemoryHeader{
		retentionHeader("a", func(h *MemoryHeader) { h.Description = "one" }),
		retentionHeader("b", func(h *MemoryHeader) { h.Description = "two" }),
		retentionHeader("c", func(h *MemoryHeader) { h.Description = "" }),
		retentionHeader("d", func(h *MemoryHeader) { h.Description = "" }),
	})
	if len(empty) != 0 {
		t.Errorf("expected no groups, got %+v", empty)
	}
}

func TestMemoryAgeWording(t *testing.T) {
	if got := FormatMemoryAge(testToday, testToday); got != "today" {
		t.Errorf("today = %q", got)
	}
	if got := FormatMemoryAge("2026-12-23", testToday); got != "yesterday" {
		t.Errorf("yesterday = %q", got)
	}
	if got := FormatMemoryAge("2026-11-07", testToday); got != "47 days ago" {
		t.Errorf("47 days = %q", got)
	}
	if got := FormatMemoryAge("2027-01-01", testToday); got != "today" {
		t.Errorf("future = %q", got)
	}
	if IsSnapshot(testToday, testToday) {
		t.Error("today is not a snapshot")
	}
	if IsSnapshot("2026-12-23", testToday) {
		t.Error("yesterday is not a snapshot")
	}
	if !IsSnapshot("2026-12-22", testToday) {
		t.Error("two days ago is a snapshot")
	}
}
