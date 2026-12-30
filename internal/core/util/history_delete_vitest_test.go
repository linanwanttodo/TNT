// 删除会话时同时删除文件与索引行的 parity 测试。
// 来源：core/util/historyDelete.vitest.ts
package util

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHistoryDeleteRemovesFileAndIndexRowTogether(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	sessionID := fmt.Sprintf("delete-round-trip-%d", os.Getpid())
	otherID := "another-session"
	cwd, _ := os.Getwd()

	writeSession := func(id string) {
		data := map[string]any{"sessionId": id, "title": id, "history": []any{}}
		encoded, _ := json.Marshal(data)
		if err := os.WriteFile(filepath.Join(sessionDir, id+".json"), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeIndex := func(ids []string) {
		rows := make([]map[string]any, 0, len(ids))
		for _, id := range ids {
			rows = append(rows, map[string]any{
				"sessionId":          id,
				"title":              id,
				"workspaceDirectory": cwd,
				"dateCreated":        time.Now().UnixMilli(),
			})
		}
		encoded, _ := json.Marshal(rows)
		if err := os.WriteFile(filepath.Join(sessionDir, "sessions.json"), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_ = os.Remove(filepath.Join(sessionDir, sessionID+".json"))
		_ = os.Remove(filepath.Join(sessionDir, otherID+".json"))
	})

	writeIndex([]string{sessionID, otherID})
	writeSession(sessionID)
	writeSession(otherID)

	if err := h.Delete(sessionID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(sessionDir, sessionID+".json")); err == nil {
		t.Fatal("session file should be removed")
	}
	raw, err := os.ReadFile(filepath.Join(sessionDir, "sessions.json"))
	if err != nil {
		t.Fatal(err)
	}
	var rows []map[string]any
	if err := json.Unmarshal(raw, &rows); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0]["sessionId"] != otherID {
		t.Fatalf("remaining rows = %v", rows)
	}
	listed := h.List(ListHistoryOptions{})
	if len(listed) != 1 || listed[0].SessionID != otherID {
		t.Fatalf("listed = %+v", listed)
	}
}

func TestHistoryDeleteRefusesMissingFileAndLeavesIndexAlone(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	sessionID := fmt.Sprintf("delete-round-trip-%d", os.Getpid())
	otherID := "another-session"
	cwd, _ := os.Getwd()
	rows := []map[string]any{
		{"sessionId": sessionID, "title": sessionID, "workspaceDirectory": cwd},
		{"sessionId": otherID, "title": otherID, "workspaceDirectory": cwd},
	}
	encoded, _ := json.Marshal(rows)
	indexPath := filepath.Join(sessionDir, "sessions.json")
	if err := os.WriteFile(indexPath, encoded, 0o644); err != nil {
		t.Fatal(err)
	}

	err := h.Delete(sessionID)
	if err == nil || !strings.Contains(strings.ToLower(err.Error()), "does not exist") {
		t.Fatalf("Delete error = %v", err)
	}
	raw, _ := os.ReadFile(indexPath)
	var remaining []map[string]any
	if err := json.Unmarshal(raw, &remaining); err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 2 {
		t.Fatalf("index rows changed: %v", remaining)
	}
}
