// 遗忘单个会话团队状态（运行指针、归属、笔记、工作流图）的 parity 测试。
// 来源：extensions/cli/src/session/teamRuns.forget.test.ts
package session

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/advisor"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func TestForgettingOneSessionsTeamState(t *testing.T) {
	const sessionA = "forget-session-a"
	const sessionB = "forget-session-b"
	graph := coresession.ToolCallCreateWorkflowCausalityGraph{
		Steps:        []coresession.WorkflowStep{},
		Lanes:        []coresession.WorkflowLane{},
		Participants: []coresession.WorkflowParticipant{},
		Handoffs:     []coresession.WorkflowHandoff{},
	}
	newEnv := func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		t.Setenv("TNT_TEST", "")
		coresession.SessionStoreSingleton.ClearAll()
		coresession.GetSessionManager().Clear()
	}
	beginRunIn := func(sessionID string) core.TeamRunRecord {
		coresession.CreateSession(nil, sessionID, coresession.CreateSessionOptions{})
		return coresession.BeginTeamRun(coresession.BeginTeamRunOptions{
			Team:    "dev",
			Goal:    "ship the feature",
			Mode:    "parallel",
			Members: []string{"implementer"},
		})
	}
	cleanup := func() {
		for _, sessionID := range []string{sessionA, sessionB} {
			if runID := coresession.GetCurrentTeamRunID(sessionID); runID != "" {
				coresession.FinishTeamRun(runID, "failed")
			}
			coresession.ForgetSessionTeamState(sessionID)
		}
	}

	t.Run("drops the deleted session's runs and leaves the other untouched", func(t *testing.T) {
		newEnv(t)
		t.Cleanup(cleanup)
		runA := beginRunIn(sessionA)
		runB := beginRunIn(sessionB)
		advisor.RememberDeliveredNotes(sessionA, []advisor.AdvisorNote{{Severity: "concern", Note: "a note for the deleted session"}})
		advisor.RememberDeliveredNotes(sessionB, []advisor.AdvisorNote{{Severity: "concern", Note: "a note for the live session"}})

		coresession.ForgetSessionTeamState(sessionA)

		if got := coresession.GetCurrentTeamRunID(sessionA); got != "" {
			t.Fatalf("current run for A = %q, want empty", got)
		}
		if got := coresession.GetCurrentTeamRunID(sessionB); got != runB.RunID {
			t.Fatalf("current run for B = %q, want %q", got, runB.RunID)
		}
		if got := coresession.GetTeamRunSessionID(runB.RunID); got != sessionB {
			t.Fatalf("run B session = %q", got)
		}
		if got := coresession.GetTeamRunSessionID(runA.RunID); got != "" {
			t.Fatalf("run A session = %q, want empty", got)
		}
		if got := advisor.DeliveredNotes(sessionA); len(got) != 0 {
			t.Fatalf("notes A = %+v", got)
		}
		if got := advisor.DeliveredNotes(sessionB); len(got) != 1 {
			t.Fatalf("notes B = %+v", got)
		}
	})

	t.Run("forgets the deleted session's remembered workflow graphs only", func(t *testing.T) {
		newEnv(t)
		t.Cleanup(cleanup)
		runA := beginRunIn(sessionA)
		runB := beginRunIn(sessionB)
		coresession.RememberTeamWorkflowGraph(runA.RunID, graph)
		coresession.RememberTeamWorkflowGraph(runB.RunID, graph)

		coresession.ForgetSessionTeamState(sessionA)

		if got := coresession.TeamWorkflowGraphFor(runA.RunID); got != nil {
			t.Fatalf("graph A = %+v, want nil", got)
		}
		got := coresession.TeamWorkflowGraphFor(runB.RunID)
		if got == nil || !reflect.DeepEqual(*got, graph) {
			t.Fatalf("graph B = %+v, want %+v", got, graph)
		}
	})

	t.Run("clears the closed session when a new one takes its place", func(t *testing.T) {
		newEnv(t)
		t.Cleanup(cleanup)
		runA := beginRunIn(sessionA)
		coresession.RememberTeamWorkflowGraph(runA.RunID, graph)

		coresession.StartNewSession(nil)

		if got := coresession.GetCurrentTeamRunID(sessionA); got != "" {
			t.Fatalf("current run for A = %q, want empty", got)
		}
		if got := coresession.TeamWorkflowGraphFor(runA.RunID); got != nil {
			t.Fatalf("graph A = %+v, want nil", got)
		}
	})
}
