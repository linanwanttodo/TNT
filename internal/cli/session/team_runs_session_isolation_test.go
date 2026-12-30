// 会话隔离的团队运行账本的 parity 测试。
// 来源：extensions/cli/src/session/teamRuns.sessionIsolation.test.ts
package session

import (
	"testing"

	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func TestTeamRunSessionIsolation(t *testing.T) {
	const sessionA = "team-session-a"
	const sessionB = "team-session-b"
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("TNT_TEST", "")
	coresession.SessionStoreSingleton.ClearAll()
	coresession.GetSessionManager().Clear()
	t.Cleanup(func() {
		if runID := coresession.GetCurrentTeamRunID(sessionA); runID != "" {
			coresession.FinishTeamRun(runID, "failed")
		}
		coresession.ForgetSessionTeamState(sessionA)
		coresession.SessionStoreSingleton.ReleaseAll()
		coresession.SessionStoreSingleton.ClearAll()
		coresession.GetSessionManager().Clear()
	})

	coresession.CreateSession(nil, sessionA, coresession.CreateSessionOptions{})
	run := coresession.BeginTeamRun(coresession.BeginTeamRunOptions{
		Team:    "dev",
		Goal:    "ship the feature",
		Mode:    "parallel",
		Members: []string{"implementer"},
	})
	coresession.CreateTeamTask(run.RunID, coresession.CreateTeamTaskInput{Subject: "write the parser"})

	if got := coresession.GetCurrentTeamRunID(""); got != run.RunID {
		t.Fatalf("GetCurrentTeamRunID = %q, want %q", got, run.RunID)
	}
	if got := coresession.ListTeamTasks(run.RunID, ""); len(got) != 1 {
		t.Fatalf("tasks = %+v, want 1", got)
	}
	if got := coresession.ListTeamTasks(run.RunID, sessionB); len(got) != 0 {
		t.Fatalf("tasks for B = %+v, want empty", got)
	}

	coresession.CreateSession(nil, sessionB, coresession.CreateSessionOptions{})

	if got := coresession.GetCurrentTeamRunID(""); got != "" {
		t.Fatalf("GetCurrentTeamRunID = %q, want empty", got)
	}
	if got := coresession.ListTeamTasks(run.RunID, ""); len(got) != 0 {
		t.Fatalf("tasks = %+v, want empty", got)
	}
	if got := coresession.GetCurrentTeamRunID(sessionA); got != run.RunID {
		t.Fatalf("GetCurrentTeamRunID(A) = %q, want %q", got, run.RunID)
	}
}
