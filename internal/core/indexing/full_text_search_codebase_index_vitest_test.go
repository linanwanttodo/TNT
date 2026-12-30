// 测试：FullTextSearchCodebaseIndex 的更新与删除行为。
//
// 来源：core/indexing/FullTextSearchCodebaseIndex.vitest.ts
package indexing

import (
	"context"
	"database/sql"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

func TestFullTextSearchCodebaseIndexUpdateSkipped(t *testing.T) {
	// TS describe.skip：需要共享 mock fixtures 与 vi.mock。
	t.Skip("TS suite is describe.skip and relies on vitest mock fixtures")
}

func TestFullTextSearchCodebaseIndexComputeDelete(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	t.Cleanup(func() { _ = SqliteDb.Close() })
	ctx := context.Background()

	db, err := SqliteDb.Get(ctx)
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	idx := NewFullTextSearchCodebaseIndex()
	tag := core.IndexTag{BranchAndDir: core.BranchAndDir{Directory: "/ws-fts-test", Branch: "main"}, ArtifactID: idx.ArtifactID()}
	item := PathAndCacheKey{Path: "file:///ws-fts-test/a.ts", CacheKey: "fts-test-key"}
	empty := RefreshIndexResults{Compute: []PathAndCacheKey{}, Del: []PathAndCacheKey{}, AddTag: []PathAndCacheKey{}, RemoveTag: []PathAndCacheKey{}}
	for range idx.Update(ctx, tag, empty, func(context.Context, []PathAndCacheKey, IndexResultType) error { return nil }, nil) {
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS chunks (
      id INTEGER PRIMARY KEY AUTOINCREMENT, cacheKey TEXT NOT NULL,
      path TEXT NOT NULL, idx INTEGER NOT NULL, startLine INTEGER NOT NULL,
      endLine INTEGER NOT NULL, content TEXT NOT NULL)`); err != nil {
		t.Fatalf("create chunks: %v", err)
	}
	for i := 0; i < 3; i++ {
		if _, err := db.ExecContext(ctx,
			"INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, ?, 0, 1, ?)",
			item.CacheKey, item.Path, i, "fts chunk content "+string(rune('0'+i))); err != nil {
			t.Fatalf("insert chunk: %v", err)
		}
	}

	var completedItems []PathAndCacheKey
	var completedType IndexResultType
	markComplete := func(_ context.Context, items []PathAndCacheKey, resultType IndexResultType) error {
		completedItems = items
		completedType = resultType
		return nil
	}
	for range idx.Update(ctx, tag, RefreshIndexResults{Compute: []PathAndCacheKey{item}, Del: []PathAndCacheKey{}, AddTag: []PathAndCacheKey{}, RemoveTag: []PathAndCacheKey{}}, markComplete, nil) {
	}

	metaCount := countRows(t, ctx, db, "SELECT COUNT(*) FROM fts_metadata WHERE cacheKey = ?", item.CacheKey)
	if metaCount != 3 {
		t.Fatalf("expected 3 fts_metadata rows, got %d", metaCount)
	}
	if len(completedItems) != 1 || completedItems[0] != item || completedType != IndexResultTypeCompute {
		t.Fatalf("markComplete called with %+v %s", completedItems, completedType)
	}

	for range idx.Update(ctx, tag, RefreshIndexResults{Compute: []PathAndCacheKey{}, Del: []PathAndCacheKey{item}, AddTag: []PathAndCacheKey{}, RemoveTag: []PathAndCacheKey{}}, markComplete, nil) {
	}
	if n := countRows(t, ctx, db, "SELECT COUNT(*) FROM fts_metadata WHERE cacheKey = ?", item.CacheKey); n != 0 {
		t.Fatalf("expected 0 fts_metadata rows, got %d", n)
	}
	if n := countRows(t, ctx, db, "SELECT COUNT(*) FROM fts WHERE path = ?", item.Path); n != 0 {
		t.Fatalf("expected 0 fts rows, got %d", n)
	}
	_, _ = db.ExecContext(ctx, "DELETE FROM chunks WHERE cacheKey = ?", item.CacheKey)
}

func countRows(t *testing.T, ctx context.Context, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var count int
	if err := db.QueryRowContext(ctx, query, args...).Scan(&count); err != nil {
		t.Fatalf("count query failed: %v", err)
	}
	return count
}
