// 会话冷启动缓存归因、压缩用量账本、未上报请求计数与按 agent 分行用量的 parity 测试。
// 来源：extensions/cli/src/session/usage.test.ts
package session

import (
	"math"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func setupUsageTest(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TNT_TEST", "")
	coresession.SessionStoreSingleton.ClearAll()
	coresession.ClearSession()
	coresession.GetSessionManager().Clear()
	t.Cleanup(func() {
		coresession.ClearSession()
		coresession.GetSessionManager().Clear()
		coresession.SessionStoreSingleton.ReleaseAll()
		coresession.SessionStoreSingleton.ClearAll()
	})
}

func usageWithCache(cached, cacheWrite int) core.Usage {
	return core.Usage{
		PromptTokens:        500,
		CompletionTokens:    100,
		PromptTokensDetails: &core.PromptTokensDetail{CachedTokens: cached, CacheWriteTokens: cacheWrite},
	}
}

func TestSessionColdStartCacheAttribution(t *testing.T) {
	t.Run("records the first turn request separately", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, usageWithCache(0, 512), "turn", false, nil)
		cold := coresession.GetSessionUsage().ColdStart
		if cold == nil || *cold != (core.ColdStartUsage{InputTokens: 500, CachedTokens: 0, CacheWriteTokens: 512}) {
			t.Fatalf("coldStart = %+v", cold)
		}
	})

	t.Run("does not let later requests overwrite the cold start", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, usageWithCache(0, 512), "turn", false, nil)
		coresession.TrackSessionUsage(0.01, usageWithCache(480, 0), "turn", false, nil)
		cold := coresession.GetSessionUsage().ColdStart
		if cold == nil || *cold != (core.ColdStartUsage{InputTokens: 500, CachedTokens: 0, CacheWriteTokens: 512}) {
			t.Fatalf("coldStart = %+v", cold)
		}
	})

	t.Run("still accumulates cold-start tokens into the session totals", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, usageWithCache(0, 512), "turn", false, nil)
		coresession.TrackSessionUsage(0.01, usageWithCache(480, 0), "turn", false, nil)
		usage := coresession.GetSessionUsage()
		if usage.PromptTokensDetails == nil || usage.PromptTokensDetails.CachedTokens != 480 || usage.PromptTokensDetails.CacheWriteTokens != 512 {
			t.Fatalf("details = %+v", usage.PromptTokensDetails)
		}
	})

	t.Run("does not count a compaction request as the cold start", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, usageWithCache(0, 512), "compaction", false, nil)
		if coresession.GetSessionUsage().ColdStart != nil {
			t.Fatal("compaction set coldStart")
		}
		coresession.TrackSessionUsage(0.01, usageWithCache(0, 384), "turn", false, nil)
		cold := coresession.GetSessionUsage().ColdStart
		if cold == nil || *cold != (core.ColdStartUsage{InputTokens: 500, CachedTokens: 0, CacheWriteTokens: 384}) {
			t.Fatalf("coldStart = %+v", cold)
		}
	})

	t.Run("records a cold start again after a new session begins", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, usageWithCache(0, 512), "turn", false, nil)
		coresession.ClearSession()
		coresession.TrackSessionUsage(0.01, usageWithCache(0, 256), "turn", false, nil)
		cold := coresession.GetSessionUsage().ColdStart
		if cold == nil || *cold != (core.ColdStartUsage{InputTokens: 500, CachedTokens: 0, CacheWriteTokens: 256}) {
			t.Fatalf("coldStart = %+v", cold)
		}
	})
}

func TestCompactionUsageAccounting(t *testing.T) {
	request := func(promptTokens, completionTokens, cachedTokens, cacheWriteTokens int) core.Usage {
		return core.Usage{
			PromptTokens:        promptTokens,
			CompletionTokens:    completionTokens,
			PromptTokensDetails: &core.PromptTokensDetail{CachedTokens: cachedTokens, CacheWriteTokens: cacheWriteTokens},
		}
	}

	t.Run("counts a compaction request apart from the cold start", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.25, request(20000, 800, 12000, 0), "compaction", false, nil)
		usage := coresession.GetSessionUsage()
		compaction := usage.Compaction
		if compaction == nil {
			t.Fatal("compaction = nil")
		}
		if compaction.Requests != 1 || compaction.InputTokens != 20000 || compaction.OutputTokens != 800 || compaction.CachedTokens != 12000 || compaction.CacheWriteTokens != 0 || compaction.Cost != 0.25 {
			t.Fatalf("compaction = %+v", compaction)
		}
		if usage.ColdStart != nil {
			t.Fatalf("coldStart = %+v, want nil", usage.ColdStart)
		}
	})

	t.Run("accumulates compaction requests and logs the cache read with the cost", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.25, request(20000, 800, 12000, 0), "compaction", false, nil)
		coresession.TrackSessionUsage(0.05, request(4000, 200, 0, 4000), "compaction", false, nil)
		compaction := coresession.GetSessionUsage().Compaction
		if compaction == nil || compaction.Requests != 2 || compaction.InputTokens != 24000 || compaction.OutputTokens != 1000 || compaction.CachedTokens != 12000 || compaction.CacheWriteTokens != 4000 {
			t.Fatalf("compaction = %+v", compaction)
		}
		if math.Abs(compaction.Cost-0.3) > 1e-10 {
			t.Fatalf("cost = %v, want 0.3", compaction.Cost)
		}
	})

	t.Run("clears the compaction bucket with the session", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.25, request(20000, 800, 12000, 0), "compaction", false, nil)
		coresession.ClearSession()
		if coresession.GetSessionUsage().Compaction != nil {
			t.Fatal("compaction survived clearSession")
		}
	})

	t.Run("does not count a turn as compaction", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, request(500, 100, 0, 512), "turn", false, nil)
		if coresession.GetSessionUsage().Compaction != nil {
			t.Fatal("turn counted as compaction")
		}
	})
}

func TestUnreportedUsageRequests(t *testing.T) {
	silent := core.Usage{PromptTokens: 0, CompletionTokens: 0}
	reported := core.Usage{PromptTokens: 1200, CompletionTokens: 80}

	t.Run("counts a completed round that carried no token counts", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0, silent, "turn", false, nil)
		if got := coresession.GetSessionUsage().UnreportedUsageRequests; got != 1 {
			t.Fatalf("unreported = %d, want 1", got)
		}
	})

	t.Run("counts a round that ended before any usage arrived", func(t *testing.T) {
		setupUsageTest(t)
		coresession.NoteUnreportedRequest()
		if got := coresession.GetSessionUsage().UnreportedUsageRequests; got != 1 {
			t.Fatalf("unreported = %d, want 1", got)
		}
	})

	t.Run("does not count a round the provider reported", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, reported, "turn", false, nil)
		if got := coresession.GetSessionUsage().UnreportedUsageRequests; got != 0 {
			t.Fatalf("unreported = %d, want 0", got)
		}
	})

	t.Run("keeps both sides so the ratio can say what it covers", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, reported, "turn", false, nil)
		coresession.TrackSessionUsage(0.02, core.Usage{PromptTokens: 2000, CompletionTokens: 90}, "turn", false, nil)
		coresession.NoteUnreportedRequest()
		usage := coresession.GetSessionUsage()
		if usage.ReportedUsageRequests != 2 || usage.UnreportedUsageRequests != 1 {
			t.Fatalf("reported=%d unreported=%d", usage.ReportedUsageRequests, usage.UnreportedUsageRequests)
		}
	})

	t.Run("clears with the session", func(t *testing.T) {
		setupUsageTest(t)
		coresession.NoteUnreportedRequest()
		coresession.NoteUnreportedRequest()
		coresession.ClearSession()
		if got := coresession.GetSessionUsage().UnreportedUsageRequests; got != 0 {
			t.Fatalf("unreported = %d, want 0", got)
		}
	})
}

func TestCompactionReductionBuckets(t *testing.T) {
	cases := []struct {
		ratio float64
		want  core.CompactionReductionBucket
	}{
		{0.005, core.CompactionReductionThresholdFloor},
		{0.2, core.CompactionReductionLt50},
		{0.5, core.CompactionReduction50To79},
		{0.79, core.CompactionReduction50To79},
		{0.8, core.CompactionReduction80To99},
		{0.99, core.CompactionReduction80To99},
		{1, core.CompactionReductionGte100},
	}
	for _, tc := range cases {
		if got := coresession.CompactionReductionBucket(tc.ratio); got != tc.want {
			t.Fatalf("CompactionReductionBucket(%v) = %q, want %q", tc.ratio, got, tc.want)
		}
	}

	t.Run("counts each compaction into its bucket", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackCompactionReduction(0.6)
		coresession.TrackCompactionReduction(0.95)
		coresession.TrackCompactionReduction(0.003)
		compaction := coresession.GetSessionUsage().Compaction
		if compaction == nil {
			t.Fatal("compaction = nil")
		}
		want := map[core.CompactionReductionBucket]int{
			core.CompactionReduction50To79:         1,
			core.CompactionReduction80To99:         1,
			core.CompactionReductionThresholdFloor: 1,
		}
		if !reflect.DeepEqual(compaction.ReductionBuckets, want) {
			t.Fatalf("reductionBuckets = %+v, want %+v", compaction.ReductionBuckets, want)
		}
	})

	t.Run("keeps the bucket tallies beside the compaction totals", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.25, core.Usage{
			PromptTokens: 20000, CompletionTokens: 800,
			PromptTokensDetails: &core.PromptTokensDetail{},
		}, "compaction", false, nil)
		coresession.TrackCompactionReduction(0.7)
		compaction := coresession.GetSessionUsage().Compaction
		if compaction == nil || compaction.Requests != 1 || compaction.InputTokens != 20000 {
			t.Fatalf("compaction = %+v", compaction)
		}
		if !reflect.DeepEqual(compaction.ReductionBuckets, map[core.CompactionReductionBucket]int{core.CompactionReduction50To79: 1}) {
			t.Fatalf("reductionBuckets = %+v", compaction.ReductionBuckets)
		}
	})
}

func TestPerAgentUsageRows(t *testing.T) {
	usage := func(promptTokens, completionTokens int) core.Usage {
		return core.Usage{PromptTokens: promptTokens, CompletionTokens: completionTokens}
	}

	t.Run("keeps two parallel agents' usage in separate rows", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.1, usage(1000, 100), "turn", false, &coresession.SessionUsageMeta{AgentType: "explorer", SessionID: "child-1"})
		coresession.TrackSessionUsage(0.2, usage(2000, 200), "turn", false, &coresession.SessionUsageMeta{AgentType: "explorer", SessionID: "child-2"})
		rows := coresession.GetSessionUsage().AgentRows
		if len(rows) != 2 {
			t.Fatalf("rows = %+v", rows)
		}
		if rows[0] != (core.AgentUsageRow{AgentType: "explorer", SessionID: "child-1", Cost: 0.1, PromptTokens: 1000, CompletionTokens: 100, Rounds: 1}) {
			t.Fatalf("row0 = %+v", rows[0])
		}
		if rows[1].AgentType != "explorer" || rows[1].SessionID != "child-2" || rows[1].Rounds != 1 {
			t.Fatalf("row1 = %+v", rows[1])
		}
	})

	t.Run("merges later rounds of the same agent into its row", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.1, usage(1000, 100), "turn", false, &coresession.SessionUsageMeta{AgentType: "explorer", SessionID: "child-1"})
		coresession.TrackSessionUsage(0.05, usage(500, 50), "turn", false, &coresession.SessionUsageMeta{AgentType: "explorer", SessionID: "child-1"})
		rows := coresession.GetSessionUsage().AgentRows
		if len(rows) != 1 || rows[0].PromptTokens != 1500 || rows[0].CompletionTokens != 150 || rows[0].Rounds != 2 {
			t.Fatalf("rows = %+v", rows)
		}
		if math.Abs(rows[0].Cost-0.15) > 1e-10 {
			t.Fatalf("cost = %v", rows[0].Cost)
		}
	})

	t.Run("leaves the process-wide totals untouched", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.1, usage(1000, 100), "turn", false, &coresession.SessionUsageMeta{AgentType: "explorer", SessionID: "child-1"})
		coresession.TrackSessionUsage(0.3, usage(3000, 300), "turn", false, nil)
		session := coresession.GetSessionUsage()
		if math.Abs(session.TotalCost-0.4) > 1e-10 || session.PromptTokens != 4000 || session.CompletionTokens != 400 {
			t.Fatalf("session = %+v", session)
		}
	})

	t.Run("clears the agent rows with the session", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.1, usage(1000, 100), "turn", false, &coresession.SessionUsageMeta{AgentType: "explorer", SessionID: "child-1"})
		coresession.ClearSession()
		if rows := coresession.GetSessionUsage().AgentRows; len(rows) != 0 {
			t.Fatalf("rows = %+v, want empty", rows)
		}
	})
}

func TestSystemPromptRewriteAudit(t *testing.T) {
	usage := core.Usage{PromptTokens: 1000, CompletionTokens: 100}

	t.Run("counts the rounds that rewrote the system prompt", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, usage, "turn", false, &coresession.SessionUsageMeta{SystemPromptRewritten: true})
		coresession.TrackSessionUsage(0.01, usage, "turn", false, nil)
		coresession.TrackSessionUsage(0.01, usage, "turn", false, &coresession.SessionUsageMeta{SystemPromptRewritten: true})
		if got := coresession.GetSessionUsage().SystemPromptRewrites; got != 2 {
			t.Fatalf("systemPromptRewrites = %d, want 2", got)
		}
	})

	t.Run("stays undefined while no round rewrote", func(t *testing.T) {
		setupUsageTest(t)
		coresession.TrackSessionUsage(0.01, usage, "turn", false, nil)
		if got := coresession.GetSessionUsage().SystemPromptRewrites; got != 0 {
			t.Fatalf("systemPromptRewrites = %d, want 0", got)
		}
	})
}
