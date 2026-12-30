// 用量账本的落盘、读取、大小上限、保留清理与汇总测试。
//
// 来源：core/usage/usageLedger.vitest.ts
package usage

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func ledgerNoon(t *testing.T, day string) int64 {
	t.Helper()
	var year, month, date int
	if _, err := fmt.Sscanf(day, "%d-%d-%d", &year, &month, &date); err != nil {
		t.Fatalf("bad day %q: %v", day, err)
	}
	return time.Date(year, time.Month(month), date, 12, 0, 0, 0, time.Local).UnixMilli()
}

func ledgerRec(timestamp int64, overrides func(*UsageRecord)) UsageRecord {
	record := UsageRecord{
		Timestamp:    timestamp,
		SessionID:    "s1",
		Model:        "m1",
		InputTokens:  10,
		OutputTokens: 5,
		Cost:         0.1,
	}
	if overrides != nil {
		overrides(&record)
	}
	return record
}

func TestUsageLedgerAppendsPerDayJSONLFilesAndReadsThemBack(t *testing.T) {
	dir := t.TempDir()
	day := "2026-12-24"
	if ok := AppendUsageRecord(ledgerRec(ledgerNoon(t, day), nil), AppendUsageRecordOptions{Dir: dir}); !ok {
		t.Fatal("expected first append to succeed")
	}
	if ok := AppendUsageRecord(ledgerRec(ledgerNoon(t, day), func(r *UsageRecord) {
		r.Cost = 0.2
		r.Unpriced = true
	}), AppendUsageRecordOptions{Dir: dir}); !ok {
		t.Fatal("expected second append to succeed")
	}
	if ok := AppendUsageRecord(ledgerRec(ledgerNoon(t, "2026-12-23"), nil), AppendUsageRecordOptions{Dir: dir}); !ok {
		t.Fatal("expected third append to succeed")
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	files := make([]string, 0, len(entries))
	for _, entry := range entries {
		files = append(files, entry.Name())
	}
	sort.Strings(files)
	if len(files) != 2 || files[0] != "usage-2026-12-23.jsonl" || files[1] != "usage-2026-12-24.jsonl" {
		t.Fatalf("unexpected files: %v", files)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "usage-"+day+".jsonl"))
	if err != nil {
		t.Fatalf("read day file: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 lines, got %d", len(lines))
	}
	var firstLine map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &firstLine); err != nil {
		t.Fatalf("first line not JSON: %v", err)
	}
	if firstLine["sessionId"] != "s1" {
		t.Fatalf("expected sessionId s1, got %v", firstLine["sessionId"])
	}

	records := ReadUsageRecords(ReadUsageRecordsOptions{Dir: dir})
	if len(records) != 3 {
		t.Fatalf("expected 3 records, got %d", len(records))
	}
	sameDay := 0
	for _, record := range records {
		if LocalDayKey(record.Timestamp) == day {
			sameDay++
		}
	}
	if sameDay != 2 {
		t.Fatalf("expected 2 records on %s, got %d", day, sameDay)
	}
	if got := len(ReadUsageRecords(ReadUsageRecordsOptions{Dir: dir, SinceDay: &day})); got != 2 {
		t.Fatalf("expected 2 records since day, got %d", got)
	}
}

func TestUsageLedgerClampsInvalidNumbersAndSkipsMalformedLines(t *testing.T) {
	dir := t.TempDir()
	timestamp := ledgerNoon(t, "2026-12-24")
	lines := []string{
		fmt.Sprintf(`{"timestamp":%d,"sessionId":"s1","model":"m1","inputTokens":-5,"outputTokens":null,"cacheReadTokens":0,"cacheWriteTokens":0,"cost":-1}`, timestamp),
		"not json",
		`{"timestamp":0}`,
		"",
	}
	if err := os.WriteFile(filepath.Join(dir, "usage-2026-12-24.jsonl"), []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	records := ReadUsageRecords(ReadUsageRecordsOptions{Dir: dir})
	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
	record := records[0]
	if record.InputTokens != 0 || record.OutputTokens != 0 || record.Cost != 0 {
		t.Fatalf("expected clamped zeros, got input=%d output=%d cost=%v", record.InputTokens, record.OutputTokens, record.Cost)
	}
}

func TestUsageLedgerStopsAppendingAtDaySizeCap(t *testing.T) {
	dir := t.TempDir()
	day := "2026-12-24"
	file := filepath.Join(dir, "usage-"+day+".jsonl")
	if err := os.WriteFile(file, []byte(strings.Repeat("x", UsageMaxDailyBytes)), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	if ok := AppendUsageRecord(ledgerRec(ledgerNoon(t, day), nil), AppendUsageRecordOptions{Dir: dir}); ok {
		t.Fatal("expected append to be refused at size cap")
	}
	info, err := os.Stat(file)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if info.Size() != UsageMaxDailyBytes {
		t.Fatalf("expected file size %d, got %d", UsageMaxDailyBytes, info.Size())
	}
}

func TestUsageLedgerPrunesFilesPastRetentionWindow(t *testing.T) {
	dir := t.TempDir()
	now := ledgerNoon(t, "2026-12-24")
	old := ledgerRec(now-(UsageRetentionDays+5)*86400000, nil)
	recent := ledgerRec(now-2*86400000, nil)
	AppendUsageRecord(old, AppendUsageRecordOptions{Dir: dir, Now: &now})
	AppendUsageRecord(recent, AppendUsageRecordOptions{Dir: dir, Now: &now})
	oldFile := "usage-" + LocalDayKey(old.Timestamp) + ".jsonl"
	if _, err := os.Stat(filepath.Join(dir, oldFile)); !os.IsNotExist(err) {
		t.Fatalf("expected old file to be pruned, stat err=%v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("readdir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 remaining file, got %d", len(entries))
	}
}

func TestUsageLedgerDoesNotPruneRecentDaysWhenClockMovesBackwards(t *testing.T) {
	dir := t.TempDir()
	later := ledgerNoon(t, "2026-12-24")
	rolledBack := ledgerNoon(t, "2026-11-01")
	AppendUsageRecord(ledgerRec(later, nil), AppendUsageRecordOptions{Dir: dir, Now: &later})
	futureFile := "usage-" + LocalDayKey(later) + ".jsonl"
	line := fmt.Sprintf(`{"timestamp":%d,"sessionId":"s1","model":"m1","inputTokens":10,"outputTokens":5,"cacheReadTokens":0,"cacheWriteTokens":0,"cost":0.1}`+"\n", ledgerNoon(t, "2026-12-01"))
	if err := os.WriteFile(filepath.Join(dir, "usage-2026-12-01.jsonl"), []byte(line), 0o644); err != nil {
		t.Fatalf("write fixture: %v", err)
	}

	AppendUsageRecord(ledgerRec(rolledBack, nil), AppendUsageRecordOptions{Dir: dir, Now: &rolledBack})

	if _, err := os.Stat(filepath.Join(dir, futureFile)); err != nil {
		t.Fatalf("expected future file kept: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "usage-2026-12-01.jsonl")); err != nil {
		t.Fatalf("expected recent file kept: %v", err)
	}
}

func TestUsageLedgerSummarizesFromDisk(t *testing.T) {
	dir := t.TempDir()
	now := ledgerNoon(t, "2026-12-24")
	AppendUsageRecord(ledgerRec(now, func(r *UsageRecord) { r.Cost = 1.5 }), AppendUsageRecordOptions{Dir: dir, Now: &now})
	AppendUsageRecord(ledgerRec(now-86400000, func(r *UsageRecord) {
		r.Cost = 0.5
		r.SessionID = "s2"
	}), AppendUsageRecordOptions{Dir: dir, Now: &now})
	windowDays := 7
	summary := ReadUsageSummary(ReadUsageSummaryOptions{Dir: dir, Now: &now, WindowDays: &windowDays})
	if summary.Totals.Requests != 2 {
		t.Fatalf("expected 2 requests, got %d", summary.Totals.Requests)
	}
	if summary.Totals.Cost != 2 {
		t.Fatalf("expected cost 2, got %v", summary.Totals.Cost)
	}
	if len(summary.Sessions) != 2 {
		t.Fatalf("expected 2 sessions, got %d", len(summary.Sessions))
	}
}

func TestUsageLedgerReturnsEmptySummaryWhenDirectoryMissing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	now := ledgerNoon(t, "2026-12-24")
	summary := ReadUsageSummary(ReadUsageSummaryOptions{Dir: dir, Now: &now})
	if summary.Totals.Requests != 0 {
		t.Fatalf("expected 0 requests, got %d", summary.Totals.Requests)
	}
	if len(summary.Daily) != 371 {
		t.Fatalf("expected 371 daily buckets, got %d", len(summary.Daily))
	}
}
