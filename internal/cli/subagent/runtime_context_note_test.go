// 文件用途：运行时上下文注记的测试（时钟、时段、上下文窗口测量、在跑任务）。
//
// 来源：extensions/cli/src/subagent/runtimeContextNote.test.ts
package subagent

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/compaction"
	"github.com/linanwanttodo/TNT/internal/packages/config_yaml/schemas"
)

func runtimeNoteModel() *schemas.ModelConfig {
	contextLength := 200_000.0
	return &schemas.ModelConfig{ContextLength: &contextLength, Provider: "openai"}
}

func runtimeNoteLocalDate(hour, minute int) time.Time {
	return time.Date(2026, time.November, 15, hour, minute, 0, 0, time.Local)
}

func resetRuntimeNoteHooks(t *testing.T) {
	previousCacheKey := cache.CurrentHostedPromptCacheKey
	previousSessionIDs := cache.CurrentSessionIDs
	previousLive := LiveSubagentRunsHook
	previousTeams := GetSessionTeamRunsHook
	compaction.ClearMeasuredRequests()
	LiveSubagentRunsHook = nil
	GetSessionTeamRunsHook = nil
	t.Cleanup(func() {
		cache.CurrentHostedPromptCacheKey = previousCacheKey
		cache.CurrentSessionIDs = previousSessionIDs
		LiveSubagentRunsHook = previousLive
		GetSessionTeamRunsHook = previousTeams
		compaction.ClearMeasuredRequests()
	})
}

func TestRuntimeContextNoteAlwaysCarriesClockOnQuietSession(t *testing.T) {
	resetRuntimeNoteHooks(t)

	note := RuntimeContextNote(RuntimeContextNoteInput{
		Now:   runtimeNoteLocalDate(14, 30),
		Model: runtimeNoteModel(),
	})

	if !strings.Contains(note, "Runtime context:") {
		t.Errorf("missing Runtime context prefix: %q", note)
	}
	if !strings.Contains(note, "2026-11-15 14:30") {
		t.Errorf("missing local time: %q", note)
	}
	if !strings.Contains(note, "afternoon") {
		t.Errorf("missing period of day: %q", note)
	}
	if !regexp.MustCompile(`UTC[+-]\d`).MatchString(note) {
		t.Errorf("missing UTC offset: %q", note)
	}
	if strings.Contains(note, "Context window") {
		t.Errorf("unexpected context window segment: %q", note)
	}
	if strings.Contains(note, "Running now") {
		t.Errorf("unexpected running segment: %q", note)
	}
}

func TestRuntimeContextNoteNamesPeriodOfDayAcrossBoundaries(t *testing.T) {
	resetRuntimeNoteHooks(t)

	cases := []struct {
		hour int
		want string
	}{
		{3, "night"},
		{9, "morning"},
		{14, "afternoon"},
		{20, "evening"},
		{23, "night"},
	}
	for _, tc := range cases {
		note := RuntimeContextNote(RuntimeContextNoteInput{Now: runtimeNoteLocalDate(tc.hour, 0)})
		if !strings.Contains(note, tc.want) {
			t.Errorf("hour %d note = %q, want period %q", tc.hour, note, tc.want)
		}
	}
}

func TestRuntimeContextNoteReportsWindowFromProviderMeasurement(t *testing.T) {
	resetRuntimeNoteHooks(t)
	compaction.RecordMeasuredRequest("tnt-t1", compaction.MeasuredRequest{
		PromptTokens:  45_000,
		HistoryLength: 3,
		PrefixKey:     "tnt-t1",
	})
	cache.CurrentSessionIDs = func() (string, string, bool) { return "t1", "", true }

	note := RuntimeContextNote(RuntimeContextNoteInput{
		Now:   runtimeNoteLocalDate(9, 0),
		Model: runtimeNoteModel(),
	})

	want := "Context window: about 45000 of 200000 tokens used (23%), about 155000 remaining"
	if !strings.Contains(note, want) {
		t.Errorf("note = %q, want it to contain %q", note, want)
	}
}

func TestRuntimeContextNoteStaysQuietAboutWindowBeforeMeasurement(t *testing.T) {
	resetRuntimeNoteHooks(t)

	note := RuntimeContextNote(RuntimeContextNoteInput{
		Now:   runtimeNoteLocalDate(9, 0),
		Model: runtimeNoteModel(),
	})

	if strings.Contains(note, "Context window") {
		t.Errorf("note = %q, want no context window segment", note)
	}
}

func TestRuntimeContextNoteListsLiveDispatchesAndRunningTeam(t *testing.T) {
	resetRuntimeNoteHooks(t)
	LiveSubagentRunsHook = func() []LiveRunTypeCount {
		return []LiveRunTypeCount{{Type: "explore", Count: 2}}
	}
	GetSessionTeamRunsHook = func() []SessionTeamRun {
		return []SessionTeamRun{{
			Team:   "docs",
			Mode:   "parallel",
			Status: "running",
			Members: []SessionTeamRunMember{
				{Status: "completed"},
				{Status: "running"},
				{Status: "running"},
			},
		}}
	}

	note := RuntimeContextNote(RuntimeContextNoteInput{Now: runtimeNoteLocalDate(9, 0)})

	if !strings.Contains(note, "2 subagent dispatches running (2 explore)") {
		t.Errorf("note = %q, missing live dispatch segment", note)
	}
	if !strings.Contains(note, `team "docs" run active (2 of 3 members working, mode parallel)`) {
		t.Errorf("note = %q, missing running team segment", note)
	}
}

func TestRuntimeContextNoteSaysNothingAboutTasksWhenNothingRuns(t *testing.T) {
	resetRuntimeNoteHooks(t)

	note := RuntimeContextNote(RuntimeContextNoteInput{Now: runtimeNoteLocalDate(9, 0)})
	if strings.Contains(note, "Running now") {
		t.Errorf("note = %q, want no running segment", note)
	}
}

func TestRuntimeContextNoteIsComposedAtEveryServedPrompt(t *testing.T) {
	// TS 测试读取 ui/hooks/useChat.ts、commands/chat.ts、commands/serve.helpers.ts，
	// 断言三处都调用 runtimeContextNote()。对应的 Go 文件（batch 16/18 的 serve 面）
	// 尚未落盘，无法在 Go 侧做同样的静态检查。
	t.Skip("skip: Go 对应文件 internal/cli/ui/hooks/use_chat.go、internal/cli/commands/chat.go、internal/cli/commands/serve_helpers.go 尚未落盘（后续批次），落盘后恢复该静态检查")
}
