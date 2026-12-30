// 会话完整生命周期与工作区过滤/分页的 parity 测试。
// 来源：core/util/historyStore.vitest.ts
package util

import (
	"fmt"
	"path/filepath"
	"strconv"
	"testing"
)

func storeSession(id, title, workspace string) map[string]any {
	return map[string]any{
		"sessionId":          id,
		"title":              title,
		"workspaceDirectory": workspace,
		"history":            []any{},
	}
}

func TestHistoryStoreNoSessionsCreated(t *testing.T) {
	h, _, sessionDir := setupHistoryDir(t)
	testSessionID := "invalid"

	if got := h.List(ListHistoryOptions{}); len(got) != 0 {
		t.Fatalf("List = %+v, want empty", got)
	}
	err := h.Delete(testSessionID)
	wantErr := fmt.Sprintf("Session file %s does not exist", filepath.Join(sessionDir, testSessionID+".json"))
	if err == nil || err.Error() != wantErr {
		t.Fatalf("Delete error = %v, want %q", err, wantErr)
	}
	loaded, err := h.Load(testSessionID)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Title != NewSessionTitle || loaded.WorkspaceDirectory != "" || loaded.SessionID != testSessionID || len(loaded.History) != 0 {
		t.Fatalf("default session = %+v", loaded)
	}
}

func TestHistoryStoreFullLifecycle(t *testing.T) {
	h, _, _ := setupHistoryDir(t)
	id := "lifecycle-session"
	session := storeSession(id, "lifecycle title", "workspaceDir")

	if err := h.SaveFields(session); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range h.List(ListHistoryOptions{}) {
		if entry.SessionID == id {
			found = true
		}
	}
	if !found {
		t.Fatal("saved session not listed")
	}

	loaded, err := h.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.SessionID != id || loaded.Title != "lifecycle title" || loaded.WorkspaceDirectory != "workspaceDir" || len(loaded.History) != 0 {
		t.Fatalf("loaded = %+v", loaded)
	}

	modified := storeSession(id, "Edited: lifecycle title", "workspaceDir")
	if err := h.SaveFields(modified); err != nil {
		t.Fatal(err)
	}
	reloaded, err := h.Load(id)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.Title != "Edited: lifecycle title" {
		t.Fatalf("title = %q", reloaded.Title)
	}

	if err := h.Delete(id); err != nil {
		t.Fatal(err)
	}
	for _, entry := range h.List(ListHistoryOptions{}) {
		if entry.SessionID == id {
			t.Fatal("deleted session still listed")
		}
	}
}

func TestHistoryStoreWorkspaceFiltering(t *testing.T) {
	h, _, _ := setupHistoryDir(t)
	h.ClearAll()
	for _, s := range []map[string]any{
		storeSession("ws-a-1", "Project A session 1", "/home/user/project-a"),
		storeSession("ws-b-1", "Project B session 1", "/home/user/project-b"),
		storeSession("ws-a-2", "Project A session 2", "/home/user/project-a"),
		storeSession("ws-none", "No workspace", ""),
	} {
		if err := h.SaveFields(s); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { h.ClearAll() })

	projectA := h.List(ListHistoryOptions{WorkspaceDirectory: "/home/user/project-a"})
	if len(projectA) != 2 {
		t.Fatalf("project-a sessions = %d, want 2", len(projectA))
	}
	for _, s := range projectA {
		if s.WorkspaceDirectory != "/home/user/project-a" {
			t.Fatalf("wrong workspace %q", s.WorkspaceDirectory)
		}
	}
	if all := h.List(ListHistoryOptions{}); len(all) != 4 {
		t.Fatalf("all sessions = %d, want 4", len(all))
	}
	if upper := h.List(ListHistoryOptions{WorkspaceDirectory: "/HOME/USER/PROJECT-A"}); len(upper) != 2 {
		t.Fatalf("case-insensitive filter = %d, want 2", len(upper))
	}
	if none := h.List(ListHistoryOptions{WorkspaceDirectory: "/home/user/nonexistent"}); len(none) != 0 {
		t.Fatalf("non-matching filter = %d, want 0", len(none))
	}
	if limited := h.List(ListHistoryOptions{WorkspaceDirectory: "/home/user/project-a", Limit: 1}); len(limited) != 1 {
		t.Fatalf("limited filter = %d, want 1", len(limited))
	}
	paged := h.List(ListHistoryOptions{WorkspaceDirectory: "/home/user/project-a", Limit: 1, Offset: 1})
	if len(paged) != 1 || paged[0].SessionID != "ws-a-1" {
		t.Fatalf("paged = %+v, want ws-a-1", paged)
	}
}

func TestHistoryStoreManySessions(t *testing.T) {
	h, _, _ := setupHistoryDir(t)
	for i := 0; i < 100; i++ {
		id := strconv.Itoa(i)
		if err := h.SaveFields(storeSession(id, id, "workspaceDir")); err != nil {
			t.Fatal(err)
		}
	}
	all := h.List(ListHistoryOptions{})
	if len(all) != 100 {
		t.Fatalf("len = %d, want 100", len(all))
	}

	assertContains := func(sessions []string, want []string) {
		t.Helper()
		set := map[string]bool{}
		for _, s := range sessions {
			set[s] = true
		}
		for _, id := range want {
			if !set[id] {
				t.Errorf("missing session %s", id)
			}
		}
	}

	var ids []string
	for _, entry := range h.List(ListHistoryOptions{Limit: 10, Offset: 10}) {
		ids = append(ids, entry.SessionID)
	}
	if len(ids) != 10 {
		t.Fatalf("offset list len = %d, want 10", len(ids))
	}
	var want []string
	for i := 0; i < 10; i++ {
		want = append(want, strconv.Itoa(99-10-i))
	}
	assertContains(ids, want)

	ids = nil
	for _, entry := range h.List(ListHistoryOptions{Limit: 25}) {
		ids = append(ids, entry.SessionID)
	}
	want = nil
	for i := 0; i < 25; i++ {
		want = append(want, strconv.Itoa(99-i))
	}
	assertContains(ids, want)

	// 与 TS 一致：只给 offset、不给 limit 时不分页，offset 被忽略。
	offsetList := h.List(ListHistoryOptions{Offset: 75})
	ids = nil
	for _, entry := range offsetList {
		ids = append(ids, entry.SessionID)
	}
	if len(ids) != 100 {
		t.Fatalf("offset-only list len = %d, want 100", len(ids))
	}
	want = nil
	for i := 75; i <= 99; i++ {
		want = append(want, strconv.Itoa(i))
	}
	assertContains(ids, want)

	for _, entry := range h.List(ListHistoryOptions{}) {
		if err := h.Delete(entry.SessionID); err != nil {
			t.Fatal(err)
		}
	}
	if remaining := h.List(ListHistoryOptions{}); len(remaining) != 0 {
		t.Fatalf("remaining sessions = %d, want 0", len(remaining))
	}
}
