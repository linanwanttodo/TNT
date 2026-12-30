// 上下文用量报告与存储的测试（移植自 vitest）。
//
// 来源：core/context/contextUsage.vitest.ts
package context

import (
	"fmt"
	"math"
	"testing"
)

func intPtr(v int) *int { return &v }

func TestBuildContextUsageSumsPartsAndPercentages(t *testing.T) {
	report := BuildContextUsage(ContextUsageInput{
		ContextWindow:        intPtr(200_000),
		SystemPrompt:         intPtr(2_000),
		Tools:                intPtr(18_000),
		Conversation:         intPtr(30_000),
		MessageCount:         intPtr(4),
		MeasuredPromptTokens: intPtr(51_000),
		CacheReadTokens:      intPtr(40_000),
		CacheWriteTokens:     intPtr(1_000),
	})
	if report.Used != 50_000 {
		t.Fatalf("used = %d, want 50000", report.Used)
	}
	if report.Remaining != 150_000 {
		t.Fatalf("remaining = %d, want 150000", report.Remaining)
	}
	if report.UsedPercent != 25 {
		t.Fatalf("usedPercent = %v, want 25", report.UsedPercent)
	}
	if report.RemainingPercent != 75 {
		t.Fatalf("remainingPercent = %v, want 75", report.RemainingPercent)
	}
	if report.MessageCount != 4 {
		t.Fatalf("messageCount = %d, want 4", report.MessageCount)
	}
	if report.CacheHitRate == nil || math.Abs(*report.CacheHitRate-40_000.0/51_000.0) > 1e-9 {
		t.Fatalf("cacheHitRate = %v, want ~0.7843", report.CacheHitRate)
	}
}

func TestBuildContextUsageKeepsZeroAndNoWindowSafe(t *testing.T) {
	report := BuildContextUsage(ContextUsageInput{})
	if report.ContextWindow != 0 || report.Used != 0 || report.Remaining != 0 ||
		report.UsedPercent != 0 || report.RemainingPercent != 0 {
		t.Fatalf("unexpected zero report: %+v", report)
	}
}

func TestEstimateContextHistoryTokens(t *testing.T) {
	history := []ContextHistoryItemLike{
		{Message: &ContextHistoryMessageLike{Role: "user", Content: repeat("x", 400)}},
		{
			Message:      &ContextHistoryMessageLike{Role: "assistant", Content: repeat("y", 40)},
			ContextItems: []ContextUsageContentLike{{Content: repeat("z", 80)}},
		},
		{Message: &ContextHistoryMessageLike{Role: "user", Content: repeat("x", 400)}},
	}
	if got := EstimateContextHistoryTokens(history); got != 230 {
		t.Fatalf("estimate = %d, want 230", got)
	}
	report := ContextUsageFromHistory(ContextUsageFromHistoryInput{
		History:       history,
		ContextWindow: intPtr(10_000),
	})
	if report.Conversation != 230 {
		t.Fatalf("conversation = %d, want 230", report.Conversation)
	}
	if report.MessageCount != 3 {
		t.Fatalf("messageCount = %d, want 3", report.MessageCount)
	}
}

func TestContextUsageStoreStoresAndReadsBySession(t *testing.T) {
	ClearContextUsage()
	keyA := "session-a"
	RecordContextUsage(&keyA, ContextUsageInput{
		ContextWindow: intPtr(100_000),
		SystemPrompt:  intPtr(1_000),
		Tools:         intPtr(2_000),
		Conversation:  intPtr(3_000),
		MessageCount:  intPtr(2),
	})
	got := GetContextUsage(&keyA)
	if got == nil || got.Used != 6_000 {
		t.Fatalf("used = %v, want 6000", got)
	}
	keyB := "session-b"
	if GetContextUsage(&keyB) != nil {
		t.Fatalf("session-b should be absent")
	}
	ClearContextUsage()
	if GetContextUsage(&keyA) != nil {
		t.Fatalf("session-a should be cleared")
	}
}

func TestContextUsageStoreEvictsLeastRecentlyRead(t *testing.T) {
	ClearContextUsage()
	for index := 0; index < 64; index++ {
		key := fmt.Sprintf("session-%d", index)
		RecordContextUsage(&key, ContextUsageInput{
			ContextWindow: intPtr(100_000),
			Conversation:  intPtr(index),
		})
	}
	key0 := "session-0"
	if got := GetContextUsage(&key0); got == nil || got.Used != 0 {
		t.Fatalf("session-0 should exist with used 0")
	}
	key64 := "session-64"
	RecordContextUsage(&key64, ContextUsageInput{
		ContextWindow: intPtr(100_000),
		Conversation:  intPtr(64),
	})
	if got := GetContextUsage(&key0); got == nil || got.Used != 0 {
		t.Fatalf("session-0 should still exist after touch")
	}
	key1 := "session-1"
	if GetContextUsage(&key1) != nil {
		t.Fatalf("session-1 should be evicted")
	}
	ClearContextUsage()
}

func repeat(s string, n int) string {
	out := make([]byte, 0, n*len(s))
	for i := 0; i < n; i++ {
		out = append(out, s...)
	}
	return string(out)
}
