// provider 测量值缓存的测试：尾部增量、前缀失效、容量淘汰与空用量不记录。
//
// 来源：extensions/cli/src/compaction/measuredContext.test.ts
package compaction

import (
	"fmt"
	"reflect"
	"testing"

	corecompaction "github.com/linanwanttodo/TNT/internal/core/compaction"
)

func measuredBase() corecompaction.MeasuredRequest {
	return corecompaction.MeasuredRequest{PromptTokens: 1000, HistoryLength: 2, PrefixKey: "prefix-a"}
}

func TestMeasuredInputTokensReportsNothingBeforeAnyMeasurement(t *testing.T) {
	if got := corecompaction.MeasuredInputTokens(nil, corecompaction.MeasuredInputTokensInput{
		HistoryLength: 5,
		PrefixKey:     "prefix-a",
		TailTokens:    200,
	}); got != nil {
		t.Fatalf("measured = %d, want nil", *got)
	}
}

func TestMeasuredInputTokensCountsOnlyAppendedTail(t *testing.T) {
	base := measuredBase()
	got := corecompaction.MeasuredInputTokens(&base, corecompaction.MeasuredInputTokensInput{
		HistoryLength: 3,
		PrefixKey:     "prefix-a",
		TailTokens:    40,
	})
	if got == nil || *got != 1040 {
		t.Fatalf("measured = %v, want 1040", got)
	}
}

func TestMeasuredInputTokensRefusesMovedCachePrefix(t *testing.T) {
	base := measuredBase()
	if got := corecompaction.MeasuredInputTokens(&base, corecompaction.MeasuredInputTokensInput{
		HistoryLength: 2,
		PrefixKey:     "prefix-b",
		TailTokens:    0,
	}); got != nil {
		t.Fatalf("measured = %d, want nil", *got)
	}
}

func TestMeasuredInputTokensRefusesMissingPrefix(t *testing.T) {
	base := measuredBase()
	if got := corecompaction.MeasuredInputTokens(&base, corecompaction.MeasuredInputTokensInput{
		HistoryLength: 2,
		PrefixKey:     "",
		TailTokens:    0,
	}); got != nil {
		t.Fatalf("measured = %d, want nil", *got)
	}
}

func TestMeasuredInputTokensRefusesShortenedHistory(t *testing.T) {
	base := measuredBase()
	if got := corecompaction.MeasuredInputTokens(&base, corecompaction.MeasuredInputTokensInput{
		HistoryLength: 1,
		PrefixKey:     "prefix-a",
		TailTokens:    0,
	}); got != nil {
		t.Fatalf("measured = %d, want nil", *got)
	}
}

func TestMeasuredRequestStoreKeepsPrefixesApart(t *testing.T) {
	corecompaction.ClearMeasuredRequests()
	base := measuredBase()
	corecompaction.RecordMeasuredRequest("prefix-a", base)

	if got := corecompaction.MeasuredRequestFor("prefix-a"); !reflect.DeepEqual(got, &base) {
		t.Fatalf("prefix-a = %#v, want base", got)
	}
	if got := corecompaction.MeasuredRequestFor("prefix-b"); got != nil {
		t.Fatalf("prefix-b = %#v, want nil", got)
	}
	if got := corecompaction.MeasuredRequestFor(""); got != nil {
		t.Fatalf("empty prefix = %#v, want nil", got)
	}
}

func TestMeasuredRequestStoreReplacesExistingPrefix(t *testing.T) {
	corecompaction.ClearMeasuredRequests()
	base := measuredBase()
	corecompaction.RecordMeasuredRequest("prefix-a", base)
	updated := base
	updated.PromptTokens = 1500
	corecompaction.RecordMeasuredRequest("prefix-a", updated)
	got := corecompaction.MeasuredRequestFor("prefix-a")
	if got == nil || got.PromptTokens != 1500 {
		t.Fatalf("prefix-a = %#v, want promptTokens 1500", got)
	}
}

func TestMeasuredRequestStoreForgetsOldestWhenFull(t *testing.T) {
	corecompaction.ClearMeasuredRequests()
	base := measuredBase()
	for i := 0; i < 33; i++ {
		key := fmt.Sprintf("prefix-%d", i)
		record := base
		record.PrefixKey = key
		corecompaction.RecordMeasuredRequest(key, record)
	}
	if got := corecompaction.MeasuredRequestFor("prefix-0"); got != nil {
		t.Fatalf("oldest record still present: %#v", got)
	}
	want := base
	want.PrefixKey = "prefix-32"
	if got := corecompaction.MeasuredRequestFor("prefix-32"); !reflect.DeepEqual(got, &want) {
		t.Fatalf("prefix-32 = %#v, want %#v", got, want)
	}
}

func TestNoteMeasuredRequestRecordsProviderUsage(t *testing.T) {
	corecompaction.ClearMeasuredRequests()
	corecompaction.NoteMeasuredRequest("prefix-a", 777, 6)
	want := corecompaction.MeasuredRequest{PromptTokens: 777, HistoryLength: 6, PrefixKey: "prefix-a"}
	if got := corecompaction.MeasuredRequestFor("prefix-a"); !reflect.DeepEqual(got, &want) {
		t.Fatalf("record = %#v, want %#v", got, want)
	}
}

func TestNoteMeasuredRequestSkipsMissingUsage(t *testing.T) {
	corecompaction.ClearMeasuredRequests()
	corecompaction.NoteMeasuredRequest("prefix-a", nil, 3)
	if got := corecompaction.MeasuredRequestFor("prefix-a"); got != nil {
		t.Fatalf("record = %#v, want nil", got)
	}
}

func TestNoteMeasuredRequestSkipsMissingPrefix(t *testing.T) {
	corecompaction.ClearMeasuredRequests()
	corecompaction.NoteMeasuredRequest("", 500, 3)
	if got := corecompaction.MeasuredRequestFor(""); got != nil {
		t.Fatalf("record = %#v, want nil", got)
	}
}
