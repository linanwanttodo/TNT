// 测试：ChunkCodebaseIndex 的更新与按路径删除（含 tags 与 FTS 清理）。
//
// 来源：core/indexing/chunk/ChunkCodebaseIndex.vitest.ts
package chunk

import (
	"context"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
)

func TestChunkCodebaseIndexUpdateSkipped(t *testing.T) {
	// TS 用例 it.skip：same processing order of results as update method。
	t.Skip("TS test is it.skip (relies on vi.useFakeTimers + shared mock fixtures)")
}

func TestChunkCodebaseIndexDeleteEveryChunk(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", dir)
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })
	ctx := context.Background()

	idx := NewChunkCodebaseIndex(func(string) (string, error) { return "", nil }, 1000)
	db, err := indexing.SqliteDb.Get(ctx)
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	tag := core.IndexTag{BranchAndDir: core.BranchAndDir{Directory: "/ws-delete-test", Branch: "main"}, ArtifactID: idx.ArtifactID()}
	for range idx.Update(ctx, tag, indexing.RefreshIndexResults{}, func(context.Context, []indexing.PathAndCacheKey, indexing.IndexResultType) error { return nil }, nil) {
	}

	if _, err := db.ExecContext(ctx, `CREATE VIRTUAL TABLE IF NOT EXISTS fts USING fts5(path, content, tokenize='trigram')`); err != nil {
		t.Fatalf("create fts: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS fts_metadata (
      id INTEGER PRIMARY KEY, path TEXT, cacheKey TEXT, chunkId INTEGER)`); err != nil {
		t.Fatalf("create fts_metadata: %v", err)
	}

	pathA := "file:///ws-delete-test/a.ts"
	pathB := "file:///ws-delete-test/b.ts"
	cacheKey := "delete-test-cache-key"
	insertChunk := func(path string, i int) int64 {
		res, err := db.ExecContext(ctx,
			"INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, ?, 0, 1, ?)",
			cacheKey, path, i, "content "+string(rune('0'+i))+" for "+path)
		if err != nil {
			t.Fatalf("insert chunk: %v", err)
		}
		lastID, _ := res.LastInsertId()
		if _, err := db.ExecContext(ctx, "INSERT INTO chunk_tags (chunkId, tag) VALUES (?, ?)", lastID, "delete-test-tag"); err != nil {
			t.Fatalf("insert chunk_tags: %v", err)
		}
		ftsRes, err := db.ExecContext(ctx, "INSERT INTO fts (path, content) VALUES (?, ?)", path, "content for "+path)
		if err != nil {
			t.Fatalf("insert fts: %v", err)
		}
		ftsID, _ := ftsRes.LastInsertId()
		if _, err := db.ExecContext(ctx, "INSERT INTO fts_metadata (id, path, cacheKey, chunkId) VALUES (?, ?, ?, ?)", ftsID, path, cacheKey, lastID); err != nil {
			t.Fatalf("insert fts_metadata: %v", err)
		}
		return lastID
	}
	insertChunk(pathA, 0)
	insertChunk(pathA, 1)
	insertChunk(pathA, 2)
	survivor := insertChunk(pathB, 0)

	var completedItems []indexing.PathAndCacheKey
	var completedType indexing.IndexResultType
	markComplete := func(_ context.Context, items []indexing.PathAndCacheKey, resultType indexing.IndexResultType) error {
		completedItems = items
		completedType = resultType
		return nil
	}
	for range idx.Update(ctx, tag, indexing.RefreshIndexResults{
		Del: []indexing.PathAndCacheKey{{Path: pathA, CacheKey: cacheKey}},
	}, markComplete, nil) {
	}

	remainingRows, err := db.QueryContext(ctx, "SELECT id, path FROM chunks WHERE cacheKey = ?", cacheKey)
	if err != nil {
		t.Fatalf("query chunks: %v", err)
	}
	type chunkRow struct {
		id   int64
		path string
	}
	remaining := []chunkRow{}
	for remainingRows.Next() {
		var r chunkRow
		if err := remainingRows.Scan(&r.id, &r.path); err != nil {
			t.Fatalf("scan: %v", err)
		}
		remaining = append(remaining, r)
	}
	remainingRows.Close()
	if !reflect.DeepEqual(remaining, []chunkRow{{id: survivor, path: pathB}}) {
		t.Fatalf("remaining chunks = %+v, want survivor %d at %s", remaining, survivor, pathB)
	}

	tagRows, err := db.QueryContext(ctx, "SELECT chunkId FROM chunk_tags WHERE tag = 'delete-test-tag'")
	if err != nil {
		t.Fatalf("query chunk_tags: %v", err)
	}
	chunkIDs := []int64{}
	for tagRows.Next() {
		var id int64
		if err := tagRows.Scan(&id); err != nil {
			t.Fatalf("scan tag: %v", err)
		}
		chunkIDs = append(chunkIDs, id)
	}
	tagRows.Close()
	if !reflect.DeepEqual(chunkIDs, []int64{survivor}) {
		t.Fatalf("chunk tags = %v, want [%d]", chunkIDs, survivor)
	}

	ftsRows, err := db.QueryContext(ctx, "SELECT chunkId FROM fts_metadata WHERE cacheKey = ?", cacheKey)
	if err != nil {
		t.Fatalf("query fts_metadata: %v", err)
	}
	ftsChunkIDs := []int64{}
	for ftsRows.Next() {
		var id int64
		if err := ftsRows.Scan(&id); err != nil {
			t.Fatalf("scan fts: %v", err)
		}
		ftsChunkIDs = append(ftsChunkIDs, id)
	}
	ftsRows.Close()
	if !reflect.DeepEqual(ftsChunkIDs, []int64{survivor}) {
		t.Fatalf("fts metadata = %v, want [%d]", ftsChunkIDs, survivor)
	}

	if len(completedItems) != 1 || completedItems[0].Path != pathA || completedType != indexing.IndexResultTypeDelete {
		t.Fatalf("markComplete called with %+v %s, want pathA/Delete", completedItems, completedType)
	}

	_, _ = db.ExecContext(ctx, "DELETE FROM chunk_tags WHERE chunkId = ?", survivor)
	_, _ = db.ExecContext(ctx, "DELETE FROM fts_metadata WHERE chunkId = ?", survivor)
	_, _ = db.ExecContext(ctx, "DELETE FROM chunks WHERE id = ?", survivor)
}
