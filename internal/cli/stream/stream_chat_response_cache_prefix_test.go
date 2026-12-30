// 缓存前缀归因测试：首轮冷标记、相同前缀、系统提示词移动与缓存断点评估。
//
// 来源：extensions/cli/src/stream/streamChatResponse.cachePrefix.test.ts
package stream_test

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

func TestCachePrefixClassifiesFirstRequestCold(t *testing.T) {
	header := cache.RequestHeader{Model: "test-model", SystemMessage: testStr("prompt v1")}
	if verdict := cache.ClassifyCachePrefix(nil, header, false); verdict != nil {
		t.Fatalf("verdict = %#v, want nil", verdict)
	}
}

func TestCachePrefixReportsUnchangedPrefixFull(t *testing.T) {
	header := cache.RequestHeader{Model: "test-model", SystemMessage: testStr("prompt v1")}
	previous := header
	verdict := cache.ClassifyCachePrefix(&previous, header, false)
	if verdict == nil || verdict.State != cache.CachePrefixFull || len(verdict.Reasons) != 0 {
		t.Fatalf("verdict = %#v", verdict)
	}
}

func TestCachePrefixNamesMovedSystemMessage(t *testing.T) {
	previous := cache.RequestHeader{Model: "test-model", SystemMessage: testStr("prompt v1")}
	current := cache.RequestHeader{Model: "test-model", SystemMessage: testStr("prompt v2")}
	verdict := cache.ClassifyCachePrefix(&previous, current, false)
	if verdict == nil || verdict.State != cache.CachePrefixInvalidated {
		t.Fatalf("verdict = %#v", verdict)
	}
	if len(verdict.Reasons) != 1 || verdict.Reasons[0] != "systemMessage" {
		t.Fatalf("reasons = %#v", verdict.Reasons)
	}
}

func TestCachePrefixRemembersLastStateForStatusBar(t *testing.T) {
	cache.ForgetLastRequestCacheState(nil)
	t.Cleanup(func() { cache.ForgetLastRequestCacheState(nil) })
	state := cache.LastRequestCacheState{State: cache.CachePrefixInvalidated, Reasons: []string{"systemMessage"}, HitRate: 0}
	cache.RememberLastRequestCacheState(state, nil)
	got := cache.GetLastRequestCacheState(nil)
	if got == nil || got.State != cache.CachePrefixInvalidated || len(got.Reasons) != 1 || got.Reasons[0] != "systemMessage" || got.HitRate != 0 {
		t.Fatalf("state = %#v", got)
	}
}

func TestCacheBreakReportAssessment(t *testing.T) {
	cache.ForgetCacheRounds()
	t.Cleanup(cache.ForgetCacheRounds)
	warm := cache.CacheRound{InputTokens: 5000, CacheReadTokens: 4990}
	previous := warm
	if cache.AssessCacheBreak(&previous, warm).Report {
		t.Fatal("warm-to-warm should not report")
	}
	cold := cache.CacheRound{InputTokens: 5000, CacheReadTokens: 0}
	assessment := cache.AssessCacheBreak(&previous, cold)
	if !assessment.Report {
		t.Fatalf("assessment = %#v, want report", assessment)
	}
	if assessment.DropPoints <= 0 {
		t.Fatalf("drop points = %v", assessment.DropPoints)
	}
	// 未缓存的短请求不报告。
	none := cache.CacheRound{InputTokens: 5000, CacheReadTokens: 0}
	if cache.AssessCacheBreak(&none, cache.CacheRound{InputTokens: 5000, CacheReadTokens: 0}).Report {
		t.Fatal("uncached history should stay quiet")
	}
}
