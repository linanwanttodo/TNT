// 单行用量读数测试：格式、覆盖率、上限与空组省略。
// 来源：extensions/cli/src/ui/utils/contextUsageLine.test.ts
package utils

import "testing"

var testUsageLabels = UsageLineLabels{
	Ctx:   "ctx",
	Cache: "cache r/w",
	Out:   "out",
	Cost:  "cost",
}

func TestContextUsageLineFormat(t *testing.T) {
	got, ok := ContextUsageLine(UsageLineInput{
		UsedTokens:    intPtr(18200),
		LimitTokens:   intPtr(200000),
		CacheHitRatio: floatPtr(92),
		OutputTokens:  intPtr(1400),
		Cost:          floatPtr(0.31),
		Labels:        testUsageLabels,
	})
	want := "ctx 18.2k/200k (9%) · cache r/w 92.00% · out 1.4k · cost $0.31"
	if !ok || got != want {
		t.Fatalf("line = %q (ok=%v), want %q", got, ok, want)
	}
}

func TestContextUsageLineCacheRatio(t *testing.T) {
	got, _ := ContextUsageLine(UsageLineInput{CacheHitRatio: floatPtr(92.3456), Labels: testUsageLabels})
	if got != "cache r/w 92.35%" {
		t.Fatalf("got %q", got)
	}
	got, _ = ContextUsageLine(UsageLineInput{CacheHitRatio: floatPtr(140), Labels: testUsageLabels})
	if got != "cache r/w 100.00%" {
		t.Fatalf("got %q", got)
	}
}

func TestContextUsageLineCoverage(t *testing.T) {
	got, _ := ContextUsageLine(UsageLineInput{
		CacheHitRatio: floatPtr(85.3),
		UsageCoverage: &UsageCoverage{Reported: 9, Sent: 10},
		Labels:        testUsageLabels,
	})
	if got != "cache r/w 85.30% (9/10)" {
		t.Fatalf("got %q", got)
	}
	got, _ = ContextUsageLine(UsageLineInput{
		CacheHitRatio: floatPtr(85.3),
		UsageCoverage: &UsageCoverage{Reported: 9, Sent: 9},
		Labels:        testUsageLabels,
	})
	if got != "cache r/w 85.30%" {
		t.Fatalf("got %q", got)
	}
}

func TestCompactTokenCountAndCost(t *testing.T) {
	cases := map[int]string{950: "950", 1400: "1.4k", 18200: "18.2k", 200000: "200k"}
	for input, want := range cases {
		if got := CompactTokenCount(input); got != want {
			t.Fatalf("CompactTokenCount(%d) = %q, want %q", input, got, want)
		}
	}
	costCases := map[float64]string{0.31: "$0.31", 0.0042: "$0.0042", 0: "$0.0000"}
	for input, want := range costCases {
		if got := FormatCostAmount(input); got != want {
			t.Fatalf("FormatCostAmount(%v) = %q, want %q", input, got, want)
		}
	}
}

func TestContextUsageLineFallbackAndCaps(t *testing.T) {
	got, _ := ContextUsageLine(UsageLineInput{ContextPercentage: floatPtr(9), Labels: testUsageLabels})
	if got != "ctx 9%" {
		t.Fatalf("got %q", got)
	}
	got, _ = ContextUsageLine(UsageLineInput{ContextPercentage: floatPtr(140), Labels: testUsageLabels})
	if got != "ctx 100%" {
		t.Fatalf("got %q", got)
	}
	if _, ok := ContextUsageLine(UsageLineInput{Cost: floatPtr(0), Labels: testUsageLabels}); ok {
		t.Fatalf("zero cost should be omitted")
	}
	got, _ = ContextUsageLine(UsageLineInput{ContextPercentage: floatPtr(0), Labels: testUsageLabels})
	if got != "ctx 0%" {
		t.Fatalf("got %q", got)
	}
	if _, ok := ContextUsageLine(UsageLineInput{Labels: testUsageLabels}); ok {
		t.Fatalf("empty input should produce nothing")
	}
}
