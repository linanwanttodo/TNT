// 缓存守卫端到端测试：增长会话保持沉默，真正丢失缓存的轮次留下一份报告。
//
// 原测试通过真实 CLI 进程 + 模拟 provider 校验整条链。Go 侧的 CLI test-utils
// （cli-helpers / mock-llm-server，batch 18）尚未落盘，这里在与 provider 相同的
// 计数形状上走同一套 core/cache 链（评估、记录、报告落盘、尾部阈值），
// 等 test-utils 落盘后升级为真实子进程 e2e。
//
// shortcut: CLI 子进程与 mock provider 未落盘，当前为 core/cache 链级仿真；batch 18 test-utils 落盘后升级为真实 e2e
//
// 来源：extensions/cli/src/cache/cacheGuard.e2e.test.ts
package cache_test

import (
	"encoding/json"
	"math"
	"os"
	"strings"
	"testing"

	corecache "github.com/linanwanttodo/TNT/internal/core/cache"
)

const guardToolRounds = 6
const guardCharsPerToken = 4

type guardTurn struct {
	turn            int
	promptTokens    int
	cacheReadTokens int
}

// simulateCachedSession 模拟一个按前缀缓存计费的 provider：前缀保持时读回上一轮
// 完整提示词，被驱逐的轮次读回 0。
func simulateCachedSession(evictOnTurn int) []guardTurn {
	turns := make([]guardTurn, 0, guardToolRounds)
	previousPromptTokens := 0
	previousHolds := false
	for turn := 1; turn <= guardToolRounds; turn++ {
		promptTokens := 1000 + 20*turn
		cacheReadTokens := 0
		if evictOnTurn != turn && previousHolds {
			cacheReadTokens = previousPromptTokens
		}
		turns = append(turns, guardTurn{turn: turn, promptTokens: promptTokens, cacheReadTokens: cacheReadTokens})
		previousPromptTokens = promptTokens
		previousHolds = true
	}
	return turns
}

func guardRates(turns []guardTurn) []float64 {
	rates := make([]float64, len(turns))
	for i, turn := range turns {
		rates[i] = float64(turn.cacheReadTokens) / float64(turn.promptTokens)
	}
	return rates
}

func TestCacheGuardGrowingSession(t *testing.T) {
	t.Run("calls no break while every round extends the cached prefix", func(t *testing.T) {
		corecache.ForgetCacheRounds()
		turns := simulateCachedSession(0)
		reports := 0
		for _, turn := range turns {
			previous := corecache.RecallCacheRound(nil)
			current := corecache.CacheRound{InputTokens: turn.promptTokens, CacheReadTokens: turn.cacheReadTokens}
			if assessment := corecache.AssessCacheBreak(previous, current); assessment.Report {
				reports++
			}
			corecache.RecordCacheRound(nil, current)
		}

		if turns[0].cacheReadTokens != 0 {
			t.Fatalf("first turn should be cold: %+v", turns[0])
		}
		for i := 1; i < len(turns); i++ {
			if turns[i].cacheReadTokens != turns[i-1].promptTokens {
				t.Fatalf("turn %d should read previous prompt: %+v", i, turns[i])
			}
		}
		rates := guardRates(turns)
		tail := corecache.TailCacheHitRate(rates)
		if tail == nil || *tail < corecache.CacheHitFloor(nil) {
			t.Fatalf("tail = %v, want >= floor", tail)
		}
		if !corecache.MeetsCacheHitFloor(rates) {
			t.Fatal("warm session should meet floor")
		}
		if reports != 0 {
			t.Fatalf("reports = %d, want 0", reports)
		}
	})

	t.Run("writes one report when a round really loses its cache", func(t *testing.T) {
		corecache.ForgetCacheRounds()
		globalDir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", globalDir)
		previousSession := corecache.CurrentSessionID
		corecache.CurrentSessionID = func() string { return "cache-guard-session" }
		t.Cleanup(func() { corecache.CurrentSessionID = previousSession })

		turns := simulateCachedSession(guardToolRounds)
		var reportPath *string
		var lastAssessment *corecache.CacheBreakAssessment
		for _, turn := range turns {
			previous := corecache.RecallCacheRound(nil)
			current := corecache.CacheRound{InputTokens: turn.promptTokens, CacheReadTokens: turn.cacheReadTokens}
			assessment := corecache.AssessCacheBreak(previous, current)
			if assessment.Report {
				copied := assessment
				lastAssessment = &copied
				reportPath = corecache.WriteCacheBreakReport(corecache.WriteCacheBreakReportOptions{
					Verdict:    &corecache.CachePrefixVerdict{State: corecache.CachePrefixFull, Reasons: []string{}},
					Previous:   testHeader(),
					Current:    testHeader(),
					Assessment: assessment,
				})
			}
			corecache.RecordCacheRound(nil, current)
		}
		if reportPath == nil {
			t.Fatal("expected a cache break report")
		}
		data, err := os.ReadFile(*reportPath)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(data, &body); err != nil {
			t.Fatal(err)
		}
		previousTurn := turns[guardToolRounds-2]
		lastTurn := turns[guardToolRounds-1]
		hitRate := normalizedMap(t, body["hitRate"])
		wantPrevious := float64(previousTurn.cacheReadTokens) / float64(previousTurn.promptTokens)
		if math.Abs(hitRate["previous"].(float64)-round4(wantPrevious)) > 1e-4 {
			t.Errorf("hitRate.previous = %v, want ~%v", hitRate["previous"], wantPrevious)
		}
		if hitRate["current"].(float64) != 0 {
			t.Errorf("hitRate.current = %v, want 0", hitRate["current"])
		}
		missed := minIntValue(previousTurn.promptTokens, lastTurn.promptTokens)
		if int(body["missedTokens"].(float64)) != missed {
			t.Errorf("missedTokens = %v, want %d", body["missedTokens"], missed)
		}
		if lastAssessment == nil || !lastAssessment.Report {
			t.Error("expected final assessment to report")
		}

		// 聚合下限的反向对照：该会话尾部确实低于下限。
		rates := guardRates(turns)
		if corecache.MeetsCacheHitFloor(rates) {
			t.Error("drifted session should not meet floor")
		}
		tail := corecache.TailCacheHitRate(rates)
		if tail == nil || *tail >= corecache.CacheHitFloor(nil) {
			t.Errorf("tail = %v, should be below floor", tail)
		}
	})
}

func TestCacheGuardResumePrefixIdentity(t *testing.T) {
	t.Skip("shortcut: CLI 子进程与 mock LLM test-utils 未落盘，resume 前缀字节一致性无法在 core/cache 层验证；batch 18 落盘后恢复")
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

func minIntValue(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var _ = strings.Contains
