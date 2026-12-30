// `tnt doctor` 的测试：目录统计、最大会话、建议、--json、--clean 各分支、
// 索引只读统计与损坏降级。
//
// 来源：extensions/cli/src/commands/doctor.test.ts
package commands

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

const doctorTestDay = int64(24 * 60 * 60 * 1000)

func doctorTestNow() int64 {
	return time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC).UnixMilli()
}

func writeDoctorFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func cliSession(t *testing.T, root, id string, updatedAtMs int64, size int) string {
	t.Helper()
	dir := filepath.Join(root, "sessions", id)
	writeDoctorFile(t, filepath.Join(dir, "session.jsonl"), strings.Repeat("x", size))
	meta := map[string]any{
		"sessionId": id,
		"title":     "title-" + id,
		"updatedAt": time.UnixMilli(updatedAtMs).UTC().Format("2006-01-02T15:04:05.000Z"),
	}
	encoded, _ := json.Marshal(meta)
	writeDoctorFile(t, filepath.Join(dir, "meta.json"), string(encoded))
	when := time.UnixMilli(updatedAtMs)
	for _, name := range []string{"session.jsonl", "meta.json"} {
		if err := os.Chtimes(filepath.Join(dir, name), when, when); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
	}
	if err := os.Chtimes(dir, when, when); err != nil {
		t.Fatalf("chtimes dir: %v", err)
	}
	return dir
}

func seedDoctorLayout(t *testing.T, root string) {
	t.Helper()
	now := doctorTestNow()
	cliSession(t, root, "old", now-100*doctorTestDay, 2048)
	cliSession(t, root, "young", now-doctorTestDay, 512)
	for _, dir := range []string{"index", "dev_data", "logs", "plugins", "trash"} {
		writeDoctorFile(t, filepath.Join(root, dir, "blob.bin"), strings.Repeat("x", 100))
	}
	writeDoctorFile(t, filepath.Join(root, "settings.json"), "{}")
}

func TestDoctorCommand(t *testing.T) {
	t.Run("reports directory sizes, largest sessions, and recommendations", func(t *testing.T) {
		root := t.TempDir()
		seedDoctorLayout(t, root)
		now := doctorTestNow()
		report := CollectDoctorReport(root, now)

		byName := map[string]DoctorDirEntry{}
		for _, entry := range report.Directories {
			byName[entry.Name] = entry
		}
		if sessions := byName["sessions"]; !sessions.Present || sessions.SizeBytes <= 2048 {
			t.Errorf("sessions entry = %+v", sessions)
		}
		if devData := byName["dev_data"]; devData.SizeBytes != 100 {
			t.Errorf("dev_data size = %d, want 100", devData.SizeBytes)
		}
		if attachments := byName["attachments"]; attachments.Present {
			t.Errorf("attachments present = true, want false")
		}
		if report.TotalBytes <= 0 {
			t.Errorf("totalBytes = %d, want > 0", report.TotalBytes)
		}
		if report.Sessions.Count != 2 {
			t.Errorf("sessions.count = %d, want 2", report.Sessions.Count)
		}
		if len(report.Sessions.Largest) == 0 || report.Sessions.Largest[0].ID != "old" {
			t.Errorf("largest = %+v, want old first", report.Sessions.Largest)
		}
		if !report.Retention.Enabled {
			t.Error("retention.enabled = false, want true")
		}
		removedIDs := []string{}
		for _, item := range report.Retention.WouldRemoveSessions {
			removedIDs = append(removedIDs, item.ID)
		}
		if strings.Join(removedIDs, ",") != "old" {
			t.Errorf("wouldRemoveSessions = %v, want [old]", removedIDs)
		}
		foundClean := false
		for _, recommendation := range report.Recommendations {
			if strings.Contains(recommendation, "doctor --clean") {
				foundClean = true
			}
		}
		if !foundClean {
			t.Errorf("recommendations = %v, want one naming doctor --clean", report.Recommendations)
		}
		text := FormatDoctorReport(report)
		if !strings.Contains(text, "sessions") || !strings.Contains(text, "Recommendations:") {
			t.Errorf("text = %q", text)
		}
	})

	t.Run("--json output is machine-readable with the documented shape", func(t *testing.T) {
		root := t.TempDir()
		seedDoctorLayout(t, root)
		lines := []string{}
		outcome, err := DoctorCommand(DoctorOptions{
			Root:  root,
			Now:   doctorTestNow(),
			JSON:  true,
			Write: func(text string) { lines = append(lines, text) },
		})
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		var parsed map[string]any
		if err := json.Unmarshal([]byte(strings.Join(lines, "\n")), &parsed); err != nil {
			t.Fatalf("parse output: %v", err)
		}
		if parsed["root"] != root {
			t.Errorf("root = %v, want %s", parsed["root"], root)
		}
		if _, ok := parsed["directories"].([]any); !ok {
			t.Errorf("directories = %v", parsed["directories"])
		}
		if _, ok := parsed["recommendations"].([]any); !ok {
			t.Errorf("recommendations = %v", parsed["recommendations"])
		}
		sessions, _ := parsed["sessions"].(map[string]any)
		if sessions["count"] != float64(2) {
			t.Errorf("sessions.count = %v, want 2", sessions["count"])
		}
		retention, _ := parsed["retention"].(map[string]any)
		if retention["enabled"] != true {
			t.Errorf("retention.enabled = %v, want true", retention["enabled"])
		}
		if outcome.Cleaned {
			t.Error("cleaned = true, want false")
		}
	})

	t.Run("--clean --yes moves expired sessions to trash, sparing active ones", func(t *testing.T) {
		root := t.TempDir()
		now := doctorTestNow()
		old := cliSession(t, root, "old", now-100*doctorTestDay, 64)
		active := cliSession(t, root, "active", now-100*doctorTestDay, 64)
		recent := time.UnixMilli(now - 10*60*1000)
		if err := os.Chtimes(filepath.Join(active, "session.jsonl"), recent, recent); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
		lines := []string{}
		outcome, err := DoctorCommand(DoctorOptions{
			Root:  root,
			Now:   now,
			Clean: true,
			Yes:   true,
			Write: func(text string) { lines = append(lines, text) },
		})
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		if !outcome.Cleaned {
			t.Fatal("cleaned = false, want true")
		}
		removed := []string{}
		if outcome.CleanResult != nil {
			for _, item := range outcome.CleanResult.Sessions.Removed {
				removed = append(removed, item.ID)
			}
		}
		if strings.Join(removed, ",") != "old" {
			t.Errorf("removed = %v, want [old]", removed)
		}
		if _, err := os.Stat(old); !os.IsNotExist(err) {
			t.Errorf("old session still exists: %v", err)
		}
		if _, err := os.Stat(active); err != nil {
			t.Errorf("active session removed: %v", err)
		}
		entries, err := os.ReadDir(filepath.Join(root, "trash", "sessions"))
		if err != nil {
			t.Fatalf("read trash: %v", err)
		}
		foundTrashed := false
		for _, entry := range entries {
			if strings.HasSuffix(entry.Name(), "-old") {
				foundTrashed = true
			}
		}
		if !foundTrashed {
			t.Errorf("trash entries = %v, want one ending in -old", entries)
		}
		if !strings.Contains(strings.Join(lines, "\n"), "Cleaned:") {
			t.Errorf("output = %v, want Cleaned:", lines)
		}
	})

	t.Run("--clean without --yes in JSON mode only reports the plan", func(t *testing.T) {
		root := t.TempDir()
		now := doctorTestNow()
		old := cliSession(t, root, "old", now-100*doctorTestDay, 64)
		lines := []string{}
		outcome, err := DoctorCommand(DoctorOptions{
			Root:  root,
			Now:   now,
			Clean: true,
			JSON:  true,
			Write: func(text string) { lines = append(lines, text) },
		})
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		if outcome.Cleaned || !outcome.NeedsConfirmation {
			t.Errorf("cleaned=%v needsConfirmation=%v, want false/true", outcome.Cleaned, outcome.NeedsConfirmation)
		}
		if _, err := os.Stat(old); err != nil {
			t.Errorf("old session removed: %v", err)
		}
		var parsed struct {
			NeedsConfirmation bool `json:"needsConfirmation"`
			Clean             struct {
				DryRun bool `json:"dryRun"`
			} `json:"clean"`
		}
		if err := json.Unmarshal([]byte(strings.Join(lines, "\n")), &parsed); err != nil {
			t.Fatalf("parse output: %v", err)
		}
		if !parsed.NeedsConfirmation {
			t.Error("needsConfirmation = false, want true")
		}
		if !parsed.Clean.DryRun {
			t.Error("clean.dryRun = false, want true")
		}
	})

	t.Run("--clean asks first on a TTY and honours a no", func(t *testing.T) {
		root := t.TempDir()
		now := doctorTestNow()
		old := cliSession(t, root, "old", now-100*doctorTestDay, 64)
		lines := []string{}
		isTTY := true
		outcome, err := DoctorCommand(DoctorOptions{
			Root:    root,
			Now:     now,
			Clean:   true,
			IsTTY:   &isTTY,
			Confirm: func(string) (bool, error) { return false, nil },
			Write:   func(text string) { lines = append(lines, text) },
		})
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		if outcome.Cleaned {
			t.Error("cleaned = true, want false")
		}
		if _, err := os.Stat(old); err != nil {
			t.Errorf("old session removed: %v", err)
		}
		output := strings.Join(lines, "\n")
		if !strings.Contains(output, "Cleanup plan:") || !strings.Contains(output, "Aborted") {
			t.Errorf("output = %q", output)
		}
	})

	t.Run("--clean with nothing to do says so and changes nothing", func(t *testing.T) {
		root := t.TempDir()
		now := doctorTestNow()
		cliSession(t, root, "young", now-doctorTestDay, 64)
		lines := []string{}
		outcome, err := DoctorCommand(DoctorOptions{
			Root:  root,
			Now:   now,
			Clean: true,
			Yes:   true,
			Write: func(text string) { lines = append(lines, text) },
		})
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		if outcome.Cleaned {
			t.Error("cleaned = true, want false")
		}
		if !strings.Contains(strings.Join(lines, "\n"), "Nothing to clean") {
			t.Errorf("output = %v, want Nothing to clean", lines)
		}
		if _, err := os.Stat(filepath.Join(root, "trash")); !os.IsNotExist(err) {
			t.Errorf("trash dir exists: %v", err)
		}
	})

	t.Run("index orphan estimate reads the database read-only", func(t *testing.T) {
		root := t.TempDir()
		now := doctorTestNow()
		indexDir := filepath.Join(root, "index")
		if err := os.MkdirAll(indexDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		sqlitePath := filepath.Join(indexDir, "index.sqlite")
		db, err := sql.Open("sqlite", sqlitePath)
		if err != nil {
			t.Fatalf("open sqlite: %v", err)
		}
		statements := []string{
			"CREATE TABLE chunks (id INTEGER PRIMARY KEY, cacheKey TEXT, path TEXT, idx INTEGER, startLine INTEGER, endLine INTEGER, content TEXT)",
			"CREATE TABLE chunk_tags (id INTEGER PRIMARY KEY, tag TEXT, chunkId INTEGER)",
			"INSERT INTO chunks VALUES (1, 'k', 'a.ts', 0, 1, 2, 'x')",
			"INSERT INTO chunks VALUES (2, 'k', 'a.ts', 0, 1, 2, 'x')",
			"INSERT INTO chunk_tags VALUES (1, 't', 1)",
			"INSERT INTO chunk_tags VALUES (2, 't', 999)",
		}
		for _, statement := range statements {
			if _, err := db.Exec(statement); err != nil {
				t.Fatalf("exec %q: %v", statement, err)
			}
		}
		if err := db.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		before, err := os.Stat(sqlitePath)
		if err != nil {
			t.Fatalf("stat: %v", err)
		}

		report := CollectDoctorReport(root, now)
		if !report.Index.Present {
			t.Fatal("index.present = false, want true")
		}
		if report.Index.Tables["chunks"] != 2 {
			t.Errorf("tables.chunks = %d, want 2", report.Index.Tables["chunks"])
		}
		if report.Index.OrphanEstimate == nil ||
			report.Index.OrphanEstimate.DanglingChunkTags != 1 ||
			report.Index.OrphanEstimate.DuplicateChunks != 1 {
			t.Errorf("orphanEstimate = %+v, want {1,1}", report.Index.OrphanEstimate)
		}
		after, err := os.Stat(sqlitePath)
		if err != nil {
			t.Fatalf("stat after: %v", err)
		}
		if !after.ModTime().Equal(before.ModTime()) {
			t.Errorf("mtime changed: %v -> %v", before.ModTime(), after.ModTime())
		}
		foundOrphaned := false
		for _, recommendation := range report.Recommendations {
			if strings.Contains(recommendation, "orphaned") {
				foundOrphaned = true
			}
		}
		if !foundOrphaned {
			t.Errorf("recommendations = %v, want one mentioning orphaned", report.Recommendations)
		}
	})

	t.Run("a corrupt index database degrades to sizes plus a note", func(t *testing.T) {
		root := t.TempDir()
		now := doctorTestNow()
		writeDoctorFile(t, filepath.Join(root, "index", "index.sqlite"), "not a database")
		report := CollectDoctorReport(root, now)
		if !report.Index.Present {
			t.Error("index.present = false, want true")
		}
		if report.Index.SQLiteBytes <= 0 {
			t.Errorf("sqliteBytes = %d, want > 0", report.Index.SQLiteBytes)
		}
		if !strings.Contains(report.Index.Note, "not readable") {
			t.Errorf("note = %q, want it to mention not readable", report.Index.Note)
		}
		if err := os.RemoveAll(root); err != nil {
			t.Errorf("remove root: %v", err)
		}
	})

	t.Run("formatBytes picks readable units", func(t *testing.T) {
		cases := map[int64]string{
			512:                    "512 B",
			2048:                   "2 KiB",
			50 * 1024 * 1024:       "50 MiB",
			2 * 1024 * 1024 * 1024: "2 GiB",
		}
		for bytes, want := range cases {
			if got := FormatBytes(bytes); got != want {
				t.Errorf("FormatBytes(%d) = %q, want %q", bytes, got, want)
			}
		}
	})

	t.Run("--clean does not promise expired attachments it cannot delete", func(t *testing.T) {
		root := t.TempDir()
		now := doctorTestNow()
		expired := filepath.Join(root, "attachments", "expired.png")
		writeDoctorFile(t, expired, strings.Repeat("x", 10))
		when := time.UnixMilli(now - 100*doctorTestDay)
		if err := os.Chtimes(expired, when, when); err != nil {
			t.Fatalf("chtimes: %v", err)
		}
		lines := []string{}
		outcome, err := DoctorCommand(DoctorOptions{
			Root:  root,
			Now:   now,
			Clean: true,
			Yes:   true,
			Write: func(text string) { lines = append(lines, text) },
		})
		if err != nil {
			t.Fatalf("doctor: %v", err)
		}
		output := strings.Join(lines, "\n")
		if outcome.Cleaned {
			t.Error("cleaned = true, want false")
		}
		if !strings.Contains(output, "Nothing to clean") {
			t.Errorf("output = %q, want Nothing to clean", output)
		}
		if strings.Contains(output, "expired file(s)") {
			t.Errorf("output = %q, must not promise expired attachments", output)
		}
		if _, err := os.Stat(expired); err != nil {
			t.Errorf("expired attachment removed: %v", err)
		}
	})
}
