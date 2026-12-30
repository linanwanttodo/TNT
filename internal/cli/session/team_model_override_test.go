// 会话级团队模型覆盖持久化的 parity 测试。
// 来源：extensions/cli/src/session/teamModelOverride.test.ts
package session

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func TestTeamModelAssignmentsOnTheSession(t *testing.T) {
	history := []core.ChatHistoryItem{{
		Message:      core.ChatMessage{Role: "user", Content: "assign the implementer"},
		ContextItems: []core.ContextItemWithID{},
	}}
	newEnv := func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		t.Setenv("TNT_TEST", "")
		coresession.SessionStoreSingleton.ClearAll()
		coresession.GetSessionManager().Clear()
		t.Cleanup(func() {
			coresession.ClearSessionTeamModelOverride("")
			coresession.SetSessionActiveTeam("")
			coresession.SessionStoreSingleton.ReleaseAll()
			coresession.SessionStoreSingleton.ClearAll()
			coresession.GetSessionManager().Clear()
		})
	}

	t.Run("survives a reload of the session", func(t *testing.T) {
		newEnv(t)
		coresession.UpdateSessionHistory(history)
		sessionID := coresession.GetCurrentSession().SessionID
		coresession.SetSessionActiveTeam("dev")
		coresession.SetSessionTeamModelOverride("implementer", "cheap-model")

		loaded := coresession.LoadSessionByID(sessionID)
		if loaded == nil || loaded.ActiveTeam != "dev" {
			t.Fatalf("loaded = %+v", loaded)
		}
		if !reflect.DeepEqual(loaded.TeamModelOverrides, map[string]string{"implementer": "cheap-model"}) {
			t.Fatalf("overrides = %+v", loaded.TeamModelOverrides)
		}
	})

	t.Run("persists a clear as an empty map", func(t *testing.T) {
		newEnv(t)
		coresession.UpdateSessionHistory(history)
		sessionID := coresession.GetCurrentSession().SessionID
		coresession.SetSessionTeamModelOverride("implementer", "cheap-model")
		coresession.ClearSessionTeamModelOverride("")

		loaded := coresession.LoadSessionByID(sessionID)
		if loaded == nil || loaded.TeamModelOverrides == nil || len(loaded.TeamModelOverrides) != 0 {
			t.Fatalf("overrides = %+v", loaded)
		}
	})

	t.Run("stores names as given: validation belongs to the tool", func(t *testing.T) {
		newEnv(t)
		coresession.UpdateSessionHistory(history)
		coresession.SetSessionTeamModelOverride("  unknown-member ", " not-a-model ")
		if got := coresession.GetCurrentSession().TeamModelOverrides; !reflect.DeepEqual(got, map[string]string{"unknown-member": "not-a-model"}) {
			t.Fatalf("overrides = %+v", got)
		}
	})
}
