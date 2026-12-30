// 回合时间提醒测试。
//
// 来源：core/util/timeContext.vitest.ts
package util

import (
	"strings"
	"testing"
	"time"
)

func mustUTC(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("parse time %q: %v", value, err)
	}
	return parsed
}

func int64Ptr(v int64) *int64 { return &v }

func TestFormatLocalTimestamp(t *testing.T) {
	date := mustUTC(t, "2026-12-20T10:37:00Z")
	if got := FormatLocalTimestamp(date, "Asia/Shanghai"); got != "2026-12-20 18:37" {
		t.Errorf("Shanghai timestamp = %q", got)
	}
	if got := FormatLocalTimestamp(date, "UTC"); got != "2026-12-20 10:37" {
		t.Errorf("UTC timestamp = %q", got)
	}
}

func TestFormatTurnRuntime(t *testing.T) {
	if got := FormatTurnRuntime(30_000); got != "under 1 minute" {
		t.Errorf("30s = %q", got)
	}
	if got := FormatTurnRuntime(62 * 60_000); got != "1 hour 2 minutes" {
		t.Errorf("62m = %q", got)
	}
	if got := FormatTurnRuntime(2 * 60 * 60_000); got != "2 hours" {
		t.Errorf("2h = %q", got)
	}
}

func TestBuildTurnTimeReminderText(t *testing.T) {
	text := BuildTurnTimeReminderText(mustUTC(t, "2026-12-20T10:37:00Z"), 62*60_000, "Asia/Shanghai")
	if !strings.Contains(text, "2026-12-20 18:37 Asia/Shanghai") {
		t.Errorf("text missing timestamp/zone: %q", text)
	}
	if !strings.Contains(text, "1 hour 2 minutes") {
		t.Errorf("text missing runtime: %q", text)
	}
}

func TestTurnTimeInjectorEmitsAtStartAndHourly(t *testing.T) {
	monotonic := int64(1_000)
	wall := mustUTC(t, "2026-12-20T10:00:00Z").UnixMilli()
	injector := NewTurnTimeInjector(&TurnTimeInjectorOptions{
		Monotonic: func() int64 { return monotonic },
		Now:       func() int64 { return wall },
		TimeZone:  "UTC",
	})

	if injector.Due() != nil {
		t.Fatal("due before start should be nil")
	}
	injector.StartTurn()
	first := injector.Due()
	if first == nil || !strings.Contains(first.Text, "2026-12-20 10:00 UTC") {
		t.Fatalf("first reminder = %+v", first)
	}
	if injector.Due() != nil {
		t.Fatal("second due immediately should be nil")
	}

	monotonic += TimeReminderIntervalMs - 1
	if injector.Due() != nil {
		t.Fatal("due one ms before interval should be nil")
	}
	monotonic++
	wall += TimeReminderIntervalMs
	second := injector.Due()
	if second == nil || !strings.Contains(second.Text, "2026-12-20 11:00 UTC") {
		t.Fatalf("second reminder = %+v", second)
	}
	if second.ElapsedMs != TimeReminderIntervalMs {
		t.Errorf("second elapsed = %d, want %d", second.ElapsedMs, TimeReminderIntervalMs)
	}
	if injector.Due() != nil {
		t.Fatal("due right after second reminder should be nil")
	}

	injector.EndTurn()
	if injector.Due() != nil {
		t.Fatal("due after endTurn should be nil")
	}
}

func TestTurnTimeInjectorUsesMonotonicWhenWallMovesBack(t *testing.T) {
	monotonic := int64(0)
	wall := mustUTC(t, "2026-12-20T10:00:00Z").UnixMilli()
	injector := NewTurnTimeInjector(&TurnTimeInjectorOptions{
		Monotonic:  func() int64 { return monotonic },
		Now:        func() int64 { return wall },
		TimeZone:   "UTC",
		IntervalMs: 60_000,
	})
	injector.StartTurn()
	injector.Due()
	monotonic = 65_000
	wall -= 2 * 60_000
	reminder := injector.Due()
	if reminder == nil || reminder.ElapsedMs != 65_000 {
		t.Fatalf("reminder = %+v", reminder)
	}
	if !strings.Contains(reminder.Text, "1 minute") {
		t.Errorf("reminder text = %q", reminder.Text)
	}
}

var _ = int64Ptr
