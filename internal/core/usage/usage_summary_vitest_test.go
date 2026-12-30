// 用量汇总的日键、窗口、聚合、排序与连续天数测试。
//
// 来源：core/usage/usageSummary.vitest.ts
package usage

import (
	"fmt"
	"math"
	"testing"
	"time"
)

func summaryAt(t *testing.T, day string, hour int) int64 {
	t.Helper()
	var year, month, date int
	if _, err := fmt.Sscanf(day, "%d-%d-%d", &year, &month, &date); err != nil {
		t.Fatalf("bad day %q: %v", day, err)
	}
	return time.Date(year, time.Month(month), date, hour, 0, 0, 0, time.Local).UnixMilli()
}

func summaryRecord(t *testing.T, fn func(*UsageRecord)) UsageRecord {
	t.Helper()
	record := UsageRecord{
		Timestamp:        summaryAt(t, "2026-12-20", 12),
		SessionID:        "session-a",
		Model:            "model-a",
		InputTokens:      100,
		OutputTokens:     50,
		CacheReadTokens:  10,
		CacheWriteTokens: 5,
		Cost:             0.25,
	}
	if fn != nil {
		fn(&record)
	}
	return record
}

func near(a, b float64) bool {
	return math.Abs(a-b) < 1e-9
}

func TestUsageDayHelpersBucketByLocalDayAndShiftWithoutUTCDrift(t *testing.T) {
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"midnight", LocalDayKey(summaryAt(t, "2026-01-05", 0)), "2026-01-05"},
		{"late", LocalDayKey(summaryAt(t, "2026-01-05", 23)), "2026-01-05"},
		{"feb", ShiftDay("2026-03-01", -1), "2026-02-28"},
		{"leap", ShiftDay("2024-03-01", -1), "2024-02-29"},
		{"next year", ShiftDay("2026-12-31", 1), "2027-01-01"},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Errorf("%s: got %q want %q", tc.name, tc.got, tc.want)
		}
	}
}

func TestUsageDayRangeEndsToday(t *testing.T) {
	now := summaryAt(t, "2026-12-24", 12)
	got := UsageDayRange(now, 3)
	want := []string{"2026-12-22", "2026-12-23", "2026-12-24"}
	if len(got) != len(want) {
		t.Fatalf("got %v want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
	single := UsageDayRange(now, 1)
	if len(single) != 1 || single[0] != "2026-12-24" {
		t.Fatalf("got %v want [2026-12-24]", single)
	}
}

func TestSummarizeUsageAggregatesByDayModelAndSessionInsideWindow(t *testing.T) {
	now := summaryAt(t, "2026-12-24", 12)
	windowDays := 7
	records := []UsageRecord{
		summaryRecord(t, nil),
		summaryRecord(t, func(r *UsageRecord) {
			r.Timestamp = summaryAt(t, "2026-12-24", 12)
			r.Model = "model-b"
			r.SessionID = "session-b"
			r.InputTokens = 300
			r.OutputTokens = 100
			r.Cost = 1.5
			r.CacheReadTokens = 0
			r.CacheWriteTokens = 0
		}),
		summaryRecord(t, func(r *UsageRecord) {
			r.Timestamp = summaryAt(t, "2026-12-24", 12)
			r.InputTokens = 20
			r.OutputTokens = 10
			r.Cost = 0.05
			r.CacheReadTokens = 0
			r.CacheWriteTokens = 0
			r.Unpriced = true
		}),
		// 窗口之外：永不计数。
		summaryRecord(t, func(r *UsageRecord) {
			r.Timestamp = summaryAt(t, "2026-12-01", 12)
			r.Cost = 99
		}),
	}
	summary := SummarizeUsage(records, SummarizeUsageOptions{Now: now, WindowDays: &windowDays})

	if summary.Today != "2026-12-24" {
		t.Errorf("today: got %q", summary.Today)
	}
	if summary.FirstDay != "2026-12-18" {
		t.Errorf("firstDay: got %q", summary.FirstDay)
	}
	wantDays := []string{"2026-12-18", "2026-12-19", "2026-12-20", "2026-12-21", "2026-12-22", "2026-12-23", "2026-12-24"}
	if len(summary.Daily) != len(wantDays) {
		t.Fatalf("daily len: got %d want %d", len(summary.Daily), len(wantDays))
	}
	for i, day := range wantDays {
		if summary.Daily[i].Day != day {
			t.Errorf("daily[%d].day: got %q want %q", i, summary.Daily[i].Day, day)
		}
	}

	day20 := summary.Daily[2]
	if day20.Day != "2026-12-20" || day20.Requests != 1 || day20.TotalTokens != 150 || !near(day20.Cost, 0.25) {
		t.Errorf("daily[2] mismatch: %+v", day20)
	}
	day24 := summary.Daily[6]
	if day24.Day != "2026-12-24" || day24.Requests != 2 || day24.InputTokens != 320 ||
		day24.OutputTokens != 110 || day24.TotalTokens != 430 || !near(day24.Cost, 1.55) || day24.UnpricedRequests != 1 {
		t.Errorf("daily[6] mismatch: %+v", day24)
	}
	if summary.Totals.Requests != 3 || summary.Totals.TotalTokens != 580 ||
		!near(summary.Totals.Cost, 1.8) || summary.Totals.UnpricedRequests != 1 {
		t.Errorf("totals mismatch: %+v", summary.Totals)
	}

	if len(summary.Models) != 2 || summary.Models[0].Model != "model-b" || summary.Models[1].Model != "model-a" {
		t.Fatalf("models order mismatch: %+v", summary.Models)
	}
	modelA := summary.Models[1]
	if modelA.Requests != 2 || modelA.TotalTokens != 180 || !near(modelA.Cost, 0.3) {
		t.Errorf("model-a mismatch: %+v", modelA)
	}

	if len(summary.Sessions) != 2 || summary.Sessions[0].SessionID != "session-b" || summary.Sessions[1].SessionID != "session-a" {
		t.Fatalf("sessions order mismatch: %+v", summary.Sessions)
	}
	sessionA := summary.Sessions[1]
	if sessionA.Requests != 2 || !near(sessionA.Cost, 0.3) ||
		sessionA.FirstUsedAt != summaryAt(t, "2026-12-20", 12) ||
		sessionA.LastUsedAt != summaryAt(t, "2026-12-24", 12) {
		t.Errorf("session-a mismatch: %+v", sessionA)
	}
	if len(sessionA.Models) != 1 || sessionA.Models[0].Model != "model-a" || sessionA.Models[0].Requests != 2 {
		t.Errorf("session-a models mismatch: %+v", sessionA.Models)
	}
}

func TestSummarizeUsageCountsActiveDaysAndStreaks(t *testing.T) {
	now := summaryAt(t, "2026-12-24", 12)
	windowDays := 7
	records := []UsageRecord{
		summaryRecord(t, func(r *UsageRecord) { r.Timestamp = summaryAt(t, "2026-12-20", 12) }),
		summaryRecord(t, func(r *UsageRecord) { r.Timestamp = summaryAt(t, "2026-12-21", 12) }),
		summaryRecord(t, func(r *UsageRecord) { r.Timestamp = summaryAt(t, "2026-12-22", 12) }),
		summaryRecord(t, func(r *UsageRecord) { r.Timestamp = summaryAt(t, "2026-12-24", 12) }),
	}
	summary := SummarizeUsage(records, SummarizeUsageOptions{Now: now, WindowDays: &windowDays})
	if summary.ActiveDays != 4 {
		t.Errorf("activeDays: got %d", summary.ActiveDays)
	}
	if summary.LongestStreak != 3 {
		t.Errorf("longestStreak: got %d", summary.LongestStreak)
	}
	if summary.CurrentStreak != 1 {
		t.Errorf("currentStreak: got %d", summary.CurrentStreak)
	}
}

func TestSummarizeUsageReturnsEmptyZeroFilledSummary(t *testing.T) {
	now := summaryAt(t, "2026-12-24", 12)
	windowDays := 7
	summary := SummarizeUsage(nil, SummarizeUsageOptions{Now: now, WindowDays: &windowDays})
	if summary.Totals.Requests != 0 || summary.Totals.Cost != 0 {
		t.Errorf("totals not zero: %+v", summary.Totals)
	}
	if len(summary.Daily) != 7 {
		t.Fatalf("daily len: got %d", len(summary.Daily))
	}
	for _, point := range summary.Daily {
		if point.Requests != 0 {
			t.Errorf("non-zero bucket: %+v", point)
		}
	}
	if len(summary.Sessions) != 0 || len(summary.Models) != 0 {
		t.Errorf("sessions/models not empty: %v %v", summary.Sessions, summary.Models)
	}
	if summary.CurrentStreak != 0 || summary.LongestStreak != 0 {
		t.Errorf("streaks not zero: %d %d", summary.CurrentStreak, summary.LongestStreak)
	}
}

func TestSummarizeUsageGroupsMissingSessionIDsAndModelNames(t *testing.T) {
	now := summaryAt(t, "2026-12-20", 12)
	windowDays := 1
	summary := SummarizeUsage([]UsageRecord{summaryRecord(t, func(r *UsageRecord) {
		r.SessionID = ""
		r.Model = ""
	})}, SummarizeUsageOptions{Now: now, WindowDays: &windowDays})
	if summary.Sessions[0].SessionID != "" {
		t.Errorf("empty sessionId expected, got %q", summary.Sessions[0].SessionID)
	}
	if summary.Models[0].Model != "unknown" {
		t.Errorf("unknown model expected, got %q", summary.Models[0].Model)
	}
}

func TestSummarizeUsageSumsRangeOfDailyBuckets(t *testing.T) {
	now := summaryAt(t, "2026-12-24", 12)
	windowDays := 30
	summary := SummarizeUsage([]UsageRecord{
		summaryRecord(t, func(r *UsageRecord) {
			r.Timestamp = summaryAt(t, "2026-12-23", 12)
			r.Cost = 0.5
		}),
		summaryRecord(t, func(r *UsageRecord) {
			r.Timestamp = summaryAt(t, "2026-12-24", 12)
			r.Cost = 0.25
		}),
	}, SummarizeUsageOptions{Now: now, WindowDays: &windowDays})
	lastOne := []UsageTotals{summary.Daily[len(summary.Daily)-1].UsageTotals}
	if cost := SumUsageTotals(lastOne).Cost; !near(cost, 0.25) {
		t.Errorf("last day cost: got %v", cost)
	}
	lastTwo := []UsageTotals{summary.Daily[len(summary.Daily)-2].UsageTotals, summary.Daily[len(summary.Daily)-1].UsageTotals}
	if requests := SumUsageTotals(lastTwo).Requests; requests != 2 {
		t.Errorf("last two requests: got %d", requests)
	}
}
