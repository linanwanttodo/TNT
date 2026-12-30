// 委派会话持久化、目标生命周期与子会话计费的 parity 测试（真实写盘路径）。
// 来源：extensions/cli/src/session/subagentPersistence.test.ts
package session

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func subagentChildHistory() []core.ChatHistoryItem {
	return []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "user", Content: "map the auth flow"},
		ContextItems: []core.ContextItemWithID{},
	}}
}

func newSubagentEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", root)
	t.Setenv("TNT_TEST", "")
	coresession.SessionStoreSingleton.ClearAll()
	coresession.GetSessionManager().Clear()
	t.Cleanup(func() {
		coresession.SessionStoreSingleton.ReleaseAll()
		coresession.SessionStoreSingleton.ClearAll()
		coresession.GetSessionManager().Clear()
	})
	return root
}

func TestDelegatedSessionPersistence(t *testing.T) {
	t.Run("keeps a delegated run reachable from its parent", func(t *testing.T) {
		newSubagentEnv(t)
		child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
			ParentSessionID: "root-session",
			SubagentType:    "Explore",
			History:         subagentChildHistory(),
		})
		children := coresession.ListSubagentSessions("root-session")
		if len(children) != 1 || children[0].SessionID != child.SessionID || children[0].SubagentType != "Explore" {
			t.Fatalf("children = %+v", children)
		}
	})

	t.Run("persists pending parent messages across a child-session reload", func(t *testing.T) {
		newSubagentEnv(t)
		child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
			ParentSessionID: "root-session",
			SubagentType:    "Explore",
			History:         subagentChildHistory(),
		})
		coresession.UpdateSubagentSession(coresession.UpdateSubagentSessionOptions{
			SessionID:          child.SessionID,
			History:            subagentChildHistory(),
			PendingMessages:    []string{"check the tests", "then report"},
			HasPendingMessages: true,
		})
		reloaded := coresession.LoadSessionByID(child.SessionID)
		if reloaded == nil || !reflect.DeepEqual(reloaded.PendingSubagentMessages, []string{"check the tests", "then report"}) {
			t.Fatalf("reloaded = %+v", reloaded)
		}
	})

	t.Run("shows the root session and hides the delegated one in the root list", func(t *testing.T) {
		newSubagentEnv(t)
		coresession.UpdateSessionHistory(subagentChildHistory())
		rootID := coresession.GetCurrentSession().SessionID
		child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
			ParentSessionID: rootID,
			SubagentType:    "Explore",
			History:         subagentChildHistory(),
		})
		sessions := coresession.ListSessions(100)
		foundRoot := false
		for _, entry := range sessions {
			if entry.SessionID == rootID {
				foundRoot = true
			}
			if entry.SessionID == child.SessionID {
				t.Fatalf("child %q leaked into root list", child.SessionID)
			}
		}
		if !foundRoot {
			t.Fatalf("root %q missing from %+v", rootID, sessions)
		}
	})

	t.Run("resumes the newest root conversation instead of a delegated run", func(t *testing.T) {
		newSubagentEnv(t)
		coresession.UpdateSessionHistory(subagentChildHistory())
		rootID := coresession.GetCurrentSession().SessionID
		child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
			ParentSessionID: rootID,
			SubagentType:    "Explore",
			History:         subagentChildHistory(),
		})
		if child.ParentSessionID != rootID {
			t.Fatalf("child parent = %q, want %q", child.ParentSessionID, rootID)
		}
		resumed := coresession.LoadSession()
		if resumed == nil || resumed.SessionID != rootID {
			t.Fatalf("resumed = %+v", resumed)
		}
	})

	t.Run("does not append the cancellation notice twice when it is not the last item", func(t *testing.T) {
		newSubagentEnv(t)
		child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
			ParentSessionID: "root-notice",
			SubagentType:    "Explore",
			History:         subagentChildHistory(),
		})
		notice := "Subagent execution was cancelled by the user."
		history := append([]core.ChatHistoryItem{}, subagentChildHistory()...)
		history = append(history,
			core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: notice}, ContextItems: []core.ContextItemWithID{}},
			core.ChatHistoryItem{Message: core.ChatMessage{Role: "assistant", Content: "partial work"}, ContextItems: []core.ContextItemWithID{}},
		)
		coresession.UpdateSubagentSession(coresession.UpdateSubagentSessionOptions{
			SessionID: child.SessionID,
			History:   history,
			Notice:    notice,
		})
		reloaded := coresession.LoadSessionByID(child.SessionID)
		if reloaded == nil {
			t.Fatal("reloaded = nil")
		}
		count := 0
		for _, item := range reloaded.History {
			if item.Message.Content == notice {
				count++
			}
		}
		if count != 1 {
			t.Fatalf("notice count = %d, want 1", count)
		}
	})

	t.Run("reports an unknown session id as missing", func(t *testing.T) {
		newSubagentEnv(t)
		if got := coresession.LoadSessionByID(fmt.Sprintf("missing-%d", time.Now().UnixMilli())); got != nil {
			t.Fatalf("LoadSessionByID = %+v, want nil", got)
		}
	})

	t.Run("selects the requested session and makes later saves follow it", func(t *testing.T) {
		newSubagentEnv(t)
		coresession.UpdateSessionHistory(subagentChildHistory())
		first := coresession.GetCurrentSession().SessionID
		coresession.StartNewSession(nil)
		second := coresession.GetCurrentSession().SessionID
		if second == first {
			t.Fatal("new session reused the old id")
		}
		selected := coresession.SelectSession(first)
		if selected == nil || selected.SessionID != first {
			t.Fatalf("SelectSession = %+v", selected)
		}
		if coresession.GetCurrentSession().SessionID != first {
			t.Fatalf("current session = %q, want %q", coresession.GetCurrentSession().SessionID, first)
		}
	})

	t.Run("resumes only conversations from the current directory", func(t *testing.T) {
		root := newSubagentEnv(t)
		coresession.UpdateSessionHistory(subagentChildHistory())
		mine := coresession.GetCurrentSession().SessionID

		foreignID := fmt.Sprintf("foreign-%d", time.Now().UnixMilli())
		sessionDir := filepath.Join(root, "sessions")
		foreignPath := filepath.Join(sessionDir, foreignID+".json")
		foreign := map[string]any{
			"sessionId":          foreignID,
			"title":              "Other project",
			"workspaceDirectory": "/some/other/project",
			"history": []any{map[string]any{
				"message":      map[string]any{"role": "user", "content": "other project work"},
				"contextItems": []any{},
			}},
		}
		encoded, _ := json.Marshal(foreign)
		if err := os.WriteFile(foreignPath, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		future := time.Now().Add(10 * time.Second)
		_ = os.Chtimes(foreignPath, future, future)
		listPath := coresession.GetLegacySessionsListPath()
		var rows []map[string]any
		if raw, err := os.ReadFile(listPath); err == nil {
			_ = json.Unmarshal(raw, &rows)
		}
		rows = append(rows, map[string]any{
			"sessionId":          foreignID,
			"title":              "Other project",
			"workspaceDirectory": "/some/other/project",
			"dateCreated":        time.Now().UnixMilli(),
		})
		rowsRaw, _ := json.Marshal(rows)
		_ = os.WriteFile(listPath, rowsRaw, 0o644)

		resumed := coresession.LoadSession()
		if resumed == nil || resumed.SessionID != mine {
			t.Fatalf("resumed = %+v, want %q", resumed, mine)
		}
	})

	t.Run("resumes a requested session, and the newest root without one", func(t *testing.T) {
		newSubagentEnv(t)
		coresession.UpdateSessionHistory(subagentChildHistory())
		older := coresession.GetCurrentSession().SessionID
		coresession.StartNewSession(nil)
		coresession.UpdateSessionHistory(subagentChildHistory())
		newer := coresession.GetCurrentSession().SessionID

		metaPath := coresession.GetSessionMetaPath(newer)
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			t.Fatal(err)
		}
		var meta map[string]any
		_ = json.Unmarshal(raw, &meta)
		meta["updatedAt"] = time.Now().Add(5 * time.Second).UTC().Format("2006-01-02T15:04:05.000Z")
		updated, _ := json.Marshal(meta)
		_ = os.WriteFile(metaPath, updated, 0o644)

		if got := coresession.ResumeSession(older); got == nil || got.SessionID != older {
			t.Fatalf("ResumeSession(older) = %+v", got)
		}
		if got := coresession.ResumeSession(""); got == nil || got.SessionID != newer {
			t.Fatalf("ResumeSession() = %+v", got)
		}
		if got := coresession.ResumeSession("missing-id"); got != nil {
			t.Fatalf("ResumeSession(missing) = %+v, want nil", got)
		}
	})

	t.Run("goal lifecycle persistence", func(t *testing.T) {
		lifecycle := &core.SessionGoalState{
			Objective:          "Ship the feature",
			Status:             "paused",
			Iteration:          3,
			TimeUsedSeconds:    42,
			ActiveRunStartedAt: nil,
			Verifications: []core.SessionGoalVerification{{
				Iteration: 2, Outcome: "notSatisfied", At: 900, AnchorRowID: nil,
			}},
			Iterations: []core.SessionGoalIteration{{
				Iteration: 3,
				Items:     []core.SessionGoalPlanItem{{ID: "1", Content: "Write tests", Status: "pending"}},
				UpdatedAt: 950,
			}},
			CreatedAt: 100,
			UpdatedAt: 1000,
		}

		t.Run("round-trips the observed lifecycle through the store", func(t *testing.T) {
			newSubagentEnv(t)
			coresession.UpdateSessionHistory(subagentChildHistory())
			sessionID := coresession.GetCurrentSession().SessionID
			coresession.SetSessionGoal("Ship the feature")
			coresession.PersistSessionGoalState(sessionID, lifecycle)
			reloaded := coresession.LoadSessionByID(sessionID)
			if reloaded == nil || reloaded.Goal != "Ship the feature" {
				t.Fatalf("reloaded = %+v", reloaded)
			}
			if reloaded.GoalState == nil || !reflect.DeepEqual(*reloaded.GoalState, *lifecycle) {
				t.Fatalf("goalState = %+v, want %+v", reloaded.GoalState, lifecycle)
			}
		})

		t.Run("clears the stored lifecycle when the goal is cleared", func(t *testing.T) {
			newSubagentEnv(t)
			coresession.UpdateSessionHistory(subagentChildHistory())
			sessionID := coresession.GetCurrentSession().SessionID
			coresession.SetSessionGoal("Ship the feature")
			coresession.PersistSessionGoalState(sessionID, lifecycle)
			coresession.SetSessionGoal("")
			reloaded := coresession.LoadSessionByID(sessionID)
			if reloaded == nil || reloaded.Goal != "" || reloaded.GoalState != nil {
				t.Fatalf("reloaded = %+v", reloaded)
			}
		})

		t.Run("restarts the lifecycle when the goal text changes", func(t *testing.T) {
			newSubagentEnv(t)
			coresession.UpdateSessionHistory(subagentChildHistory())
			sessionID := coresession.GetCurrentSession().SessionID
			coresession.SetSessionGoal("Ship the feature")
			coresession.PersistSessionGoalState(sessionID, lifecycle)
			coresession.SetSessionGoal("Ship something else")
			reloaded := coresession.LoadSessionByID(sessionID)
			if reloaded == nil || reloaded.Goal != "Ship something else" || reloaded.GoalState != nil {
				t.Fatalf("reloaded = %+v", reloaded)
			}
		})
	})

	t.Run("delegated session cost metering", func(t *testing.T) {
		historyWithUsage := func(promptTokens, completionTokens int) []core.ChatHistoryItem {
			return []core.ChatHistoryItem{
				{Message: core.ChatMessage{Role: "user", Content: "do the work"}, ContextItems: []core.ContextItemWithID{}},
				{Message: core.ChatMessage{Role: "assistant", Content: "done", Usage: &core.Usage{PromptTokens: promptTokens, CompletionTokens: completionTokens}}, ContextItems: []core.ContextItemWithID{}},
			}
		}
		makeChild := func(t *testing.T) string {
			child := coresession.SaveSubagentSession(coresession.SaveSubagentSessionOptions{
				ParentSessionID: "root-session",
				SubagentType:    "Explore",
				History:         subagentChildHistory(),
			})
			return child.SessionID
		}

		t.Run("prices the child from the ledger rows recorded under its session id", func(t *testing.T) {
			newSubagentEnv(t)
			childID := makeChild(t)
			coresession.TrackSessionUsage(1.25, core.Usage{PromptTokens: 500000, CompletionTokens: 50000}, "turn", false, &coresession.SessionUsageMeta{AgentType: "Explore", SessionID: childID})
			updated := coresession.UpdateSubagentSession(coresession.UpdateSubagentSessionOptions{
				SessionID: childID,
				History:   historyWithUsage(500000, 50000),
				ModelName: "claude-sonnet-4-6",
			})
			if updated == nil || updated.Usage == nil || math.Abs(updated.Usage.TotalCost-1.25) > 1e-9 || updated.Usage.PromptTokens != 500000 {
				t.Fatalf("updated = %+v", updated)
			}
			reloaded := coresession.LoadSessionByID(childID)
			if reloaded == nil || reloaded.Usage == nil || math.Abs(reloaded.Usage.TotalCost-1.25) > 1e-9 {
				t.Fatalf("reloaded = %+v", reloaded)
			}
		})

		t.Run("estimates from the model when no ledger row recorded the child", func(t *testing.T) {
			newSubagentEnv(t)
			childID := makeChild(t)
			updated := coresession.UpdateSubagentSession(coresession.UpdateSubagentSessionOptions{
				SessionID: childID,
				History:   historyWithUsage(1000000, 100000),
				ModelName: "claude-sonnet-4-6",
			})
			if updated == nil || updated.Usage == nil || math.Abs(updated.Usage.TotalCost-4.5) > 1e-9 {
				t.Fatalf("updated = %+v", updated)
			}
		})

		t.Run("falls back to the coarse rate for a model the table does not cover", func(t *testing.T) {
			newSubagentEnv(t)
			childID := makeChild(t)
			updated := coresession.UpdateSubagentSession(coresession.UpdateSubagentSessionOptions{
				SessionID: childID,
				History:   historyWithUsage(1000000, 1000000),
				ModelName: "some-unpriced-model",
			})
			if updated == nil || updated.Usage == nil || math.Abs(updated.Usage.TotalCost-3) > 1e-9 {
				t.Fatalf("updated = %+v", updated)
			}
		})

		t.Run("estimates only the rounds the ledger rows did not record", func(t *testing.T) {
			newSubagentEnv(t)
			childID := makeChild(t)
			coresession.TrackSessionUsage(2.25, core.Usage{PromptTokens: 500000, CompletionTokens: 50000}, "turn", false, &coresession.SessionUsageMeta{AgentType: "Explore", SessionID: childID})
			updated := coresession.UpdateSubagentSession(coresession.UpdateSubagentSessionOptions{
				SessionID: childID,
				History:   historyWithUsage(1000000, 100000),
				ModelName: "claude-sonnet-4-6",
			})
			want := 2.25 + 1.5 + 0.75
			if updated == nil || updated.Usage == nil || math.Abs(updated.Usage.TotalCost-want) > 1e-9 {
				t.Fatalf("cost = %+v, want %v", updated, want)
			}
		})

		t.Run("leaves cost at zero with neither rows nor a model to price with", func(t *testing.T) {
			newSubagentEnv(t)
			childID := makeChild(t)
			updated := coresession.UpdateSubagentSession(coresession.UpdateSubagentSessionOptions{
				SessionID: childID,
				History:   historyWithUsage(1000, 100),
			})
			if updated == nil || updated.Usage == nil || updated.Usage.TotalCost != 0 || updated.Usage.PromptTokens != 1000 {
				t.Fatalf("updated = %+v", updated)
			}
		})
	})
}
