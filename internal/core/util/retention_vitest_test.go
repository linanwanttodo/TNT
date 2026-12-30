// 保留策略测试：纯规划函数与磁盘行为（会话移入回收站、索引裁剪、锁、钩子、sidecar、自动清理节流）。
// 来源：core/util/retention.vitest.ts
package util

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

const retentionTestDay int64 = 24 * 60 * 60 * 1000

func retentionTestOnWindows() bool { return runtime.GOOS == "windows" }

var retentionTestNow = time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC).UnixMilli()

func retentionTestPolicy(overrides func(*RetentionPolicy)) RetentionPolicy {
	policy := DefaultRetentionPolicy
	if overrides != nil {
		overrides(&policy)
	}
	return policy
}

func retentionTestSession(overrides func(*SessionEntry)) SessionEntry {
	entry := SessionEntry{
		ID:          "s1",
		Kind:        SessionKindCLIDir,
		SizeBytes:   100,
		MtimeMs:     retentionTestNow - 10*retentionTestDay,
		UpdatedAtMs: retentionTestNow - 10*retentionTestDay,
		Leased:      false,
		Symlinked:   false,
	}
	if overrides != nil {
		overrides(&entry)
	}
	if entry.Path == "" {
		entry.Path = "/root/sessions/" + entry.ID
	}
	return entry
}

func retentionTestTrash(overrides func(*TrashEntry)) TrashEntry {
	entry := TrashEntry{
		Path:        "/root/trash/x",
		SizeBytes:   100,
		TrashedAtMs: retentionTestNow - 10*retentionTestDay,
		MtimeMs:     retentionTestNow - 10*retentionTestDay,
		Symlinked:   false,
	}
	if overrides != nil {
		overrides(&entry)
	}
	return entry
}

func sortedStrings(values []string) []string {
	copied := append([]string(nil), values...)
	sort.Strings(copied)
	return copied
}

func TestResolveRetention(t *testing.T) {
	t.Run("defaults to enabled with the documented limits", func(t *testing.T) {
		resolved := ResolveRetention(map[string]string{}, nil)
		if !resolved.Enabled || resolved.Source != "default" {
			t.Errorf("resolved = %#v", resolved)
		}
		if resolved.Policy.SessionMaxAgeMs != 90*retentionTestDay ||
			resolved.Policy.SessionMaxTotalBytes != 2*retentionGiB ||
			resolved.Policy.SessionOversizeBytes != 50*retentionMiB ||
			resolved.Policy.TrashMaxAgeMs != 30*retentionTestDay ||
			resolved.Policy.TrashMaxTotalBytes != retentionGiB {
			t.Errorf("policy = %#v", resolved.Policy)
		}
	})

	t.Run("TNT_RETENTION env wins over settings", func(t *testing.T) {
		if ResolveRetention(map[string]string{"TNT_RETENTION": "off"}, true).Enabled {
			t.Error("off should disable")
		}
		if source := ResolveRetention(map[string]string{"TNT_RETENTION": "off"}, true).Source; source != "env" {
			t.Errorf("source = %q", source)
		}
		if !ResolveRetention(map[string]string{"TNT_RETENTION": "on"}, false).Enabled {
			t.Error("on should enable")
		}
		if ResolveRetention(map[string]string{}, false).Enabled {
			t.Error("false settings should disable")
		}
		if source := ResolveRetention(map[string]string{}, map[string]any{"enabled": false}).Source; source != "settings" {
			t.Errorf("source = %q", source)
		}
	})

	t.Run("settings tune the limits and malformed values are ignored", func(t *testing.T) {
		resolved := ResolveRetention(map[string]string{}, map[string]any{
			"sessionMaxAgeDays":    30.0,
			"sessionMaxTotalBytes": 123.0,
			"trashMaxAgeDays":      -1.0,
			"trashMaxTotalBytes":   math.NaN(),
		})
		if resolved.Policy.SessionMaxAgeMs != 30*retentionTestDay ||
			resolved.Policy.SessionMaxTotalBytes != 123 ||
			resolved.Policy.TrashMaxAgeMs != 30*retentionTestDay ||
			resolved.Policy.TrashMaxTotalBytes != retentionGiB {
			t.Errorf("policy = %#v", resolved.Policy)
		}
	})
}

func TestPlanSessionRetention(t *testing.T) {
	ids := func(items []PlannedSessionRemoval) []string {
		result := make([]string, len(items))
		for i, item := range items {
			result[i] = item.Entry.ID
		}
		return result
	}

	t.Run("removes sessions idle past 90 days and keeps younger ones", func(t *testing.T) {
		old := retentionTestSession(func(e *SessionEntry) { e.ID = "old"; e.UpdatedAtMs = retentionTestNow - 91*retentionTestDay })
		boundary := retentionTestSession(func(e *SessionEntry) {
			e.ID = "boundary"
			e.UpdatedAtMs = retentionTestNow - 90*retentionTestDay
			e.MtimeMs = retentionTestNow - 90*retentionTestDay
		})
		young := retentionTestSession(func(e *SessionEntry) { e.ID = "young"; e.UpdatedAtMs = retentionTestNow - retentionTestDay })
		plan := PlanSessionRetention([]SessionEntry{old, boundary, young}, retentionTestPolicy(nil), retentionTestNow, nil)
		if got := ids(plan.Remove); len(got) != 1 || got[0] != "old" {
			t.Errorf("removed = %v", got)
		}
		if len(plan.Remove) > 0 && plan.Remove[0].Reason != SessionRemovalAge {
			t.Errorf("reason = %q", plan.Remove[0].Reason)
		}
		kept := make([]string, len(plan.Keep))
		for i, entry := range plan.Keep {
			kept[i] = entry.ID
		}
		if got := sortedStrings(kept); len(got) != 2 || got[0] != "boundary" || got[1] != "young" {
			t.Errorf("kept = %v", got)
		}
	})

	t.Run("over the 2 GiB total, removes oldest first until it fits", func(t *testing.T) {
		gib := int64(retentionGiB)
		entries := []SessionEntry{
			retentionTestSession(func(e *SessionEntry) {
				e.ID = "a"
				e.SizeBytes = gib
				e.UpdatedAtMs = retentionTestNow - 3*retentionTestDay
			}),
			retentionTestSession(func(e *SessionEntry) {
				e.ID = "b"
				e.SizeBytes = gib
				e.UpdatedAtMs = retentionTestNow - 2*retentionTestDay
			}),
			retentionTestSession(func(e *SessionEntry) {
				e.ID = "c"
				e.SizeBytes = gib
				e.UpdatedAtMs = retentionTestNow - retentionTestDay
			}),
		}
		plan := PlanSessionRetention(entries, retentionTestPolicy(nil), retentionTestNow, nil)
		if got := ids(plan.Remove); len(got) != 1 || got[0] != "a" {
			t.Errorf("removed = %v", got)
		}
		if plan.Remove[0].Reason != SessionRemovalSize {
			t.Errorf("reason = %q", plan.Remove[0].Reason)
		}
		if plan.KeptBytes != 2*gib {
			t.Errorf("keptBytes = %d", plan.KeptBytes)
		}
	})

	t.Run("never removes leased, recently modified, protected, or symlinked sessions", func(t *testing.T) {
		ancient := retentionTestNow - 365*retentionTestDay
		entries := []SessionEntry{
			retentionTestSession(func(e *SessionEntry) { e.ID = "leased"; e.UpdatedAtMs = ancient; e.Leased = true }),
			retentionTestSession(func(e *SessionEntry) {
				e.ID = "recent"
				e.UpdatedAtMs = ancient
				e.MtimeMs = retentionTestNow - 30*60*1000
			}),
			retentionTestSession(func(e *SessionEntry) { e.ID = "current"; e.UpdatedAtMs = ancient }),
			retentionTestSession(func(e *SessionEntry) { e.ID = "linked"; e.UpdatedAtMs = ancient; e.Symlinked = true }),
			retentionTestSession(func(e *SessionEntry) { e.ID = "plain"; e.UpdatedAtMs = ancient }),
		}
		plan := PlanSessionRetention(entries, retentionTestPolicy(nil), retentionTestNow, map[string]struct{}{"current": {}})
		if got := ids(plan.Remove); len(got) != 1 || got[0] != "plain" {
			t.Errorf("removed = %v", got)
		}
	})

	t.Run("size pressure cannot take an active session either", func(t *testing.T) {
		entries := []SessionEntry{
			retentionTestSession(func(e *SessionEntry) {
				e.ID = "active-huge"
				e.SizeBytes = 3 * retentionGiB
				e.UpdatedAtMs = retentionTestNow - 365*retentionTestDay
				e.Leased = true
			}),
			retentionTestSession(func(e *SessionEntry) {
				e.ID = "small"
				e.SizeBytes = 10
				e.UpdatedAtMs = retentionTestNow - retentionTestDay
			}),
		}
		plan := PlanSessionRetention(entries, retentionTestPolicy(nil), retentionTestNow, nil)
		if got := ids(plan.Remove); len(got) != 1 || got[0] != "small" {
			t.Errorf("removed = %v", got)
		}
		if plan.KeptBytes <= retentionTestPolicy(nil).SessionMaxTotalBytes {
			t.Error("keptBytes should stay above cap while active session is open")
		}
	})

	t.Run("children follow a removed parent, unless the child is active", func(t *testing.T) {
		parent := retentionTestSession(func(e *SessionEntry) { e.ID = "p"; e.UpdatedAtMs = retentionTestNow - 100*retentionTestDay })
		child := retentionTestSession(func(e *SessionEntry) {
			e.ID = "p:abc"
			e.ParentSessionID = "p"
			e.UpdatedAtMs = retentionTestNow - 100*retentionTestDay
		})
		activeChild := retentionTestSession(func(e *SessionEntry) {
			e.ID = "p:def"
			e.ParentSessionID = "p"
			e.UpdatedAtMs = retentionTestNow - 100*retentionTestDay
			e.MtimeMs = retentionTestNow - 60*1000
		})
		plan := PlanSessionRetention([]SessionEntry{parent, child, activeChild}, retentionTestPolicy(nil), retentionTestNow, nil)
		reasons := map[string]SessionRemovalReason{}
		for _, item := range plan.Remove {
			reasons[item.Entry.ID] = item.Reason
		}
		if reasons["p"] != SessionRemovalAge || reasons["p:abc"] != SessionRemovalParent {
			t.Errorf("reasons = %#v", reasons)
		}
		if len(plan.Keep) != 1 || plan.Keep[0].ID != "p:def" {
			t.Errorf("keep = %#v", plan.Keep)
		}
	})

	t.Run("a child of a kept parent expires on its own age", func(t *testing.T) {
		parent := retentionTestSession(func(e *SessionEntry) { e.ID = "p"; e.UpdatedAtMs = retentionTestNow - retentionTestDay })
		child := retentionTestSession(func(e *SessionEntry) {
			e.ID = "p:abc"
			e.ParentSessionID = "p"
			e.UpdatedAtMs = retentionTestNow - 100*retentionTestDay
		})
		plan := PlanSessionRetention([]SessionEntry{parent, child}, retentionTestPolicy(nil), retentionTestNow, nil)
		if got := ids(plan.Remove); len(got) != 1 || got[0] != "p:abc" || plan.Remove[0].Reason != SessionRemovalAge {
			t.Errorf("removed = %#v", plan.Remove)
		}
	})

	t.Run("same id at two paths is planned per path, neither vanishing", func(t *testing.T) {
		dir := retentionTestSession(func(e *SessionEntry) {
			e.ID = "dup"
			e.Path = "/root/sessions/dup"
			e.SizeBytes = 300
			e.UpdatedAtMs = retentionTestNow - 100*retentionTestDay
		})
		legacy := retentionTestSession(func(e *SessionEntry) {
			e.ID = "dup"
			e.Kind = SessionKindVSCodeFile
			e.Path = "/root/sessions/dup.json.legacy"
			e.SizeBytes = 200
			e.UpdatedAtMs = retentionTestNow - 100*retentionTestDay
		})
		plan := PlanSessionRetention([]SessionEntry{dir, legacy}, retentionTestPolicy(nil), retentionTestNow, nil)
		paths := make([]string, len(plan.Remove))
		for i, item := range plan.Remove {
			paths[i] = item.Entry.Path
		}
		if got := sortedStrings(paths); len(got) != 2 || got[0] != "/root/sessions/dup" || got[1] != "/root/sessions/dup.json.legacy" {
			t.Errorf("removed paths = %v", got)
		}
		if len(plan.Keep) != 0 || plan.RemovedBytes != 500 || plan.KeptBytes != 0 {
			t.Errorf("plan = %#v", plan)
		}

		activeDir := dir
		activeDir.MtimeMs = retentionTestNow - 60*1000
		mixed := PlanSessionRetention([]SessionEntry{activeDir, legacy}, retentionTestPolicy(nil), retentionTestNow, nil)
		if len(mixed.Remove) != 1 || mixed.Remove[0].Entry.Path != "/root/sessions/dup.json.legacy" {
			t.Errorf("mixed remove = %#v", mixed.Remove)
		}
		if len(mixed.Keep) != 1 || mixed.Keep[0].Path != "/root/sessions/dup" || mixed.KeptBytes != 300 {
			t.Errorf("mixed keep = %#v %d", mixed.Keep, mixed.KeptBytes)
		}
	})

	t.Run("reports kept sessions over 50 MiB as oversize without removing them", func(t *testing.T) {
		big := retentionTestSession(func(e *SessionEntry) {
			e.ID = "big"
			e.SizeBytes = 51 * retentionMiB
			e.UpdatedAtMs = retentionTestNow - retentionTestDay
		})
		plan := PlanSessionRetention([]SessionEntry{big}, retentionTestPolicy(nil), retentionTestNow, nil)
		if len(plan.Remove) != 0 || len(plan.Oversize) != 1 || plan.Oversize[0].ID != "big" {
			t.Errorf("plan = %#v", plan)
		}
	})
}

func TestPlanTrashRetention(t *testing.T) {
	t.Run("deletes entries past 30 days", func(t *testing.T) {
		plan := PlanTrashRetention([]TrashEntry{
			retentionTestTrash(func(e *TrashEntry) { e.Path = "/t/old"; e.TrashedAtMs = retentionTestNow - 31*retentionTestDay }),
			retentionTestTrash(func(e *TrashEntry) { e.Path = "/t/new"; e.TrashedAtMs = retentionTestNow - 29*retentionTestDay }),
		}, retentionTestPolicy(nil), retentionTestNow)
		if len(plan.Remove) != 1 || plan.Remove[0].Entry.Path != "/t/old" || plan.Remove[0].Reason != TrashRemovalAge {
			t.Errorf("remove = %#v", plan.Remove)
		}
	})

	t.Run("over 1 GiB deletes oldest first but spares the last hour", func(t *testing.T) {
		gib := int64(retentionGiB)
		plan := PlanTrashRetention([]TrashEntry{
			retentionTestTrash(func(e *TrashEntry) {
				e.Path = "/t/just-deleted"
				e.SizeBytes = gib
				e.TrashedAtMs = retentionTestNow - 60*1000
			}),
			retentionTestTrash(func(e *TrashEntry) {
				e.Path = "/t/older"
				e.SizeBytes = gib
				e.TrashedAtMs = retentionTestNow - 2*retentionTestDay
			}),
			retentionTestTrash(func(e *TrashEntry) {
				e.Path = "/t/oldest"
				e.SizeBytes = gib
				e.TrashedAtMs = retentionTestNow - 3*retentionTestDay
			}),
		}, retentionTestPolicy(nil), retentionTestNow)
		if len(plan.Remove) != 2 || plan.Remove[0].Entry.Path != "/t/oldest" || plan.Remove[1].Entry.Path != "/t/older" {
			t.Errorf("remove = %#v", plan.Remove)
		}
		if len(plan.Keep) != 1 || plan.Keep[0].Path != "/t/just-deleted" {
			t.Errorf("keep = %#v", plan.Keep)
		}
	})
}

func TestTrashStampMs(t *testing.T) {
	want := time.Date(2026, 12, 19, 9, 39, 33, 123*int(time.Millisecond), time.UTC).UnixMilli()
	got, ok := TrashStampMs("2026-12-19T09-39-33-123Z-session1")
	if !ok || got != want {
		t.Errorf("TrashStampMs = %d, %v; want %d", got, ok, want)
	}
	if _, ok := TrashStampMs("no-stamp-here"); ok {
		t.Error("expected no stamp")
	}
}

func createRetentionCLISession(t *testing.T, root, id string, updatedAtMs int64, meta map[string]any, bytes int) string {
	t.Helper()
	dir := filepath.Join(root, "sessions", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "session.jsonl"), []byte(strings.Repeat("x", bytes)), 0o644); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{
		"sessionId": id,
		"title":     id,
		"updatedAt": time.UnixMilli(updatedAtMs).UTC().Format("2006-01-02T15:04:05.000Z"),
	}
	for key, value := range meta {
		payload[key] = value
	}
	encoded, _ := json.Marshal(payload)
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.UnixMilli(updatedAtMs)
	_ = os.Chtimes(filepath.Join(dir, "session.jsonl"), when, when)
	_ = os.Chtimes(filepath.Join(dir, "meta.json"), when, when)
	_ = os.Chtimes(dir, when, when)
	return dir
}

func createRetentionVSCodeSession(t *testing.T, root, id string, mtimeMs int64) string {
	t.Helper()
	dir := filepath.Join(root, "sessions")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, id+".json")
	encoded, _ := json.Marshal(map[string]any{"sessionId": id, "history": []any{}})
	if err := os.WriteFile(file, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	when := time.UnixMilli(mtimeMs)
	_ = os.Chtimes(file, when, when)
	return file
}

func retentionStamp(ms int64) string {
	return strings.NewReplacer(":", "-", ".", "-").Replace(time.UnixMilli(ms).UTC().Format("2006-01-02T15:04:05.000Z"))
}

func TestRunRetentionOnDisk(t *testing.T) {
	t.Run("moves expired CLI and VS Code sessions to the trash and prunes the index", func(t *testing.T) {
		root := t.TempDir()
		oldCLI := createRetentionCLISession(t, root, "old-cli", retentionTestNow-100*retentionTestDay, nil, 64)
		youngCLI := createRetentionCLISession(t, root, "young-cli", retentionTestNow-retentionTestDay, nil, 64)
		oldVSCode := createRetentionVSCodeSession(t, root, "old-vscode", retentionTestNow-100*retentionTestDay)
		indexContent, _ := json.Marshal([]map[string]any{
			{"sessionId": "old-vscode", "title": "old", "dateCreated": "2026-01-01"},
			{"sessionId": "kept", "title": "kept", "dateCreated": "2026-12-01"},
		})
		_ = os.WriteFile(filepath.Join(root, "sessions", "sessions.json"), indexContent, 0o644)

		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Errors) != 0 {
			t.Errorf("errors = %#v", report.Errors)
		}
		removedIDs := make([]string, len(report.Sessions.Removed))
		for i, removed := range report.Sessions.Removed {
			removedIDs[i] = removed.ID
		}
		if got := sortedStrings(removedIDs); len(got) != 2 || got[0] != "old-cli" || got[1] != "old-vscode" {
			t.Errorf("removed = %v", got)
		}
		if _, err := os.Stat(oldCLI); err == nil {
			t.Error("old cli should be removed")
		}
		if _, err := os.Stat(oldVSCode); err == nil {
			t.Error("old vscode should be removed")
		}
		if _, err := os.Stat(youngCLI); err != nil {
			t.Error("young cli should remain")
		}
		for _, removed := range report.Sessions.Removed {
			if removed.TrashedTo == "" {
				t.Error("trashedTo missing")
			} else if _, err := os.Stat(removed.TrashedTo); err != nil {
				t.Errorf("trashedTo missing on disk: %v", err)
			}
		}
		indexData, err := os.ReadFile(filepath.Join(root, "sessions", "sessions.json"))
		if err != nil {
			t.Fatal(err)
		}
		var rows []map[string]any
		if err := json.Unmarshal(indexData, &rows); err != nil {
			t.Fatal(err)
		}
		if len(rows) != 1 || rows[0]["sessionId"] != "kept" {
			t.Errorf("index rows = %#v", rows)
		}
	})

	t.Run("a dry run changes nothing", func(t *testing.T) {
		root := t.TempDir()
		old := createRetentionCLISession(t, root, "old", retentionTestNow-100*retentionTestDay, nil, 64)
		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow, DryRun: true})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Sessions.Removed) != 1 || report.Sessions.Removed[0].TrashedTo != "" {
			t.Errorf("removed = %#v", report.Sessions.Removed)
		}
		if _, err := os.Stat(old); err != nil {
			t.Error("old session should remain on dry run")
		}
		if _, err := os.Stat(filepath.Join(root, "trash")); err == nil {
			t.Error("trash should not be created on dry run")
		}
	})

	t.Run("a live lease protects an ancient session; a dead one does not", func(t *testing.T) {
		root := t.TempDir()
		leased := createRetentionCLISession(t, root, "leased", retentionTestNow-365*retentionTestDay, nil, 64)
		leasePayload, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "writerId": "w", "startedAt": "x"})
		if err := os.WriteFile(filepath.Join(leased, "lock"), leasePayload, 0o644); err != nil {
			t.Fatal(err)
		}
		stale := createRetentionCLISession(t, root, "stale", retentionTestNow-365*retentionTestDay, nil, 64)
		stalePayload, _ := json.Marshal(map[string]any{"pid": 1 << 30, "writerId": "w", "startedAt": "x"})
		if err := os.WriteFile(filepath.Join(stale, "lock"), stalePayload, 0o644); err != nil {
			t.Fatal(err)
		}
		when := time.UnixMilli(retentionTestNow - 365*retentionTestDay)
		for _, dir := range []string{leased, stale} {
			_ = os.Chtimes(filepath.Join(dir, "lock"), when, when)
			_ = os.Chtimes(dir, when, when)
		}

		scanned := ScanSessions(root, ScanOptions{Now: retentionTestNow})
		var leasedFlag, staleFlag bool
		for _, entry := range scanned {
			if entry.ID == "leased" {
				leasedFlag = entry.Leased
			}
			if entry.ID == "stale" {
				staleFlag = entry.Leased
			}
		}
		if !leasedFlag || staleFlag {
			t.Errorf("leased=%v stale=%v", leasedFlag, staleFlag)
		}

		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Sessions.Removed) != 1 || report.Sessions.Removed[0].ID != "stale" {
			t.Errorf("removed = %#v", report.Sessions.Removed)
		}
		if _, err := os.Stat(leased); err != nil {
			t.Error("leased session should remain")
		}
	})

	t.Run("deletes trash past 30 days from both trash shapes", func(t *testing.T) {
		root := t.TempDir()
		oldSessionTrash := filepath.Join(root, "trash", "sessions", retentionStamp(retentionTestNow-40*retentionTestDay)+"-gone")
		if err := os.MkdirAll(oldSessionTrash, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(oldSessionTrash, "session.jsonl"), []byte("x"), 0o644)
		oldFileTrash := filepath.Join(root, "trash", retentionStamp(retentionTestNow-40*retentionTestDay)+"-abcd1234", "file.txt")
		if err := os.MkdirAll(filepath.Dir(oldFileTrash), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(oldFileTrash, []byte("x"), 0o644)
		freshTrash := filepath.Join(root, "trash", "sessions", retentionStamp(retentionTestNow-retentionTestDay)+"-recent")
		if err := os.MkdirAll(freshTrash, 0o755); err != nil {
			t.Fatal(err)
		}

		if entries := ScanTrash(root); len(entries) != 3 {
			t.Errorf("scanTrash len = %d, want 3", len(entries))
		}
		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Trash.Removed) != 2 {
			t.Errorf("removed trash = %d, want 2", len(report.Trash.Removed))
		}
		if _, err := os.Stat(oldSessionTrash); err == nil {
			t.Error("old session trash should be removed")
		}
		if _, err := os.Stat(filepath.Dir(oldFileTrash)); err == nil {
			t.Error("old file trash should be removed")
		}
		if _, err := os.Stat(freshTrash); err != nil {
			t.Error("fresh trash should remain")
		}
		if report.FreedBytes <= 0 {
			t.Errorf("freedBytes = %d", report.FreedBytes)
		}
	})

	t.Run("index prune re-reads under the sessions lock, keeping concurrent rows", func(t *testing.T) {
		root := t.TempDir()
		createRetentionVSCodeSession(t, root, "old-vscode", retentionTestNow-100*retentionTestDay)
		indexPath := filepath.Join(root, "sessions", "sessions.json")
		indexContent, _ := json.Marshal([]map[string]any{{"sessionId": "old-vscode", "title": "old"}})
		if err := os.WriteFile(indexPath, indexContent, 0o644); err != nil {
			t.Fatal(err)
		}

		ready := make(chan struct{})
		done := make(chan struct{})
		go func() {
			defer close(done)
			lockPath := indexPath + ".lock"
			_ = os.WriteFile(lockPath, []byte("other-process"), 0o644)
			close(ready)
			time.Sleep(100 * time.Millisecond)
			data, _ := os.ReadFile(indexPath)
			var rows []map[string]any
			_ = json.Unmarshal(data, &rows)
			rows = append(rows, map[string]any{"sessionId": "concurrent", "title": "added meanwhile"})
			encoded, _ := json.Marshal(rows)
			_ = os.WriteFile(indexPath, encoded, 0o644)
			_ = os.Remove(lockPath)
		}()
		<-ready

		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		<-done
		if len(report.Errors) != 0 {
			t.Errorf("errors = %#v", report.Errors)
		}
		data, _ := os.ReadFile(indexPath)
		var rows []map[string]any
		_ = json.Unmarshal(data, &rows)
		if len(rows) != 1 || rows[0]["sessionId"] != "concurrent" {
			t.Errorf("rows = %#v", rows)
		}
		if _, err := os.Stat(indexPath + ".lock"); err == nil {
			t.Error("lock should be removed")
		}
	})

	t.Run("attachments are only measured until a reference provider registers", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, "attachments")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		expired := filepath.Join(dir, "expired.png")
		referenced := filepath.Join(dir, "referenced.png")
		fresh := filepath.Join(dir, "fresh.png")
		for _, item := range []struct {
			file string
			age  int64
		}{
			{expired, 100 * retentionTestDay},
			{referenced, 100 * retentionTestDay},
			{fresh, retentionTestDay},
		} {
			_ = os.WriteFile(item.file, []byte("xxxxxxxxxx"), 0o644)
			when := time.UnixMilli(retentionTestNow - item.age)
			_ = os.Chtimes(item.file, when, when)
		}

		measured, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		var hook *PruneHookReport
		for i := range measured.Hooks {
			if measured.Hooks[i].Name == "attachments" {
				hook = &measured.Hooks[i]
			}
		}
		if hook == nil || hook.FileCount == nil || *hook.FileCount != 3 ||
			hook.ExpiredCount == nil || *hook.ExpiredCount != 2 ||
			hook.ActionableCount == nil || *hook.ActionableCount != 0 ||
			hook.RemovedCount != 0 || !strings.Contains(hook.Note, "no reference information") {
			t.Errorf("measured hook = %#v", hook)
		}
		if _, err := os.Stat(expired); err != nil {
			t.Error("expired should remain without provider")
		}

		unregister := RegisterAttachmentReferenceProvider(func() (map[string]struct{}, error) {
			return map[string]struct{}{referenced: {}}, nil
		})
		defer unregister()
		pruned, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		hook = nil
		for i := range pruned.Hooks {
			if pruned.Hooks[i].Name == "attachments" {
				hook = &pruned.Hooks[i]
			}
		}
		if hook == nil || hook.ActionableCount == nil || *hook.ActionableCount != 1 || hook.RemovedCount != 1 {
			t.Errorf("pruned hook = %#v", hook)
		}
		if _, err := os.Stat(expired); err == nil {
			t.Error("expired should be removed")
		}
		if _, err := os.Stat(referenced); err != nil {
			t.Error("referenced should remain")
		}
		if _, err := os.Stat(fresh); err != nil {
			t.Error("fresh should remain")
		}
	})

	t.Run("registered prune hooks run and can be unregistered", func(t *testing.T) {
		root := t.TempDir()
		pruned := 0
		unregister := RegisterRetentionPruneHook(RetentionPruneHook{
			Name: "test-store",
			Scan: func(PruneHookContext) (PruneHookReport, error) {
				return PruneHookReport{Name: "test-store"}, nil
			},
			Prune: func(PruneHookContext) (PruneHookReport, error) {
				pruned++
				return PruneHookReport{Name: "test-store", RemovedCount: 1, RemovedBytes: 5}, nil
			},
		})
		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if pruned != 1 {
			t.Errorf("pruned = %d, want 1", pruned)
		}
		found := false
		for _, hook := range report.Hooks {
			if hook.Name == "test-store" {
				found = true
			}
		}
		if !found {
			t.Error("test-store hook missing from report")
		}
		unregister()
		after, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		for _, hook := range after.Hooks {
			if hook.Name == "test-store" {
				t.Error("test-store hook should be unregistered")
			}
		}
	})

	t.Run("maybeRunAutoRetention throttles to once a day and honours the switch", func(t *testing.T) {
		root := t.TempDir()
		createRetentionCLISession(t, root, "old", retentionTestNow-100*retentionTestDay, nil, 64)
		first, err := MaybeRunAutoRetention(root, AutoRetentionOptions{RetentionRunOptions: RetentionRunOptions{Now: retentionTestNow}, Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		if !first.Ran || first.Report == nil || len(first.Report.Sessions.Removed) != 1 {
			t.Errorf("first = %#v", first)
		}

		second, _ := MaybeRunAutoRetention(root, AutoRetentionOptions{RetentionRunOptions: RetentionRunOptions{Now: retentionTestNow + 60*60*1000}, Env: map[string]string{}})
		if second.Ran || second.Reason != "not-due" {
			t.Errorf("second = %#v", second)
		}

		nextDay, _ := MaybeRunAutoRetention(root, AutoRetentionOptions{RetentionRunOptions: RetentionRunOptions{Now: retentionTestNow + retentionTestDay + 1}, Env: map[string]string{}})
		if !nextDay.Ran {
			t.Errorf("nextDay = %#v", nextDay)
		}

		disabled, _ := MaybeRunAutoRetention(root, AutoRetentionOptions{
			RetentionRunOptions: RetentionRunOptions{Now: retentionTestNow + 3*retentionTestDay},
			Env:                 map[string]string{"TNT_RETENTION": "off"},
		})
		if disabled.Ran || disabled.Reason != "disabled" {
			t.Errorf("disabled = %#v", disabled)
		}
	})

	t.Run("settings.json retention:false disables the automatic pass", func(t *testing.T) {
		root := t.TempDir()
		_ = os.WriteFile(filepath.Join(root, "settings.json"), []byte(`{"retention":false}`), 0o644)
		result, err := MaybeRunAutoRetention(root, AutoRetentionOptions{RetentionRunOptions: RetentionRunOptions{Now: retentionTestNow}, Env: map[string]string{}})
		if err != nil {
			t.Fatal(err)
		}
		if result.Ran || result.Reason != "disabled" {
			t.Errorf("result = %#v", result)
		}
	})

	t.Run("never deletes unstamped trash entries, however old", func(t *testing.T) {
		root := t.TempDir()
		parked := filepath.Join(root, "trash", "my-important-backup")
		if err := os.MkdirAll(parked, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(parked, "data.txt"), []byte("keep me"), 0o644)
		parkedSession := filepath.Join(root, "trash", "sessions", "hand-moved")
		if err := os.MkdirAll(parkedSession, 0o755); err != nil {
			t.Fatal(err)
		}
		old := time.UnixMilli(retentionTestNow - 365*retentionTestDay)
		_ = os.Chtimes(parked, old, old)
		_ = os.Chtimes(parkedSession, old, old)
		stamped := filepath.Join(root, "trash", "sessions", retentionStamp(retentionTestNow-40*retentionTestDay)+"-gone")
		if err := os.MkdirAll(stamped, 0o755); err != nil {
			t.Fatal(err)
		}

		scanned := ScanTrash(root)
		if len(scanned) != 1 || scanned[0].Path != stamped {
			t.Errorf("scanTrash = %#v", scanned)
		}
		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Trash.Removed) != 1 || report.Trash.Removed[0].Path != stamped {
			t.Errorf("removed = %#v", report.Trash.Removed)
		}
		if _, err := os.Stat(filepath.Join(parked, "data.txt")); err != nil {
			t.Error("unstamped backup should remain")
		}
		if _, err := os.Stat(parkedSession); err != nil {
			t.Error("unstamped session entry should remain")
		}
	})

	t.Run("refuses to delete through a symlinked trash parent", func(t *testing.T) {
		if retentionTestOnWindows() {
			t.Skip("symlink creation needs privileges on Windows")
		}
		root := t.TempDir()
		outside := t.TempDir()
		victim := filepath.Join(outside, "sessions", retentionStamp(retentionTestNow-40*retentionTestDay)+"-victim")
		if err := os.MkdirAll(victim, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(victim, "data.txt"), []byte("outside the root"), 0o644)
		if err := os.Symlink(outside, filepath.Join(root, "trash")); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}

		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Trash.Removed) != 0 {
			t.Errorf("removed = %#v", report.Trash.Removed)
		}
		if len(report.Errors) == 0 {
			t.Error("expected errors")
		}
		if _, err := os.Stat(filepath.Join(victim, "data.txt")); err != nil {
			t.Error("outside file should remain")
		}
	})

	t.Run("skips when another process holds the retention lock, breaks a dead holder's lock", func(t *testing.T) {
		root := t.TempDir()
		createRetentionCLISession(t, root, "old", retentionTestNow-100*retentionTestDay, nil, 64)
		lockPath := filepath.Join(root, ".retention.lock")
		payload, _ := json.Marshal(map[string]any{"pid": os.Getpid(), "startedAt": time.Now().UnixMilli()})
		_ = os.WriteFile(lockPath, payload, 0o644)
		skipped, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if !skipped.Skipped || len(skipped.Sessions.Removed) != 0 {
			t.Errorf("skipped = %#v", skipped)
		}
		if _, err := os.Stat(filepath.Join(root, "sessions", "old")); err != nil {
			t.Error("old session should remain while locked")
		}

		payload, _ = json.Marshal(map[string]any{"pid": 1 << 30, "startedAt": time.Now().UnixMilli()})
		_ = os.WriteFile(lockPath, payload, 0o644)
		ran, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if ran.Skipped || len(ran.Sessions.Removed) != 1 || ran.Sessions.Removed[0].ID != "old" {
			t.Errorf("ran = %#v", ran)
		}
		if _, err := os.Stat(lockPath); err == nil {
			t.Error("lock should be released")
		}
		entries, _ := os.ReadDir(root)
		for _, entry := range entries {
			if strings.HasPrefix(entry.Name(), ".retention.lock.") {
				t.Errorf("leftover locked file: %s", entry.Name())
			}
		}
	})

	t.Run("moves legacy sidecars into the trash with their session", func(t *testing.T) {
		root := t.TempDir()
		createRetentionCLISession(t, root, "old", retentionTestNow-100*retentionTestDay, nil, 64)
		sidecar := filepath.Join(root, "tool-results", "old")
		if err := os.MkdirAll(sidecar, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(sidecar, "result.txt"), []byte("payload"), 0o644)

		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Errors) != 0 {
			t.Errorf("errors = %#v", report.Errors)
		}
		if _, err := os.Stat(sidecar); err == nil {
			t.Error("sidecar should be moved")
		}
		entries, _ := os.ReadDir(filepath.Join(root, "trash", "sessions"))
		var matched []string
		for _, entry := range entries {
			if strings.Contains(entry.Name(), "tool-results-old") {
				matched = append(matched, entry.Name())
			}
		}
		if len(matched) != 1 {
			t.Fatalf("matched = %v", matched)
		}
		data, err := os.ReadFile(filepath.Join(root, "trash", "sessions", matched[0], "result.txt"))
		if err != nil || string(data) != "payload" {
			t.Errorf("trashed sidecar content = %q, err %v", data, err)
		}
	})

	t.Run("refuses to move a legacy sidecar through a symlinked parent", func(t *testing.T) {
		if retentionTestOnWindows() {
			t.Skip("symlink creation needs privileges on Windows")
		}
		root := t.TempDir()
		createRetentionCLISession(t, root, "old", retentionTestNow-100*retentionTestDay, nil, 64)
		outside := t.TempDir()
		victim := filepath.Join(outside, "old")
		if err := os.MkdirAll(victim, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(victim, "data.txt"), []byte("outside the root"), 0o644)
		if err := os.Symlink(outside, filepath.Join(root, "tool-results")); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}

		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Sessions.Removed) != 1 || report.Sessions.Removed[0].ID != "old" {
			t.Errorf("removed = %#v", report.Sessions.Removed)
		}
		data, _ := os.ReadFile(filepath.Join(victim, "data.txt"))
		if string(data) != "outside the root" {
			t.Error("outside file changed")
		}
		hasLegacyError := false
		for _, e := range report.Errors {
			if strings.Contains(e.Message, "legacy sidecar") {
				hasLegacyError = true
			}
		}
		if !hasLegacyError {
			t.Errorf("errors = %#v", report.Errors)
		}
		entries, _ := os.ReadDir(filepath.Join(root, "trash", "sessions"))
		for _, entry := range entries {
			if strings.Contains(entry.Name(), "tool-results") {
				t.Errorf("unexpected trashed sidecar: %s", entry.Name())
			}
		}
	})

	t.Run("refuses to move a legacy sidecar that is itself a symlink", func(t *testing.T) {
		if retentionTestOnWindows() {
			t.Skip("symlink creation needs privileges on Windows")
		}
		root := t.TempDir()
		createRetentionCLISession(t, root, "old", retentionTestNow-100*retentionTestDay, nil, 64)
		outside := t.TempDir()
		_ = os.WriteFile(filepath.Join(outside, "data.txt"), []byte("outside the root"), 0o644)
		if err := os.MkdirAll(filepath.Join(root, "cache-breaks"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, "cache-breaks", "old")); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}

		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(outside, "data.txt")); err != nil {
			t.Error("outside file should remain")
		}
		info, err := os.Lstat(filepath.Join(root, "cache-breaks", "old"))
		if err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Error("symlink should remain")
		}
		hasLegacyError := false
		for _, e := range report.Errors {
			if strings.Contains(e.Message, "legacy sidecar") {
				hasLegacyError = true
			}
		}
		if !hasLegacyError {
			t.Errorf("errors = %#v", report.Errors)
		}
	})

	t.Run("a session id of '..' cannot aim the sidecar move at the root", func(t *testing.T) {
		root := t.TempDir()
		createRetentionCLISession(t, root, "evil", retentionTestNow-100*retentionTestDay, map[string]any{"sessionId": ".."}, 64)
		if err := os.MkdirAll(filepath.Join(root, "tool-results"), 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(root, "keep.txt"), []byte("root file"), 0o644)

		report, err := RunRetention(root, RetentionRunOptions{Now: retentionTestNow})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(root, "keep.txt")); err != nil {
			t.Error("root file should remain")
		}
		if _, err := os.Stat(filepath.Join(root, "tool-results")); err != nil {
			t.Error("tool-results should remain")
		}
		hasLegacyError := false
		for _, e := range report.Errors {
			if strings.Contains(e.Message, "legacy sidecars") {
				hasLegacyError = true
			}
		}
		if !hasLegacyError {
			t.Errorf("errors = %#v", report.Errors)
		}
	})

	t.Run("a protectedIds provider is re-resolved before each rename", func(t *testing.T) {
		root := t.TempDir()
		createRetentionCLISession(t, root, "a-old", retentionTestNow-100*retentionTestDay, nil, 64)
		createRetentionCLISession(t, root, "b-old", retentionTestNow-100*retentionTestDay, nil, 64)
		calls := 0
		report, err := RunRetention(root, RetentionRunOptions{
			Now: retentionTestNow,
			ProtectedIDs: func() (map[string]struct{}, error) {
				calls++
				if calls == 1 {
					return map[string]struct{}{}, nil
				}
				return map[string]struct{}{"b-old": {}}, nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(report.Sessions.Removed) != 1 || report.Sessions.Removed[0].ID != "a-old" {
			t.Errorf("removed = %#v", report.Sessions.Removed)
		}
		if _, err := os.Stat(filepath.Join(root, "sessions", "b-old")); err != nil {
			t.Error("b-old should be protected")
		}
	})

	t.Run("protectedIds keep a session the automatic pass would expire", func(t *testing.T) {
		root := t.TempDir()
		createRetentionCLISession(t, root, "current", retentionTestNow-365*retentionTestDay, nil, 64)
		result, err := MaybeRunAutoRetention(root, AutoRetentionOptions{
			RetentionRunOptions: RetentionRunOptions{
				Now:          retentionTestNow,
				ProtectedIDs: map[string]struct{}{"current": {}},
			},
			Env: map[string]string{},
		})
		if err != nil {
			t.Fatal(err)
		}
		if !result.Ran || result.Report == nil || len(result.Report.Sessions.Removed) != 0 {
			t.Errorf("result = %#v", result)
		}
		if _, err := os.Stat(filepath.Join(root, "sessions", "current")); err != nil {
			t.Error("current session should remain")
		}
	})
}
