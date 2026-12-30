// 团队运行账本、成员运行、任务协调与简报的 parity 测试。
// 来源：extensions/cli/src/session/teamRuns.test.ts
package session

import (
	"context"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func setupTeamRunsTest(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TNT_TEST", "")
	coresession.SessionStoreSingleton.ClearAll()
	coresession.GetSessionManager().Clear()
	coresession.UpdateSessionHistory([]core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "user", Content: "run the dev team"},
		ContextItems: []core.ContextItemWithID{},
	}})
	coresession.ClearSessionTeamRuns()
	t.Cleanup(func() {
		coresession.ClearSessionTeamRuns()
		coresession.SessionStoreSingleton.ReleaseAll()
		coresession.SessionStoreSingleton.ClearAll()
		coresession.GetSessionManager().Clear()
	})
}

func beginDevRun(mode string, members ...string) core.TeamRunRecord {
	return coresession.BeginTeamRun(coresession.BeginTeamRunOptions{
		Team:    "dev",
		Goal:    "ship the feature",
		Mode:    mode,
		Members: members,
	})
}

func boolPtr(value bool) *bool        { return &value }
func strPtrTeam(value string) *string { return &value }

func firstTeamRun(t *testing.T) core.TeamRunRecord {
	t.Helper()
	runs := coresession.GetSessionTeamRuns()
	if len(runs) == 0 {
		t.Fatalf("no team runs stored")
	}
	return runs[0]
}

func TestTeamRunLedger(t *testing.T) {
	t.Run("creates a bounded run with the chosen mode and members", func(t *testing.T) {
		setupTeamRunsTest(t)
		run := beginDevRun("parallel", "implementer", "tester")
		stored := coresession.GetSessionTeamRuns()
		if len(stored) == 0 {
			t.Fatal("no stored runs")
		}
		first := stored[0]
		if first.RunID != run.RunID || first.Team != "dev" || first.Goal != "ship the feature" || first.Mode != "parallel" || first.Status != "running" {
			t.Fatalf("stored = %+v", first)
		}
		if len(first.Members) != 2 || first.Members[0].Name != "implementer" || first.Members[0].Status != "pending" || first.Members[1].Name != "tester" || first.Members[1].Status != "pending" {
			t.Fatalf("members = %+v", first.Members)
		}
		if got := coresession.GetCurrentTeamRunID(""); got != run.RunID {
			t.Fatalf("GetCurrentTeamRunID = %q, want %q", got, run.RunID)
		}
	})

	t.Run("attributes a member's model, session and outcome, then settles the run", func(t *testing.T) {
		setupTeamRunsTest(t)
		run := beginDevRun("serial", "implementer", "tester")
		coresession.StartTeamMemberRun(run.RunID, "implementer", "cheap-model")
		coresession.FinishTeamMemberRun(run.RunID, "implementer", coresession.FinishTeamMemberRunOutcome{
			Success:           true,
			SubagentSessionID: "child-session",
		})
		coresession.StartTeamMemberRun(run.RunID, "tester", "work-model")
		coresession.FinishTeamMemberRun(run.RunID, "tester", coresession.FinishTeamMemberRunOutcome{
			Success: false,
			Error:   "tests failed",
		})
		coresession.FinishTeamRun(run.RunID, "failed")

		stored := firstTeamRun(t)
		if stored.Status != "failed" {
			t.Fatalf("status = %q", stored.Status)
		}
		m0 := stored.Members[0]
		if m0.Name != "implementer" || m0.Model != "cheap-model" || m0.SubagentSessionID != "child-session" || m0.Status != "completed" || m0.StartedAt == "" || m0.FinishedAt == "" {
			t.Fatalf("member0 = %+v", m0)
		}
		m1 := stored.Members[1]
		if m1.Name != "tester" || m1.Model != "work-model" || m1.Status != "failed" || m1.Error != "tests failed" {
			t.Fatalf("member1 = %+v", m1)
		}
		if got := coresession.GetCurrentTeamRunID(""); got != "" {
			t.Fatalf("GetCurrentTeamRunID = %q, want empty", got)
		}
	})

	t.Run("records the scheduler concurrency the run was planned with", func(t *testing.T) {
		setupTeamRunsTest(t)
		serial := beginDevRun("serial", "implementer", "tester")
		if serial.Concurrency != 1 {
			t.Fatalf("serial concurrency = %d, want 1", serial.Concurrency)
		}
		coresession.FinishTeamRun(serial.RunID, "completed")
		parallel := beginDevRun("parallel", "implementer", "tester")
		if parallel.Concurrency != 2 {
			t.Fatalf("parallel concurrency = %d, want 2", parallel.Concurrency)
		}
		coresession.FinishTeamRun(parallel.RunID, "completed")
		auto := beginDevRun("auto", "implementer", "tester")
		if auto.Concurrency != 0 {
			t.Fatalf("auto concurrency = %d, want 0 (undefined)", auto.Concurrency)
		}
		coresession.FinishTeamRun(auto.RunID, "completed")
	})

	t.Run("keeps a successful member's report and drops it on failure", func(t *testing.T) {
		setupTeamRunsTest(t)
		run := beginDevRun("serial", "implementer", "tester")
		coresession.StartTeamMemberRun(run.RunID, "implementer", "")
		coresession.FinishTeamMemberRun(run.RunID, "implementer", coresession.FinishTeamMemberRunOutcome{
			Success:           true,
			SubagentSessionID: "child-session",
			Report:            strPtrTeam("implemented and tested"),
		})
		coresession.StartTeamMemberRun(run.RunID, "tester", "")
		coresession.FinishTeamMemberRun(run.RunID, "tester", coresession.FinishTeamMemberRunOutcome{
			Success: false,
			Error:   "tests failed",
		})
		stored := firstTeamRun(t)
		if stored.Members[0].Status != "completed" || stored.Members[0].Report != "implemented and tested" {
			t.Fatalf("member0 = %+v", stored.Members[0])
		}
		if stored.Members[1].Status != "failed" || stored.Members[1].Error != "tests failed" || stored.Members[1].Report != "" {
			t.Fatalf("member1 = %+v", stored.Members[1])
		}
	})

	t.Run("survives a reload of the session", func(t *testing.T) {
		setupTeamRunsTest(t)
		sessionID := coresession.GetCurrentSession().SessionID
		run := beginDevRun("auto", "implementer")
		coresession.StartTeamMemberRun(run.RunID, "implementer", "cheap-model")
		coresession.FinishTeamMemberRun(run.RunID, "implementer", coresession.FinishTeamMemberRunOutcome{
			Success:           true,
			SubagentSessionID: "child-session",
		})
		coresession.FinishTeamRun(run.RunID, "completed")
		loaded := coresession.LoadSessionByID(sessionID)
		if loaded == nil || len(loaded.TeamRuns) != 1 {
			t.Fatalf("loaded = %+v", loaded)
		}
		stored := loaded.TeamRuns[0]
		if stored.RunID != run.RunID || stored.Team != "dev" || stored.Goal != "ship the feature" || stored.Mode != "auto" || stored.Status != "completed" {
			t.Fatalf("stored = %+v", stored)
		}
		if len(stored.Members) != 1 || stored.Members[0].Name != "implementer" || stored.Members[0].Model != "cheap-model" || stored.Members[0].SubagentSessionID != "child-session" || stored.Members[0].Status != "completed" {
			t.Fatalf("members = %+v", stored.Members)
		}
	})

	t.Run("settles a run a killed process left running when its session is restored", func(t *testing.T) {
		setupTeamRunsTest(t)
		sessionID := coresession.GetCurrentSession().SessionID
		run := beginDevRun("parallel", "implementer", "tester")
		coresession.StartTeamMemberRun(run.RunID, "implementer", "cheap-model")

		coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
		restored := coresession.LoadSessionByID(sessionID)
		if restored == nil || len(restored.TeamRuns) != 1 {
			t.Fatalf("restored = %+v", restored)
		}
		stored := restored.TeamRuns[0]
		if stored.RunID != run.RunID || stored.Status != "failed" || len(stored.Members) != 2 {
			t.Fatalf("stored = %+v", stored)
		}
		if stored.Members[0].Name != "implementer" || stored.Members[0].Status != "failed" || stored.Members[0].FinishedAt == "" || stored.Members[0].Error == "" {
			t.Fatalf("member0 = %+v", stored.Members[0])
		}
		if stored.Members[1].Name != "tester" || stored.Members[1].Status != "failed" || stored.Members[1].FinishedAt == "" {
			t.Fatalf("member1 = %+v", stored.Members[1])
		}
		if stored.Members[0].Report != "" {
			t.Fatalf("member0 report = %q", stored.Members[0].Report)
		}
	})

	t.Run("keeps only the newest runs", func(t *testing.T) {
		setupTeamRunsTest(t)
		for index := 0; index < coresession.MaxTeamRuns+3; index++ {
			run := coresession.BeginTeamRun(coresession.BeginTeamRunOptions{
				Team: "dev", Goal: fmt.Sprintf("goal %d", index), Mode: "auto", Members: []string{"implementer"},
			})
			coresession.FinishTeamRun(run.RunID, "completed")
		}
		runs := coresession.GetSessionTeamRuns()
		if len(runs) != coresession.MaxTeamRuns {
			t.Fatalf("runs = %d, want %d", len(runs), coresession.MaxTeamRuns)
		}
		if runs[0].Goal != "goal 3" || runs[len(runs)-1].Goal != fmt.Sprintf("goal %d", coresession.MaxTeamRuns+2) {
			t.Fatalf("runs goals = %q .. %q", runs[0].Goal, runs[len(runs)-1].Goal)
		}
	})

	t.Run("marks a cancelled member as cancelled, not failed", func(t *testing.T) {
		setupTeamRunsTest(t)
		run := beginDevRun("serial", "implementer")
		coresession.StartTeamMemberRun(run.RunID, "implementer", "")
		coresession.FinishTeamMemberRun(run.RunID, "implementer", coresession.FinishTeamMemberRunOutcome{
			Success:           false,
			Cancelled:         true,
			SubagentSessionID: "child-session",
			Error:             "Subagent execution was cancelled by the user.",
		})
		stored := firstTeamRun(t)
		if stored.Members[0].Status != "cancelled" || stored.Members[0].SubagentSessionID != "child-session" || stored.Members[0].Name != "implementer" {
			t.Fatalf("member0 = %+v", stored.Members[0])
		}
	})

	t.Run("keeps concurrent team runs in their own async scope", func(t *testing.T) {
		setupTeamRunsTest(t)
		first := coresession.BeginTeamRun(coresession.BeginTeamRunOptions{Team: "dev", Goal: "first", Mode: "auto", Members: []string{"implementer"}})
		second := coresession.BeginTeamRun(coresession.BeginTeamRunOptions{Team: "dev", Goal: "second", Mode: "auto", Members: []string{"tester"}})

		results := make(chan [2]string, 2)
		done := make(chan struct{})
		go func() {
			got := coresession.RunInTeamRunScope(context.Background(), first.RunID, func(context.Context) string {
				time.Sleep(5 * time.Millisecond)
				return coresession.GetCurrentTeamRunID("")
			})
			results <- [2]string{first.RunID, got}
		}()
		go func() {
			got := coresession.RunInTeamRunScope(context.Background(), second.RunID, func(context.Context) string {
				return coresession.GetCurrentTeamRunID("")
			})
			results <- [2]string{second.RunID, got}
		}()
		go func() {
			<-done
		}()
		close(done)
		for i := 0; i < 2; i++ {
			pair := <-results
			if pair[1] != pair[0] {
				t.Fatalf("scoped run %s saw current run %q", pair[0], pair[1])
			}
		}
	})

	t.Run("keeps ledger writes on the owning session after a session switch", func(t *testing.T) {
		setupTeamRunsTest(t)
		ownerSessionID := coresession.GetCurrentSession().SessionID
		run := beginDevRun("parallel", "implementer")
		coresession.RunInTeamRunScope(context.Background(), run.RunID, func(ctx context.Context) struct{} {
			coresession.CreateSession(nil, "", coresession.CreateSessionOptions{})
			coresession.StartTeamMemberRun(run.RunID, "implementer", "cheap-model")
			coresession.AppendTeamBrief(run.RunID, core.TeamBrief{From: "implementer", To: "team", Type: "sync", Content: "Still the original session."})
			return struct{}{}
		})

		loaded := coresession.SessionStoreSingleton.Load(ownerSessionID)
		if loaded == nil || len(loaded.Session.TeamRuns) != 1 {
			t.Fatalf("loaded owner = %+v", loaded)
		}
		owner := loaded.Session
		if owner.TeamRuns[0].Members[0].Status != "running" {
			t.Fatalf("member status = %q", owner.TeamRuns[0].Members[0].Status)
		}
		if len(owner.TeamRuns[0].Briefs) == 0 || owner.TeamRuns[0].Briefs[0].Content != "Still the original session." {
			t.Fatalf("briefs = %+v", owner.TeamRuns[0].Briefs)
		}
		if got := coresession.GetCurrentSession().TeamRuns; len(got) != 0 {
			t.Fatalf("current session gained runs: %+v", got)
		}
	})

	t.Run("persists short team briefs without storing full member transcripts", func(t *testing.T) {
		setupTeamRunsTest(t)
		run := beginDevRun("parallel", "implementer", "tester")
		coresession.AppendTeamBrief(run.RunID, core.TeamBrief{
			From: "implementer", To: "tester", Type: "sync", Content: "API shape is ready; test the new endpoint.",
		})
		briefs := coresession.GetTeamBriefs(run.RunID)
		if len(briefs) != 1 || briefs[0].From != "implementer" || briefs[0].To != "tester" || briefs[0].Type != "sync" || briefs[0].Content != "API shape is ready; test the new endpoint." {
			t.Fatalf("briefs = %+v", briefs)
		}
		loaded := coresession.LoadSessionByID(coresession.GetCurrentSession().SessionID)
		if loaded == nil || len(loaded.TeamRuns) == 0 || len(loaded.TeamRuns[0].Briefs) != 1 {
			t.Fatalf("loaded = %+v", loaded)
		}
	})

	t.Run("coordinates shared tasks with dependencies and exclusive claims", func(t *testing.T) {
		setupTeamRunsTest(t)
		run := beginDevRun("parallel", "implementer", "tester")
		first := coresession.CreateTeamTask(run.RunID, coresession.CreateTeamTaskInput{Subject: "Implement endpoint", Description: "Wire the route and tests."})
		if first == nil {
			t.Fatal("first task = nil")
		}
		second := coresession.CreateTeamTask(run.RunID, coresession.CreateTeamTaskInput{Subject: "Verify endpoint", DependsOn: []string{first.TaskID}})
		if second == nil {
			t.Fatal("second task = nil")
		}

		tasks := coresession.ListTeamTasks(run.RunID, "")
		if len(tasks) != 2 || tasks[0].TaskID != first.TaskID || tasks[0].Blocked || tasks[1].TaskID != second.TaskID || !tasks[1].Blocked {
			t.Fatalf("tasks = %+v", tasks)
		}
		if got := coresession.ClaimTeamTask(run.RunID, second.TaskID, "tester"); got != nil {
			t.Fatalf("claim blocked = %+v", got)
		}
		claimed := coresession.ClaimTeamTask(run.RunID, first.TaskID, "implementer")
		if claimed == nil || claimed.Status != "in_progress" || claimed.Owner != "implementer" {
			t.Fatalf("claim first = %+v", claimed)
		}
		if got := coresession.ClaimTeamTask(run.RunID, first.TaskID, "tester"); got != nil {
			t.Fatalf("claim owned = %+v", got)
		}
		coresession.CompleteTeamTask(run.RunID, first.TaskID, "implementer")
		secondView := coresession.GetTeamTask(run.RunID, second.TaskID)
		if secondView == nil || secondView.Status != "pending" || secondView.Blocked {
			t.Fatalf("second task = %+v", secondView)
		}
		claimedSecond := coresession.ClaimTeamTask(run.RunID, second.TaskID, "tester")
		if claimedSecond == nil || claimedSecond.Status != "in_progress" || claimedSecond.Owner != "tester" {
			t.Fatalf("claim second = %+v", claimedSecond)
		}
		persisted := coresession.LoadSessionByID(coresession.GetCurrentSession().SessionID)
		if persisted == nil || len(persisted.TeamRuns) == 0 || len(persisted.TeamRuns[0].Tasks) != 2 {
			t.Fatalf("persisted = %+v", persisted)
		}
		if persisted.TeamRuns[0].Tasks[0].Status != "completed" || persisted.TeamRuns[0].Tasks[1].Status != "in_progress" || persisted.TeamRuns[0].Tasks[1].Owner != "tester" {
			t.Fatalf("persisted tasks = %+v", persisted.TeamRuns[0].Tasks)
		}
	})

	t.Run("rejects unknown task dependencies and foreign team runs", func(t *testing.T) {
		setupTeamRunsTest(t)
		run := coresession.BeginTeamRun(coresession.BeginTeamRunOptions{Team: "dev", Goal: "ship", Mode: "auto", Members: []string{"implementer"}})
		if got := coresession.CreateTeamTask(run.RunID, coresession.CreateTeamTaskInput{Subject: "Impossible task", DependsOn: []string{"missing-task"}}); got != nil {
			t.Fatalf("task with missing dep = %+v", got)
		}
		if got := coresession.CreateTeamTask("foreign-team", coresession.CreateTeamTaskInput{Subject: "Injected"}); got != nil {
			t.Fatalf("task on foreign run = %+v", got)
		}
	})

	t.Run("does not attribute a run that has already been settled", func(t *testing.T) {
		setupTeamRunsTest(t)
		run := coresession.BeginTeamRun(coresession.BeginTeamRunOptions{Team: "dev", Goal: "ship the feature", Mode: "auto", Members: []string{"implementer"}})
		coresession.FinishTeamRun(run.RunID, "completed")
		coresession.StartTeamMemberRun(run.RunID, "implementer", "late-model")
		if got := firstTeamRun(t).Members[0].Status; got != "pending" {
			t.Fatalf("member status = %q, want pending", got)
		}
	})
}

var (
	_ = reflect.DeepEqual
	_ = boolPtr
)
