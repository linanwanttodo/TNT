// 回合用量账本按 agent 分行与系统提示词重写标记测试，含缓存断点报告引用重写原因。
//
// 来源：extensions/cli/src/stream/usageTelemetry.turnLedger.test.ts
package stream_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/cache"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func turnLedgerStrPtr(value string) *string { return &value }

func recordTurnLedgerRound(agentType, sessionID string, systemPromptRewritten bool, promptCacheKey *string, withCacheBreak bool) {
	fullUsage := map[string]any{
		"prompt_tokens":         4000,
		"completion_tokens":     5,
		"prompt_tokens_details": map[string]any{"cached_tokens": 3900},
	}
	var comparison *corestream.CachePrefixComparison
	if withCacheBreak {
		comparison = &corestream.CachePrefixComparison{
			Previous: &cache.RequestHeader{Model: "m"},
			Current:  cache.RequestHeader{Model: "m"},
		}
	}
	var agentPtr, sessionPtr *string
	if agentType != "" {
		agentPtr = turnLedgerStrPtr(agentType)
	}
	if sessionID != "" {
		sessionPtr = turnLedgerStrPtr(sessionID)
	}
	corestream.RecordRoundAccounting(corestream.RecordRoundAccountingOptions{
		RequestStartTime:      1000,
		ResponseEndTime:       2000,
		InputTokens:           4000,
		OutputTokens:          5,
		Model:                 map[string]any{"model": "test-model"},
		FullUsage:             fullUsage,
		PromptCacheKey:        promptCacheKey,
		CachePrefixComparison: comparison,
		AgentType:             agentPtr,
		SessionID:             sessionPtr,
		SystemPromptRewritten: systemPromptRewritten,
	})
}

func TestTurnUsageLedgerPerAgentRows(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Cleanup(func() { corestream.CurrentEngineSessionIDHook = func() string { return "" } })

	t.Run("keeps two parallel agents' rounds in their own rows", func(t *testing.T) {
		corestream.BeginTurnUsage()
		recordTurnLedgerRound("explorer", "child-1", false, nil, false)
		recordTurnLedgerRound("explorer", "child-2", false, nil, false)
		rows := corestream.PeekTurnUsageRows()
		if len(rows) != 2 {
			t.Fatalf("rows = %+v, want 2", rows)
		}
		bySession := map[string]corestream.TurnUsageSnapshot{}
		for _, row := range rows {
			if row.SessionID != nil {
				bySession[*row.SessionID] = row
			}
		}
		first, hasFirst := bySession["child-1"]
		second, hasSecond := bySession["child-2"]
		if !hasFirst || !hasSecond {
			t.Fatalf("rows = %+v, want child-1 and child-2", rows)
		}
		if first.AgentType == nil || *first.AgentType != "explorer" || first.Rounds != 1 || first.InputTokens != 4000 {
			t.Fatalf("child-1 row = %+v", first)
		}
		if second.AgentType == nil || *second.AgentType != "explorer" || second.Rounds != 1 {
			t.Fatalf("child-2 row = %+v", second)
		}
	})

	t.Run("merges interleaved rounds of the same agent into its row", func(t *testing.T) {
		corestream.BeginTurnUsage()
		recordTurnLedgerRound("explorer", "child-1", false, nil, false)
		recordTurnLedgerRound("planner", "child-2", false, nil, false)
		recordTurnLedgerRound("explorer", "child-1", false, nil, false)
		rows := corestream.PeekTurnUsageRows()
		if len(rows) != 2 {
			t.Fatalf("rows = %+v, want 2", rows)
		}
		var explorer, planner *corestream.TurnUsageSnapshot
		for i := range rows {
			if rows[i].SessionID != nil && *rows[i].SessionID == "child-1" {
				explorer = &rows[i]
			}
			if rows[i].SessionID != nil && *rows[i].SessionID == "child-2" {
				planner = &rows[i]
			}
		}
		if explorer == nil || explorer.Rounds != 2 || explorer.InputTokens != 8000 {
			t.Fatalf("explorer = %+v", explorer)
		}
		if planner == nil || planner.Rounds != 1 {
			t.Fatalf("planner = %+v", planner)
		}
	})

	t.Run("keeps the main surface's row apart from the agents' rows", func(t *testing.T) {
		corestream.BeginTurnUsage()
		recordTurnLedgerRound("explorer", "child-1", false, nil, false)
		recordTurnLedgerRound("", "", false, nil, false)
		main := corestream.PeekTurnUsage()
		if main == nil || main.Rounds != 1 || main.InputTokens != 4000 {
			t.Fatalf("peek = %+v", main)
		}
		rows := corestream.PeekTurnUsageRows()
		if len(rows) != 2 {
			t.Fatalf("rows = %+v, want 2", rows)
		}
		if rows[0].AgentType != nil {
			t.Fatalf("rows[0].agentType = %v, want nil", *rows[0].AgentType)
		}
		if rows[1].AgentType == nil || *rows[1].AgentType != "explorer" {
			t.Fatalf("rows[1] = %+v", rows[1])
		}
		if ended := corestream.EndTurnUsage(); ended == nil || ended.Rounds != 1 {
			t.Fatalf("ended = %+v", ended)
		}
	})

	t.Run("restarts every row when a new turn begins", func(t *testing.T) {
		corestream.BeginTurnUsage()
		recordTurnLedgerRound("explorer", "child-1", false, nil, false)
		corestream.BeginTurnUsage()
		if rows := corestream.PeekTurnUsageRows(); len(rows) != 0 {
			t.Fatalf("rows = %+v, want none", rows)
		}
	})
}

func lastCacheBreakReasons(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read cache break dir: %v", err)
	}
	if len(entries) == 0 {
		t.Fatal("no cache break report was written")
	}
	data, err := os.ReadFile(filepath.Join(dir, entries[len(entries)-1].Name()))
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var parsed struct {
		Reasons []string `json:"reasons"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse report: %v", err)
	}
	return parsed.Reasons
}

func TestSystemPromptRewriteMarkerOnLedgerRow(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Cleanup(func() { corestream.CurrentEngineSessionIDHook = func() string { return "" } })

	t.Run("marks the row whose round rewrote the prompt", func(t *testing.T) {
		corestream.BeginTurnUsage()
		recordTurnLedgerRound("", "", true, nil, false)
		recordTurnLedgerRound("", "", false, nil, false)
		main := corestream.PeekTurnUsage()
		if main == nil || main.Rounds != 2 || !main.SystemPromptRewritten {
			t.Fatalf("peek = %+v", main)
		}
	})

	t.Run("marks only the agent row that rewrote", func(t *testing.T) {
		corestream.BeginTurnUsage()
		recordTurnLedgerRound("explorer", "child-1", false, nil, false)
		recordTurnLedgerRound("planner", "child-2", true, nil, false)
		rows := corestream.PeekTurnUsageRows()
		if len(rows) != 2 {
			t.Fatalf("rows = %+v, want 2", rows)
		}
		for _, row := range rows {
			if row.SessionID == nil {
				continue
			}
			switch *row.SessionID {
			case "child-1":
				if row.SystemPromptRewritten {
					t.Fatalf("child-1 systemPromptRewritten = true, want false")
				}
			case "child-2":
				if !row.SystemPromptRewritten {
					t.Fatalf("child-2 systemPromptRewritten = false, want true")
				}
			}
		}
	})

	t.Run("names the rewrite as a cause when the round also breaks the cache", func(t *testing.T) {
		dir := t.TempDir()
		prevDir := cache.CacheBreaksDir
		cache.CacheBreaksDir = func(string) string { return dir }
		t.Cleanup(func() { cache.CacheBreaksDir = prevDir })

		key := "rewrite-round"
		cache.ForgetCacheRounds()
		round := cache.CacheRound{InputTokens: 10000, CacheReadTokens: 9000}
		cache.RecordCacheRound(&key, round)
		corestream.RecordRoundAccounting(corestream.RecordRoundAccountingOptions{
			RequestStartTime: 1000,
			ResponseEndTime:  2000,
			InputTokens:      10000,
			OutputTokens:     5,
			Model:            map[string]any{"model": "test-model"},
			FullUsage: map[string]any{
				"prompt_tokens":         10000,
				"completion_tokens":     5,
				"prompt_tokens_details": map[string]any{"cached_tokens": 2000},
			},
			PromptCacheKey: &key,
			CachePrefixComparison: &corestream.CachePrefixComparison{
				Previous: &cache.RequestHeader{Model: "m"},
				Current:  cache.RequestHeader{Model: "m"},
			},
			SystemPromptRewritten: true,
		})
		reasons := lastCacheBreakReasons(t, dir)
		found := false
		for _, reason := range reasons {
			if reason == cache.SYSTEM_PROMPT_REWRITE_REASON {
				found = true
			}
		}
		if !found {
			t.Fatalf("reasons = %#v, want %q", reasons, cache.SYSTEM_PROMPT_REWRITE_REASON)
		}
	})

	t.Run("keeps the report without a rewrite cause on a plain break", func(t *testing.T) {
		dir := t.TempDir()
		prevDir := cache.CacheBreaksDir
		cache.CacheBreaksDir = func(string) string { return dir }
		t.Cleanup(func() { cache.CacheBreaksDir = prevDir })

		key := "plain-break"
		cache.ForgetCacheRounds()
		round := cache.CacheRound{InputTokens: 10000, CacheReadTokens: 9000}
		cache.RecordCacheRound(&key, round)
		corestream.RecordRoundAccounting(corestream.RecordRoundAccountingOptions{
			RequestStartTime: 1000,
			ResponseEndTime:  2000,
			InputTokens:      10000,
			OutputTokens:     5,
			Model:            map[string]any{"model": "test-model"},
			FullUsage: map[string]any{
				"prompt_tokens":         10000,
				"completion_tokens":     5,
				"prompt_tokens_details": map[string]any{"cached_tokens": 2000},
			},
			PromptCacheKey: &key,
			CachePrefixComparison: &corestream.CachePrefixComparison{
				Previous: &cache.RequestHeader{Model: "m"},
				Current:  cache.RequestHeader{Model: "m"},
			},
		})
		reasons := lastCacheBreakReasons(t, dir)
		for _, reason := range reasons {
			if reason == cache.SYSTEM_PROMPT_REWRITE_REASON {
				t.Fatalf("reasons = %#v, should not include %q", reasons, cache.SYSTEM_PROMPT_REWRITE_REASON)
			}
		}
	})
}
