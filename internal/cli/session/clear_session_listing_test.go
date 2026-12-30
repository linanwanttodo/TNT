// 已清空会话离开列表：清空后索引行被移除，文件不存在的幽灵行不列出。
//
// 来源：extensions/cli/src/session/clearSessionListing.test.ts
package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	coresession "github.com/linanwanttodo/TNT/internal/core/session"
)

func TestClearedSessionLeavesListing(t *testing.T) {
	setup := func(t *testing.T) (string, string) {
		t.Helper()
		temp := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", temp)
		sessionDir := filepath.Join(temp, "sessions")
		if err := os.MkdirAll(sessionDir, 0o755); err != nil {
			t.Fatal(err)
		}
		coresession.ClearSession()
		t.Cleanup(func() { coresession.ClearSession() })
		return sessionDir, filepath.Join(sessionDir, "sessions.json")
	}

	t.Run("drops the index row when the session is cleared", func(t *testing.T) {
		sessionDir, listPath := setup(t)
		sessionID := coresession.GetCurrentSession().SessionID
		cwd, _ := os.Getwd()
		sessionPayload, _ := json.Marshal(map[string]any{
			"sessionId": sessionID, "title": "a conversation", "workspaceDirectory": cwd,
			"history": []any{},
		})
		if err := os.WriteFile(filepath.Join(sessionDir, sessionID+".json"), sessionPayload, 0o644); err != nil {
			t.Fatal(err)
		}
		indexPayload, _ := json.Marshal([]map[string]any{{
			"sessionId": sessionID, "title": "a conversation", "workspaceDirectory": cwd, "dateCreated": 1,
		}})
		if err := os.WriteFile(listPath, indexPayload, 0o644); err != nil {
			t.Fatal(err)
		}

		coresession.ClearSession()

		if _, err := os.Stat(filepath.Join(sessionDir, sessionID+".json")); !os.IsNotExist(err) {
			t.Fatal("session file should be removed")
		}
		var rows []any
		data, err := os.ReadFile(listPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &rows); err != nil {
			t.Fatalf("index json: %v (%s)", err, string(data))
		}
		if len(rows) != 0 {
			t.Fatalf("index rows = %v", rows)
		}
	})

	t.Run("skips a row whose file is gone instead of listing it", func(t *testing.T) {
		sessionDir, listPath := setup(t)
		cwd, _ := os.Getwd()
		indexPayload, _ := json.Marshal([]map[string]any{{
			"sessionId": "phantom-session", "title": "no file behind this", "workspaceDirectory": cwd, "dateCreated": 1,
		}})
		if err := os.WriteFile(listPath, indexPayload, 0o644); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(filepath.Join(sessionDir, "phantom-session.json"))

		listed := coresession.ListSessions(100)
		for _, session := range listed {
			if session.SessionID == "phantom-session" {
				t.Fatalf("phantom session should not be listed: %+v", session)
			}
		}
	})
}
