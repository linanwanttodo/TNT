// 缓存断点报告测试：命中率、断点评估、作用域记忆、前缀差异描述与报告落盘。
//
// 来源：extensions/cli/src/cache/cacheBreakReport.test.ts
package cache_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corecache "github.com/linanwanttodo/TNT/internal/core/cache"
)

func testHeader(mutate ...func(*corecache.RequestHeader)) corecache.RequestHeader {
	system := "line one\nline two\nline three"
	header := corecache.RequestHeader{
		Model:         "test-model",
		SystemMessage: &system,
		Tools: []any{
			map[string]any{
				"type":     "function",
				"function": map[string]any{"name": "Read", "description": "read", "parameters": map[string]any{}},
			},
			map[string]any{
				"type":     "function",
				"function": map[string]any{"name": "Bash", "description": "run", "parameters": map[string]any{}},
			},
		},
	}
	for _, edit := range mutate {
		edit(&header)
	}
	return header
}

func systemHeader(system string) corecache.RequestHeader {
	return testHeader(func(header *corecache.RequestHeader) {
		header.SystemMessage = &system
	})
}

func strPtr(value string) *string { return &value }
func intPtr(value int) *int       { return &value }

func TestCacheHitRate(t *testing.T) {
	if got := corecache.CacheHitRate(corecache.CacheRound{InputTokens: 1000, CacheReadTokens: 250}); got != 0.25 {
		t.Errorf("hit rate = %v, want 0.25", got)
	}
	if got := corecache.CacheHitRate(corecache.CacheRound{InputTokens: 0, CacheReadTokens: 0}); got != 0 {
		t.Errorf("hit rate = %v, want 0", got)
	}
	if got := corecache.CacheHitRate(corecache.CacheRound{InputTokens: 100, CacheReadTokens: 140}); got != 1 {
		t.Errorf("hit rate = %v, want 1", got)
	}
}

func TestAssessCacheBreak(t *testing.T) {
	reported := true
	warm := corecache.CacheRound{InputTokens: 100_000, CacheReadTokens: 100_000, ReportedCache: &reported}
	cold := corecache.CacheRound{InputTokens: 9_000, CacheReadTokens: 2_700}

	t.Run("needs a previous round to call anything a miss", func(t *testing.T) {
		assessment := corecache.AssessCacheBreak(nil, cold)
		if assessment.Report || assessment.MissedTokens != 0 {
			t.Fatalf("assessment = %+v", assessment)
		}
	})

	t.Run("does not count a growing prompt as a miss", func(t *testing.T) {
		assessment := corecache.AssessCacheBreak(&warm, corecache.CacheRound{InputTokens: 120_000, CacheReadTokens: 100_000})
		if assessment.MissedTokens != 0 || assessment.Report {
			t.Fatalf("assessment = %+v", assessment)
		}
	})

	t.Run("keeps a miss inside the noise floor quiet", func(t *testing.T) {
		atFloor := corecache.AssessCacheBreak(&warm, corecache.CacheRound{
			InputTokens:     100_000,
			CacheReadTokens: 100_000 - corecache.CACHE_MISS_NOISE_FLOOR_TOKENS,
		})
		if atFloor.MissedTokens != corecache.CACHE_MISS_NOISE_FLOOR_TOKENS || atFloor.Report {
			t.Fatalf("assessment = %+v", atFloor)
		}
		aboveFloor := corecache.AssessCacheBreak(&warm, corecache.CacheRound{
			InputTokens:     100_000,
			CacheReadTokens: 100_000 - corecache.CACHE_MISS_NOISE_FLOOR_TOKENS - 1,
		})
		if !aboveFloor.Report {
			t.Fatalf("assessment = %+v", aboveFloor)
		}
	})

	t.Run("calls a full miss a break and keeps the display rates", func(t *testing.T) {
		assessment := corecache.AssessCacheBreak(&warm, corecache.CacheRound{InputTokens: 100_000, CacheReadTokens: 0})
		if !assessment.Report || assessment.MissedTokens != 100_000 {
			t.Fatalf("assessment = %+v", assessment)
		}
		if math.Abs(assessment.PreviousRate-1) > 1e-4 || assessment.CurrentRate != 0 || math.Abs(assessment.DropPoints-100) > 0.1 {
			t.Fatalf("rates = %+v", assessment)
		}
	})

	t.Run("does not judge a provider that never reported cache activity", func(t *testing.T) {
		notReported := false
		if corecache.AssessCacheBreak(
			&corecache.CacheRound{InputTokens: 9_000, CacheReadTokens: 0, ReportedCache: &notReported},
			corecache.CacheRound{InputTokens: 9_000, CacheReadTokens: 0},
		).Report {
			t.Error("should not report without reported cache activity")
		}
		if corecache.AssessCacheBreak(
			&corecache.CacheRound{InputTokens: 9_000, CacheReadTokens: 0},
			corecache.CacheRound{InputTokens: 9_000, CacheReadTokens: 0},
		).Report {
			t.Error("should not report without evidence the provider has a cache")
		}
	})

	t.Run("judges a total miss after earlier activity", func(t *testing.T) {
		if !corecache.AssessCacheBreak(
			&corecache.CacheRound{InputTokens: 9_000, CacheReadTokens: 0, ReportedCache: &reported},
			corecache.CacheRound{InputTokens: 9_000, CacheReadTokens: 0},
		).Report {
			t.Error("should report total miss after earlier activity")
		}
	})

	t.Run("remembers the round for the key it was given, and keeps activity sticky", func(t *testing.T) {
		corecache.ForgetCacheRounds()
		if round := corecache.RecallCacheRound(strPtr("a")); round != nil {
			t.Fatalf("expected nil, got %+v", round)
		}
		corecache.RecordCacheRound(strPtr("a"), corecache.CacheRound{InputTokens: 1_000, CacheReadTokens: 500})
		corecache.RecordCacheRound(strPtr("b"), corecache.CacheRound{InputTokens: 1_000, CacheReadTokens: 0})

		roundA := corecache.RecallCacheRound(strPtr("a"))
		roundB := corecache.RecallCacheRound(strPtr("b"))
		if roundA == nil || roundA.ReportedCache == nil || !*roundA.ReportedCache {
			t.Fatalf("round a = %+v", roundA)
		}
		if roundB == nil || roundB.ReportedCache == nil || *roundB.ReportedCache {
			t.Fatalf("round b = %+v", roundB)
		}

		corecache.RecordCacheRound(strPtr("a"), corecache.CacheRound{InputTokens: 1_000, CacheReadTokens: 0})
		roundA = corecache.RecallCacheRound(strPtr("a"))
		if roundA == nil || roundA.ReportedCache == nil || !*roundA.ReportedCache {
			t.Fatalf("sticky round a = %+v", roundA)
		}

		corecache.ForgetCacheRounds()
		if round := corecache.RecallCacheRound(strPtr("a")); round != nil {
			t.Fatalf("expected nil after forget, got %+v", round)
		}
	})

	t.Run("forgets one key when a context rewrite lands", func(t *testing.T) {
		corecache.RecordCacheRound(strPtr("a"), warm)
		corecache.RecordCacheRound(strPtr("b"), warm)
		corecache.ForgetCacheRound(strPtr("a"))
		if corecache.RecallCacheRound(strPtr("a")) != nil {
			t.Error("expected key a forgotten")
		}
		if corecache.RecallCacheRound(strPtr("b")) == nil {
			t.Error("expected key b kept")
		}
		corecache.ForgetCacheRounds()
	})
}

func TestDescribePrefixDiff(t *testing.T) {
	t.Run("records the mode as context for a break that really happened", func(t *testing.T) {
		previous := testHeader(func(h *corecache.RequestHeader) { h.Mode = strPtr("default") })
		current := testHeader(func(h *corecache.RequestHeader) {
			h.Mode = strPtr("plan")
			h.SystemMessage = strPtr("line one\nline two moved")
		})
		diff := corecache.DescribePrefixDiff(previous, current, []string{"systemMessage"})
		mode, ok := diff["mode"].(map[string]any)
		if !ok || mode["before"] != "default" || mode["after"] != "plan" {
			t.Fatalf("mode diff = %#v", diff["mode"])
		}
	})

	t.Run("names the part of the prefix that moved", func(t *testing.T) {
		withRules := func(rules string) corecache.RequestHeader {
			return systemHeader("base text\n\n<context name=\"userRules\">\n" + rules + "\n</context>")
		}
		diff := corecache.DescribePrefixDiff(
			withRules("keep the paths short"),
			withRules("keep the paths short and absolute"),
			[]string{"systemMessage"},
		)
		if diff["systemMessageSections"] != "userRules rewritten" {
			t.Fatalf("systemMessageSections = %#v", diff["systemMessageSections"])
		}
	})

	t.Run("shows the lines of the system message that moved", func(t *testing.T) {
		diff := corecache.DescribePrefixDiff(
			testHeader(),
			systemHeader("line one\nline two changed\nline three"),
			[]string{"systemMessage"},
		)
		systemDiff, ok := diff["systemMessage"].(map[string]any)
		if !ok {
			t.Fatalf("systemMessage diff = %#v", diff["systemMessage"])
		}
		removed, _ := systemDiff["removed"].([]string)
		added, _ := systemDiff["added"].([]string)
		if strings.Join(removed, ",") != "line two" {
			t.Errorf("removed = %v", removed)
		}
		if strings.Join(added, ",") != "line two changed" {
			t.Errorf("added = %v", added)
		}
	})

	t.Run("names the tool whose definition moved, and the ones added or dropped", func(t *testing.T) {
		changed := testHeader(func(h *corecache.RequestHeader) {
			h.Tools = []any{
				map[string]any{
					"type":     "function",
					"function": map[string]any{"name": "Read", "description": "read now more", "parameters": map[string]any{}},
				},
				map[string]any{
					"type":     "function",
					"function": map[string]any{"name": "Bash", "description": "run", "parameters": map[string]any{}},
				},
				map[string]any{
					"type":     "function",
					"function": map[string]any{"name": "New", "description": "fresh", "parameters": map[string]any{}},
				},
			}
		})
		diff := corecache.DescribePrefixDiff(testHeader(), changed, []string{"tools"})
		toolsDiff, ok := diff["tools"].(map[string]any)
		if !ok {
			// 直接字段访问：Go 实现返回结构体（见 cache_break_report.go），用 JSON 归一化断言字段。
			encoded, _ := json.Marshal(diff["tools"])
			toolsDiff = map[string]any{}
			_ = json.Unmarshal(encoded, &toolsDiff)
		}
		if list(toolsDiff["changed"]) != "Read" {
			t.Errorf("changed = %v", toolsDiff["changed"])
		}
		if list(toolsDiff["added"]) != "New" {
			t.Errorf("added = %v", toolsDiff["added"])
		}
		if list(toolsDiff["removed"]) != "" {
			t.Errorf("removed = %v", toolsDiff["removed"])
		}
		if list(toolsDiff["moved"]) != "" {
			t.Errorf("moved = %v", toolsDiff["moved"])
		}
	})

	t.Run("reports a swapped tool order as a move, not as a changed definition", func(t *testing.T) {
		swapped := testHeader(func(h *corecache.RequestHeader) {
			h.Tools = []any{
				map[string]any{
					"type":     "function",
					"function": map[string]any{"name": "Bash", "description": "run", "parameters": map[string]any{}},
				},
				map[string]any{
					"type":     "function",
					"function": map[string]any{"name": "Read", "description": "read", "parameters": map[string]any{}},
				},
			}
		})
		diff := corecache.DescribePrefixDiff(testHeader(), swapped, []string{"tools"})
		toolsDiff := normalizedMap(t, diff["tools"])
		if list(toolsDiff["changed"]) != "" {
			t.Errorf("changed = %v", toolsDiff["changed"])
		}
		if list(toolsDiff["moved"]) != "slot 0: Read -> Bash,slot 1: Bash -> Read" {
			t.Errorf("moved = %v", toolsDiff["moved"])
		}
	})

	t.Run("carries the frozen fields and a rewritten history", func(t *testing.T) {
		temperature := 0.7
		previous := testHeader(func(h *corecache.RequestHeader) {
			zero := 0.0
			h.Temperature = &zero
		})
		current := testHeader(func(h *corecache.RequestHeader) {
			h.Temperature = &temperature
			h.Model = "other-model"
		})
		diff := corecache.DescribePrefixDiff(previous, current, []string{"model", "temperature"})
		modelDiff := normalizedMap(t, diff["model"])
		if modelDiff["before"] != "test-model" || modelDiff["after"] != "other-model" {
			t.Errorf("model diff = %v", modelDiff)
		}
		tempDiff := normalizedMap(t, diff["temperature"])
		if tempDiff["before"] != float64(0) || tempDiff["after"] != float64(0.7) {
			t.Errorf("temperature diff = %v", tempDiff)
		}
		if _, ok := diff["tools"]; ok {
			t.Error("tools should be absent when not a reason")
		}

		rewritten := corecache.DescribePrefixDiff(testHeader(), testHeader(), []string{"history_rewritten"})
		if history, ok := rewritten["history"].(string); !ok || !strings.Contains(history, "rewritten") {
			t.Errorf("history = %#v", rewritten["history"])
		}
	})

	t.Run("says nothing about a field that did not move", func(t *testing.T) {
		diff := corecache.DescribePrefixDiff(testHeader(), testHeader(), []string{"model"})
		if len(diff) != 0 {
			t.Fatalf("diff = %#v, want empty", diff)
		}
	})
}

func normalizedMap(t *testing.T, value any) map[string]any {
	t.Helper()
	if existing, ok := value.(map[string]any); ok {
		return existing
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal diff: %v", err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(encoded, &out); err != nil {
		t.Fatalf("unmarshal diff: %v", err)
	}
	return out
}

func list(value any) string {
	switch typed := value.(type) {
	case []string:
		return strings.Join(typed, ",")
	case []any:
		parts := make([]string, len(typed))
		for i, item := range typed {
			parts[i] = item.(string)
		}
		return strings.Join(parts, ",")
	}
	return ""
}

func TestWriteCacheBreakReport(t *testing.T) {
	t.Run("writes the diff beside the session store and hands back the path", func(t *testing.T) {
		globalDir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", globalDir)
		previousSession := corecache.CurrentSessionID
		corecache.CurrentSessionID = func() string { return "cache-break-session" }
		t.Cleanup(func() { corecache.CurrentSessionID = previousSession })

		previous := testHeader()
		current := systemHeader("line one\nline two became something else\nline three")
		file := corecache.WriteCacheBreakReport(corecache.WriteCacheBreakReportOptions{
			Verdict:  &corecache.CachePrefixVerdict{State: corecache.CachePrefixInvalidated, Reasons: []string{"systemMessage"}},
			Previous: previous,
			Current:  current,
			Assessment: corecache.CacheBreakAssessment{
				Report:       true,
				PreviousRate: 0.9,
				CurrentRate:  0.2,
				DropPoints:   70,
				MissedTokens: 80_000,
			},
		})
		if file == nil {
			t.Fatal("expected a report path")
		}
		data, err := os.ReadFile(*file)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		if err := json.Unmarshal(data, &body); err != nil {
			t.Fatal(err)
		}
		if body["session"] != "cache-break-session" {
			t.Errorf("session = %v", body["session"])
		}
		if list(body["reasons"]) != "systemMessage" {
			t.Errorf("reasons = %v", body["reasons"])
		}
		if body["prefix"] != "invalidated" {
			t.Errorf("prefix = %v", body["prefix"])
		}
		hitRate := normalizedMap(t, body["hitRate"])
		if hitRate["previous"] != 0.9 || hitRate["current"] != 0.2 || hitRate["dropPoints"] != float64(70) {
			t.Errorf("hitRate = %v", hitRate)
		}
		if body["missedTokens"] != float64(80_000) {
			t.Errorf("missedTokens = %v", body["missedTokens"])
		}
		diff := normalizedMap(t, body["diff"])
		systemDiff := normalizedMap(t, diff["systemMessage"])
		added := systemDiff["added"]
		if list(added) == "" || !strings.Contains(list(added), "became something else") {
			t.Errorf("diff.systemMessage.added = %v", added)
		}
	})

	t.Run("keeps the newest reports and prunes the rest", func(t *testing.T) {
		globalDir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", globalDir)
		previousSession := corecache.CurrentSessionID
		corecache.CurrentSessionID = func() string { return "cache-break-session" }
		t.Cleanup(func() { corecache.CurrentSessionID = previousSession })

		for i := 0; i < 3; i++ {
			current := testHeader(func(h *corecache.RequestHeader) { h.Model = "model-" + string(rune('0'+i)) })
			file := corecache.WriteCacheBreakReport(corecache.WriteCacheBreakReportOptions{
				Verdict:  &corecache.CachePrefixVerdict{State: corecache.CachePrefixInvalidated, Reasons: []string{"model"}},
				Previous: testHeader(),
				Current:  current,
				Assessment: corecache.CacheBreakAssessment{
					Report:       true,
					PreviousRate: 1,
					CurrentRate:  0,
					DropPoints:   100,
					MissedTokens: 100_000,
				},
			})
			if file == nil {
				t.Fatal("expected report file")
			}
		}
		dir := filepath.Join(globalDir, "sessions", "cache-break-session", "cache-breaks")
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) > 20 || len(entries) != 3 {
			t.Fatalf("report count = %d, want 3", len(entries))
		}
	})

	t.Run("gives up the path but not the report when nothing can be written", func(t *testing.T) {
		globalDir := t.TempDir()
		blocked := filepath.Join(globalDir, "not-a-directory")
		if err := os.WriteFile(blocked, []byte("occupied"), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Setenv("TNT_GLOBAL_DIR", blocked)
		previousSession := corecache.CurrentSessionID
		corecache.CurrentSessionID = func() string { return "cache-break-session" }
		t.Cleanup(func() { corecache.CurrentSessionID = previousSession })

		file := corecache.WriteCacheBreakReport(corecache.WriteCacheBreakReportOptions{
			Verdict:  &corecache.CachePrefixVerdict{State: corecache.CachePrefixInvalidated, Reasons: []string{"model"}},
			Previous: testHeader(),
			Current:  testHeader(func(h *corecache.RequestHeader) { h.Model = "other" }),
			Assessment: corecache.CacheBreakAssessment{
				Report:       true,
				PreviousRate: 1,
				CurrentRate:  0,
				DropPoints:   100,
				MissedTokens: 100_000,
			},
		})
		if file != nil {
			t.Fatalf("expected nil path, got %v", *file)
		}
	})
}

var _ = intPtr
