// 上下文读数、底部读数与单轮用量的格式化测试。
// 来源：extensions/cli/src/ui/utils/contextReadout.test.ts
package utils

import (
	"math"
	"reflect"
	"testing"
)

func floatPtr(v float64) *float64 { return &v }
func intPtr(v int) *int           { return &v }

func TestProviderMeasuredContextReadout(t *testing.T) {
	if got := FormatTokens(999); got != "999" {
		t.Fatalf("FormatTokens(999) = %q", got)
	}
	if got := FormatTokens(12345); got != "12k" {
		t.Fatalf("FormatTokens(12345) = %q", got)
	}
	if got := FormatTokens(1250000); got != "1.3M" {
		t.Fatalf("FormatTokens(1250000) = %q", got)
	}

	usage := ContextUsageFrom(intPtr(28000), 262000)
	if usage.Percent == nil || math.Abs(*usage.Percent-10.687) > 0.001 {
		t.Fatalf("percent = %v, want ~10.687", usage.Percent)
	}
	if got := FormatContextUsage(usage); got != "10.7%/262k" {
		t.Fatalf("FormatContextUsage = %q", got)
	}

	if got := FormatContextUsage(ContextUsageFrom(nil, 200000)); got != "?/200k" {
		t.Fatalf("unknown = %q", got)
	}
	if got := FormatContextUsage(ContextUsageFrom(intPtr(100), 0)); got != "?/0" {
		t.Fatalf("no window = %q", got)
	}
}

func TestFooterReadout(t *testing.T) {
	if got := FormatStatusReadout(StatusReadoutInput{
		Rate:       floatPtr(0.998),
		Context:    "13.8%/1.0M",
		CacheLabel: "cache",
	}); got != "cache 99.8% 13.8%/1.0M" {
		t.Fatalf("readout = %q", got)
	}
	if got := FormatStatusReadout(StatusReadoutInput{
		Context:    "?/200k",
		CacheLabel: "缓存",
	}); got != "?/200k" {
		t.Fatalf("readout = %q", got)
	}
	if got := FormatStatusReadout(StatusReadoutInput{
		Rate:       floatPtr(0.7977),
		Context:    FormatContextUsage(ContextUsageFrom(intPtr(20345), 200000)),
		CacheLabel: "缓存",
	}); got != "缓存 79.8% 10.2%/200k" {
		t.Fatalf("readout = %q", got)
	}
}

func TestTurnUsageReadout(t *testing.T) {
	got := FormatTurnUsage(UsageTotals{
		Input:      12660,
		Output:     1020,
		CacheRead:  6885,
		CacheWrite: 100,
		Cost:       0.0032,
	}, 12760)
	want := []string{"↑13k", "↓1.0k", "R6.9k", "W100", "CH54.0%", "$0.003"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("turn usage = %v, want %v", got, want)
	}
}
