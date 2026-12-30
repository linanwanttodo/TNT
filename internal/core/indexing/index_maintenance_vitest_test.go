// 索引目录治理（TTL、大小上限、SQLite 清理、VACUUM 与周标记）测试。
// 来源：core/indexing/indexMaintenance.vitest.ts
package indexing

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"time"
)

const (
	maintNow int64 = 1_800_000_000_000
	maintDay int64 = 24 * 60 * 60 * 1000
)

func int64Ptr(v int64) *int64 { return &v }

func makeTable(t *testing.T, indexDir, name string, bytes int, mtimeMs int64) string {
	t.Helper()
	dir := filepath.Join(indexDir, "lancedb", name+".lance")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	file := filepath.Join(dir, "data.lance")
	if err := os.WriteFile(file, make([]byte, bytes), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
	when := time.UnixMilli(mtimeMs)
	if err := os.Chtimes(file, when, when); err != nil {
		t.Fatalf("chtimes file: %v", err)
	}
	if err := os.Chtimes(dir, when, when); err != nil {
		t.Fatalf("chtimes dir: %v", err)
	}
	return dir
}

func TestIndexMaintenanceDoesNotCreateMissingDir(t *testing.T) {
	ctx := context.Background()
	indexDir := t.TempDir()
	missing := filepath.Join(indexDir, "nope")
	report, err := RunIndexMaintenance(ctx, IndexMaintenanceOptions{IndexDir: missing, Now: maintNow})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if len(report.RemovedTables) != 0 {
		t.Errorf("removedTables = %v", report.RemovedTables)
	}
	if _, statErr := os.Stat(missing); !os.IsNotExist(statErr) {
		t.Error("maintenance created missing index dir")
	}
	ran, err := MaybeRunIndexMaintenance(ctx, missing, func(context.Context) (IndexMaintenanceOptions, error) {
		return IndexMaintenanceOptions{}, nil
	}, maintNow, 0, false)
	if err != nil {
		t.Fatalf("maybe: %v", err)
	}
	if ran != nil {
		t.Errorf("expected nil report, got %v", ran)
	}
	if _, statErr := os.Stat(missing); !os.IsNotExist(statErr) {
		t.Error("maybeRun created missing index dir")
	}
}

func TestIndexMaintenanceDeletesStaleTables(t *testing.T) {
	ctx := context.Background()
	indexDir := t.TempDir()
	stale := makeTable(t, indexDir, "stale-branch", 100, maintNow-31*maintDay)
	activeOld := makeTable(t, indexDir, "active", 100, maintNow-90*maintDay)
	recent := makeTable(t, indexDir, "recent", 100, maintNow-1*maintDay)
	docs := makeTable(t, indexDir, "docsOldModel", 100, maintNow-40*maintDay)

	report, err := RunIndexMaintenance(ctx, IndexMaintenanceOptions{
		IndexDir:               indexDir,
		Now:                    maintNow,
		ActiveTableNames:       []string{"active"},
		ProtectedTablePrefixes: []string{"docs"},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !reflect.DeepEqual(report.RemovedTables, []string{"stale-branch"}) {
		t.Errorf("removed = %v", report.RemovedTables)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("stale should be deleted")
	}
	for _, kept := range []string{activeOld, recent, docs} {
		if _, err := os.Stat(kept); err != nil {
			t.Errorf("%s should remain: %v", kept, err)
		}
	}
}

func TestIndexMaintenanceSizeCap(t *testing.T) {
	ctx := context.Background()
	indexDir := t.TempDir()
	makeTable(t, indexDir, "active", 1000, maintNow-1*maintDay)
	older := makeTable(t, indexDir, "older", 1000, maintNow-5*maintDay)
	newer := makeTable(t, indexDir, "newer", 1000, maintNow-2*maintDay)

	report, err := RunIndexMaintenance(ctx, IndexMaintenanceOptions{
		IndexDir:         indexDir,
		Now:              maintNow,
		MaxBytes:         int64Ptr(1500),
		ActiveTableNames: []string{"active"},
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if !reflect.DeepEqual(report.RemovedTables, []string{"older", "newer"}) {
		t.Errorf("removed = %v", report.RemovedTables)
	}
	if _, err := os.Stat(older); !os.IsNotExist(err) {
		t.Error("older should be deleted")
	}
	if _, err := os.Stat(newer); !os.IsNotExist(err) {
		t.Error("newer should be deleted")
	}
	if report.OverCap {
		t.Error("overCap should be false")
	}

	over, err := RunIndexMaintenance(ctx, IndexMaintenanceOptions{
		IndexDir:         indexDir,
		Now:              maintNow,
		MaxBytes:         int64Ptr(10),
		ActiveTableNames: []string{"active"},
	})
	if err != nil {
		t.Fatalf("run over: %v", err)
	}
	if len(over.RemovedTables) != 0 {
		t.Errorf("removed = %v", over.RemovedTables)
	}
	if !over.OverCap {
		t.Error("overCap should be true")
	}
}

func TestIndexMaintenanceCleansSqliteAndVacuums(t *testing.T) {
	ctx := context.Background()
	indexDir := t.TempDir()
	dbPath := filepath.Join(indexDir, "index.sqlite")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer db.Close()

	mustExec := func(query string) {
		t.Helper()
		if _, err := db.Exec(query); err != nil {
			t.Fatalf("exec %q: %v", query, err)
		}
	}
	mustExec("PRAGMA journal_mode=WAL;")
	mustExec(`CREATE TABLE tag_catalog (
        id INTEGER PRIMARY KEY AUTOINCREMENT, dir TEXT, branch TEXT,
        artifactId TEXT, path TEXT, cacheKey TEXT, lastUpdated INTEGER)`)
	mustExec(`CREATE TABLE global_cache (
        id INTEGER PRIMARY KEY AUTOINCREMENT, cacheKey TEXT, dir TEXT,
        branch TEXT, artifactId TEXT)`)
	mustExec(`CREATE TABLE chunks (
        id INTEGER PRIMARY KEY AUTOINCREMENT, cacheKey TEXT, path TEXT,
        idx INTEGER, startLine INTEGER, endLine INTEGER, content TEXT)`)
	mustExec(`CREATE TABLE chunk_tags (
        id INTEGER PRIMARY KEY AUTOINCREMENT, tag TEXT, chunkId INTEGER)`)
	mustExec(`CREATE VIRTUAL TABLE fts USING fts5(path, content, tokenize='trigram')`)
	mustExec(`CREATE TABLE fts_metadata (
        id INTEGER PRIMARY KEY, path TEXT, cacheKey TEXT, chunkId INTEGER)`)

	staleTag := TagToString(mockTagForMaint("/old/ws", "feature", "chunks"))
	activeTag := TagToString(mockTagForMaint("/ws", "main", "chunks"))
	if _, err := db.Exec("INSERT INTO tag_catalog (dir, branch, artifactId, path, cacheKey, lastUpdated) VALUES (?, ?, ?, ?, ?, ?)",
		"/old/ws", "feature", "chunks", "/old/ws/a.ts", "k1", maintNow-40*maintDay); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO tag_catalog (dir, branch, artifactId, path, cacheKey, lastUpdated) VALUES (?, ?, ?, ?, ?, ?)",
		"/ws", "main", "chunks", "/ws/a.ts", "k2", maintNow-40*maintDay); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO global_cache (cacheKey, dir, branch, artifactId) VALUES (?, ?, ?, ?)",
		"k1", "/old/ws", "feature", "chunks"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("INSERT INTO global_cache (cacheKey, dir, branch, artifactId) VALUES (?, ?, ?, ?)",
		"orphan", "/nowhere", "main", "chunks"); err != nil {
		t.Fatal(err)
	}

	insertChunk := func(cacheKey, content string) int64 {
		result, err := db.Exec("INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, 0, 0, 1, ?)",
			cacheKey, "/ws/"+cacheKey+".ts", content)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := result.LastInsertId()
		return id
	}
	staleChunk := insertChunk("k1", "stale content here")
	activeChunk := insertChunk("k2", "active content here")
	orphanChunk := insertChunk("k3", "orphan content here")
	db.Exec("INSERT INTO chunk_tags (tag, chunkId) VALUES (?, ?)", staleTag, staleChunk)
	db.Exec("INSERT INTO chunk_tags (tag, chunkId) VALUES (?, ?)", activeTag, activeChunk)
	for _, entry := range []struct {
		chunkID int64
		content string
	}{{staleChunk, "stale content here"}, {activeChunk, "active content here"}, {orphanChunk, "orphan content here"}} {
		result, err := db.Exec("INSERT INTO fts (path, content) VALUES (?, ?)", "/ws/a.ts", entry.content)
		if err != nil {
			t.Fatal(err)
		}
		ftsID, _ := result.LastInsertId()
		if _, err := db.Exec("INSERT INTO fts_metadata (id, path, cacheKey, chunkId) VALUES (?, ?, ?, ?)", ftsID, "/ws/a.ts", "k", entry.chunkID); err != nil {
			t.Fatal(err)
		}
	}
	mustExec(`INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content)
         SELECT 'bulk', '/ws/bulk.ts', 0, 0, 1, printf('%.*c', 4000, 'x')
         FROM (WITH RECURSIVE c(x) AS (SELECT 1 UNION ALL SELECT x+1 FROM c WHERE x < 200) SELECT x FROM c)`)
	mustExec("DELETE FROM chunks WHERE cacheKey = 'bulk'")

	report, err := RunIndexMaintenance(ctx, IndexMaintenanceOptions{
		IndexDir:     indexDir,
		Now:          maintNow,
		ActiveTags:   []ActiveTag{{Directory: "/ws", Branch: "main"}},
		DB:           db,
		LastVacuumAt: int64Ptr(maintNow - 8*maintDay),
	})
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if report.RemovedStaleTagPairs != 1 {
		t.Errorf("removedStaleTagPairs = %d, want 1", report.RemovedStaleTagPairs)
	}
	if !report.Vacuumed {
		t.Error("expected vacuum")
	}
	var remainingChunks []int64
	rows, _ := db.Query("SELECT id FROM chunks")
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		remainingChunks = append(remainingChunks, id)
	}
	rows.Close()
	if !reflect.DeepEqual(remainingChunks, []int64{activeChunk}) {
		t.Errorf("remaining chunks = %v, want [%d]", remainingChunks, activeChunk)
	}
	var remainingFts []int64
	rows, _ = db.Query("SELECT chunkId FROM fts_metadata")
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		remainingFts = append(remainingFts, id)
	}
	rows.Close()
	if !reflect.DeepEqual(remainingFts, []int64{activeChunk}) {
		t.Errorf("remaining fts = %v", remainingFts)
	}
	var catalogDirs []string
	rows, _ = db.Query("SELECT dir FROM tag_catalog")
	for rows.Next() {
		var dir string
		_ = rows.Scan(&dir)
		catalogDirs = append(catalogDirs, dir)
	}
	rows.Close()
	if !reflect.DeepEqual(catalogDirs, []string{"/ws"}) {
		t.Errorf("catalog dirs = %v", catalogDirs)
	}
	var globalCacheCount int
	_ = db.QueryRow("SELECT COUNT(*) FROM global_cache").Scan(&globalCacheCount)
	if globalCacheCount != 0 {
		t.Errorf("global_cache count = %d, want 0", globalCacheCount)
	}
	var freelist int
	_ = db.QueryRow("PRAGMA freelist_count").Scan(&freelist)
	if freelist != 0 {
		t.Errorf("freelist_count = %d, want 0", freelist)
	}
}

func mockTagForMaint(dir, branch, artifactID string) core.IndexTag {
	return core.IndexTag{BranchAndDir: core.BranchAndDir{Directory: dir, Branch: branch}, ArtifactID: artifactID}
}

func TestIndexMaintenanceWeeklyGate(t *testing.T) {
	ctx := context.Background()
	indexDir := t.TempDir()
	makeTable(t, indexDir, "stale", 10, maintNow-STALE_INDEX_TTL_MS-maintDay)
	prepareCalls := 0
	prepare := func(context.Context) (IndexMaintenanceOptions, error) {
		prepareCalls++
		return IndexMaintenanceOptions{}, nil
	}
	first, err := MaybeRunIndexMaintenance(ctx, indexDir, prepare, maintNow, 0, false)
	if err != nil || first == nil || !reflect.DeepEqual(first.RemovedTables, []string{"stale"}) {
		t.Fatalf("first = %v, err=%v", first, err)
	}
	if prepareCalls != 1 {
		t.Errorf("prepareCalls = %d", prepareCalls)
	}
	second, err := MaybeRunIndexMaintenance(ctx, indexDir, prepare, maintNow+maintDay, 0, false)
	if err != nil || second != nil {
		t.Fatalf("second = %v, err=%v", second, err)
	}
	if prepareCalls != 1 {
		t.Errorf("prepareCalls = %d after gate", prepareCalls)
	}
	third, err := MaybeRunIndexMaintenance(ctx, indexDir, prepare, maintNow+8*maintDay, 0, false)
	if err != nil || third == nil {
		t.Fatalf("third = %v, err=%v", third, err)
	}
	if prepareCalls != 2 {
		t.Errorf("prepareCalls = %d after second due", prepareCalls)
	}
}

func TestIndexMaintenanceForceBypassesGate(t *testing.T) {
	ctx := context.Background()
	indexDir := t.TempDir()
	makeTable(t, indexDir, "stale", 10, maintNow-STALE_INDEX_TTL_MS-maintDay)
	prepareCalls := 0
	prepare := func(context.Context) (IndexMaintenanceOptions, error) {
		prepareCalls++
		return IndexMaintenanceOptions{}, nil
	}
	if _, err := MaybeRunIndexMaintenance(ctx, indexDir, prepare, maintNow, 0, false); err != nil {
		t.Fatal(err)
	}
	forced, err := MaybeRunIndexMaintenance(ctx, indexDir, prepare, maintNow+maintDay, 0, true)
	if err != nil || forced == nil {
		t.Fatalf("forced = %v, err=%v", forced, err)
	}
	if prepareCalls != 2 {
		t.Errorf("prepareCalls = %d", prepareCalls)
	}
}

func TestResolveIndexLimits(t *testing.T) {
	if got := ResolveIndexMaxBytes(map[string]string{}); got != MAX_INDEX_BYTES {
		t.Errorf("default maxBytes = %d", got)
	}
	if got := ResolveIndexMaxBytes(map[string]string{"TNT_INDEX_MAX_BYTES": "12345"}); got != 12345 {
		t.Errorf("parsed maxBytes = %d", got)
	}
	if got := ResolveIndexMaxBytes(map[string]string{"TNT_INDEX_MAX_BYTES": "nope"}); got != MAX_INDEX_BYTES {
		t.Errorf("invalid maxBytes = %d", got)
	}
	dir := t.TempDir()
	if got, _ := MeasureIndexDirBytes(filepath.Join(dir, "missing")); got != 0 {
		t.Errorf("missing dir bytes = %d", got)
	}
	if err := os.WriteFile(filepath.Join(dir, "blob"), make([]byte, 100), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, _ := MeasureIndexDirBytes(dir); got != 100 {
		t.Errorf("dir bytes = %d, want 100", got)
	}
	if got := ResolveIndexTtlMs(map[string]string{}); got != STALE_INDEX_TTL_MS {
		t.Errorf("default ttl = %d", got)
	}
	if got := ResolveIndexTtlMs(map[string]string{"TNT_INDEX_TTL_DAYS": "7"}); got != 7*maintDay {
		t.Errorf("ttl 7 days = %d", got)
	}
}

func TestIndexMaintenanceTtlEnv(t *testing.T) {
	ctx := context.Background()
	t.Setenv("TNT_INDEX_TTL_DAYS", "1")
	indexDir := t.TempDir()
	stale := makeTable(t, indexDir, "abandoned-project", 100, maintNow-2*maintDay)
	recent := makeTable(t, indexDir, "recent-project", 100, maintNow-1*maintDay)
	report, err := RunIndexMaintenance(ctx, IndexMaintenanceOptions{IndexDir: indexDir, Now: maintNow})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(report.RemovedTables, []string{"abandoned-project"}) {
		t.Errorf("removed = %v", report.RemovedTables)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Error("stale should be deleted")
	}
	if _, err := os.Stat(recent); err != nil {
		t.Error("recent should remain")
	}
}

func TestIndexMaintenanceNeverDeletesSessions(t *testing.T) {
	ctx := context.Background()
	indexDir := t.TempDir()
	sessionsDir := indexDir + "-sessions"
	if err := os.MkdirAll(sessionsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sessionFile := filepath.Join(sessionsDir, "session-1.json")
	if err := os.WriteFile(sessionFile, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sessionsDir) })
	makeTable(t, indexDir, "abandoned-project", 100, maintNow-90*maintDay)
	if _, err := RunIndexMaintenance(ctx, IndexMaintenanceOptions{
		IndexDir: indexDir, Now: maintNow, TtlMs: int64Ptr(0), MaxBytes: int64Ptr(1),
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(sessionFile)
	if err != nil || string(data) != "{}" {
		t.Errorf("session file changed: %q err=%v", data, err)
	}
}
