// 测试用索引器：记录每个标签下被索引的文件路径，便于断言哪些文件进入了索引。
//
// 来源：core/indexing/TestCodebaseIndex.ts
package indexing

import (
	"context"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
)

// TestCodebaseIndex 是测试用索引器，维护 test_index 表。
type TestCodebaseIndex struct{}

// NewTestCodebaseIndex 创建测试用索引器。
func NewTestCodebaseIndex() *TestCodebaseIndex { return &TestCodebaseIndex{} }

// ArtifactID 返回索引器标识。
func (t *TestCodebaseIndex) ArtifactID() string { return "__test__" }

// RelativeExpectedTime 返回相对耗时权重。
func (t *TestCodebaseIndex) RelativeExpectedTime() float64 { return 0.1 }

// Update 记录 compute/addTag 路径，删除 del/removeTag 路径。
func (t *TestCodebaseIndex) Update(
	ctx context.Context,
	tag core.IndexTag,
	results RefreshIndexResults,
	markComplete MarkCompleteCallback,
	repoName *string,
) <-chan core.IndexingProgressUpdate {
	return RunUpdate(ctx, func(ctx context.Context, emit func(core.IndexingProgressUpdate)) error {
		db, err := SqliteDb.Get(ctx)
		if err != nil {
			return err
		}
		if _, err := execInCtx(ctx, db, `CREATE TABLE IF NOT EXISTS test_index (
        id INTEGER PRIMARY KEY,
        path TEXT NOT NULL,
        branch TEXT NOT NULL,
        directory TEXT NOT NULL
    )`); err != nil {
			return err
		}
		for _, item := range append(append([]PathAndCacheKey{}, results.Compute...), results.AddTag...) {
			if _, err := execInCtx(ctx, db,
				"INSERT INTO test_index (path, branch, directory) VALUES (?, ?, ?)",
				item.Path, tag.Branch, tag.Directory,
			); err != nil {
				return err
			}
		}
		for _, item := range append(append([]PathAndCacheKey{}, results.Del...), results.RemoveTag...) {
			if _, err := execInCtx(ctx, db,
				"DELETE FROM test_index WHERE path = ? AND branch = ? AND directory = ?",
				item.Path, tag.Branch, tag.Directory,
			); err != nil {
				return err
			}
		}
		if err := markComplete(ctx, results.Compute, IndexResultTypeCompute); err != nil {
			return err
		}
		if err := markComplete(ctx, results.AddTag, IndexResultTypeAddTag); err != nil {
			return err
		}
		if err := markComplete(ctx, results.Del, IndexResultTypeDelete); err != nil {
			return err
		}
		return markComplete(ctx, results.RemoveTag, IndexResultTypeRemoveTag)
	})
}

// GetIndexedFilesForTags 返回指定标签集合下已索引的文件路径。
func (t *TestCodebaseIndex) GetIndexedFilesForTags(ctx context.Context, tags []core.IndexTag) ([]string, error) {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := execInCtx(ctx, db, `CREATE TABLE IF NOT EXISTS test_index (
        id INTEGER PRIMARY KEY,
        path TEXT NOT NULL,
        branch TEXT NOT NULL,
        directory TEXT NOT NULL
    )`); err != nil {
		return nil, err
	}
	if len(tags) == 0 {
		return []string{}, nil
	}
	placeholders := make([]string, len(tags))
	args := make([]any, 0, len(tags)*2)
	for i, tag := range tags {
		placeholders[i] = "(?, ?)"
		args = append(args, tag.Branch, tag.Directory)
	}
	rows, err := queryInCtx(ctx, db,
		fmt.Sprintf("SELECT path FROM test_index WHERE (branch, directory) IN (VALUES %s)", strings.Join(placeholders, ", ")),
		args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	paths := []string{}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return paths, nil
}

// ClearDatabase 清空 test_index 表。
func (t *TestCodebaseIndex) ClearDatabase(ctx context.Context) error {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return err
	}
	if _, err := execInCtx(ctx, db, `CREATE TABLE IF NOT EXISTS test_index (
        id INTEGER PRIMARY KEY,
        path TEXT NOT NULL,
        branch TEXT NOT NULL,
        directory TEXT NOT NULL
    )`); err != nil {
		return err
	}
	_, err = execInCtx(ctx, db, "DELETE FROM test_index")
	return err
}
