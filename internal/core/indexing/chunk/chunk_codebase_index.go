// 分块索引：把文件切成分块并写入 chunks / chunk_tags 表。
//
// 来源：core/indexing/chunk/ChunkCodebaseIndex.ts
package chunk

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

func init() {
	indexing.RegisterChunkIndexFactory(func(readFile func(string) (string, error), maxChunkSize int) indexing.CodebaseIndex {
		return NewChunkCodebaseIndex(readFile, maxChunkSize)
	})
	indexing.RegisterChunkHelpers(
		func(ctx context.Context, filepath, contents string, maxChunkSize int, digest string) []core.Chunk {
			out := []core.Chunk{}
			for c := range ChunkDocument(ctx, ChunkDocumentParam{
				Filepath:     filepath,
				Contents:     contents,
				MaxChunkSize: maxChunkSize,
				Digest:       digest,
			}) {
				out = append(out, c)
			}
			return out
		},
		ShouldChunk,
		func(contents string, maxChunkSize int) []core.ChunkWithoutID {
			out := []core.ChunkWithoutID{}
			for c := range BasicChunker(contents, maxChunkSize) {
				out = append(out, c)
			}
			return out
		},
	)
}

// ChunkCodebaseIndex 是分块索引器。
type ChunkCodebaseIndex struct {
	readFile     func(filepath string) (string, error)
	maxChunkSize int
}

// NewChunkCodebaseIndex 创建分块索引器。
func NewChunkCodebaseIndex(readFile func(filepath string) (string, error), maxChunkSize int) *ChunkCodebaseIndex {
	return &ChunkCodebaseIndex{readFile: readFile, maxChunkSize: maxChunkSize}
}

// ArtifactID 返回索引器标识。
func (c *ChunkCodebaseIndex) ArtifactID() string { return "chunks" }

// RelativeExpectedTime 返回相对耗时权重。
func (c *ChunkCodebaseIndex) RelativeExpectedTime() float64 { return 1 }

func createChunkTables(ctx context.Context, db *sql.DB) error {
	if err := execSQL(ctx, db, `CREATE TABLE IF NOT EXISTS chunks (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      cacheKey TEXT NOT NULL,
      path TEXT NOT NULL,
      idx INTEGER NOT NULL,
      startLine INTEGER NOT NULL,
      endLine INTEGER NOT NULL,
      content TEXT NOT NULL
    )`); err != nil {
		return err
	}
	return execSQL(ctx, db, `CREATE TABLE IF NOT EXISTS chunk_tags (
        id INTEGER PRIMARY KEY AUTOINCREMENT,
        tag TEXT NOT NULL,
        chunkId INTEGER NOT NULL,
        FOREIGN KEY (chunkId) REFERENCES chunks (id),
        UNIQUE (tag, chunkId)
    )`)
}

// Update 按标签更新分块索引。
func (c *ChunkCodebaseIndex) Update(
	ctx context.Context,
	tag core.IndexTag,
	results indexing.RefreshIndexResults,
	markComplete indexing.MarkCompleteCallback,
	repoName *string,
) <-chan core.IndexingProgressUpdate {
	return indexing.RunUpdate(ctx, func(ctx context.Context, emit func(core.IndexingProgressUpdate)) error {
		db, err := indexing.SqliteDb.Get(ctx)
		if err != nil {
			return err
		}
		if err := createChunkTables(ctx, db); err != nil {
			return err
		}
		tagString := indexing.TagToString(tag)
		accumulatedProgress := 0.0

		if len(results.Compute) > 0 {
			filepathStr := results.Compute[0].Path
			folderName := filepath.Base(filepath.Dir(filepathStr))
			emit(core.IndexingProgressUpdate{
				Desc:     fmt.Sprintf("Chunking files in %s", folderName),
				Status:   "indexing",
				Progress: accumulatedProgress,
			})
			chunks, err := c.computeChunks(ctx, results.Compute)
			if err != nil {
				return err
			}
			err = indexing.RunInTransaction(ctx, db, func(ctx context.Context) error {
				if err := c.insertChunks(ctx, db, tagString, chunks); err != nil {
					return err
				}
				return markComplete(ctx, results.Compute, indexing.IndexResultTypeCompute)
			})
			if err != nil {
				return err
			}
		}

		for _, item := range results.AddTag {
			err := indexing.RunInTransaction(ctx, db, func(ctx context.Context) error {
				if _, execErr := indexing.ExecInCtx(ctx, db, `
            INSERT INTO chunk_tags (chunkId, tag)
            SELECT id, ? FROM chunks
            WHERE cacheKey = ?
          `, tagString, item.CacheKey); execErr != nil && !containsUniqueConstraint(execErr) {
					return execErr
				}
				return markComplete(ctx, []indexing.PathAndCacheKey{item}, indexing.IndexResultTypeAddTag)
			})
			if err != nil {
				return err
			}
			accumulatedProgress += 1 / float64(len(results.AddTag)) / 4
			emit(core.IndexingProgressUpdate{
				Progress: accumulatedProgress,
				Desc:     "Adding " + util.GetURIPathBasename(item.Path),
				Status:   "indexing",
			})
		}

		for _, item := range results.RemoveTag {
			err := indexing.RunInTransaction(ctx, db, func(ctx context.Context) error {
				if _, execErr := indexing.ExecInCtx(ctx, db, `
          DELETE FROM chunk_tags
          WHERE tag = ?
            AND chunkId IN (
              SELECT id FROM chunks
              WHERE cacheKey = ? AND path = ?
            )
        `, tagString, item.CacheKey, item.Path); execErr != nil {
					return execErr
				}
				return markComplete(ctx, []indexing.PathAndCacheKey{item}, indexing.IndexResultTypeRemoveTag)
			})
			if err != nil {
				return err
			}
			accumulatedProgress += 1 / float64(len(results.RemoveTag)) / 4
			emit(core.IndexingProgressUpdate{
				Progress: accumulatedProgress,
				Desc:     "Removing " + util.GetURIPathBasename(item.Path),
				Status:   "indexing",
			})
		}

		for _, item := range results.Del {
			err := indexing.RunInTransaction(ctx, db, func(ctx context.Context) error {
				ids, err := selectChunkIDs(ctx, db, "SELECT id FROM chunks WHERE cacheKey = ? AND path = ?", item.CacheKey, item.Path)
				if err != nil {
					return err
				}
				if len(ids) > 0 {
					placeholders := indexing.PlaceholdersFor(len(ids))
					args := make([]any, len(ids))
					for i, id := range ids {
						args[i] = id
					}
					if _, err := indexing.ExecInCtx(ctx, db, fmt.Sprintf("DELETE FROM chunk_tags WHERE chunkId IN (%s)", placeholders), args...); err != nil {
						return err
					}
					// FTS 表存在时一并清理其行，覆盖已不再建该索引的配置遗留。
					if exists, err := tableExists(ctx, db, "fts_metadata"); err != nil {
						return err
					} else if exists {
						if ftsExists, err := tableExists(ctx, db, "fts"); err != nil {
							return err
						} else if ftsExists {
							if _, err := indexing.ExecInCtx(ctx, db, fmt.Sprintf(`DELETE FROM fts WHERE rowid IN (
                   SELECT id FROM fts_metadata
                   WHERE chunkId IN (%s)
                 )`, placeholders), args...); err != nil {
								return err
							}
						}
						if _, err := indexing.ExecInCtx(ctx, db, fmt.Sprintf("DELETE FROM fts_metadata WHERE chunkId IN (%s)", placeholders), args...); err != nil {
							return err
						}
					}
					if _, err := indexing.ExecInCtx(ctx, db, fmt.Sprintf("DELETE FROM chunks WHERE id IN (%s)", placeholders), args...); err != nil {
						return err
					}
				}
				return markComplete(ctx, []indexing.PathAndCacheKey{item}, indexing.IndexResultTypeDelete)
			})
			if err != nil {
				return err
			}
			accumulatedProgress += 1 / float64(len(results.Del)) / 4
			emit(core.IndexingProgressUpdate{
				Progress: accumulatedProgress,
				Desc:     "Removing " + util.GetURIPathBasename(item.Path),
				Status:   "indexing",
			})
		}
		return nil
	})
}

func containsUniqueConstraint(err error) bool {
	return err != nil && stringContains(err.Error(), "UNIQUE constraint")
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func (c *ChunkCodebaseIndex) packToChunks(ctx context.Context, pack indexing.PathAndCacheKey) ([]core.Chunk, error) {
	contents, err := c.readFile(pack.Path)
	if err != nil {
		return nil, err
	}
	if !ShouldChunk(pack.Path, contents) {
		return []core.Chunk{}, nil
	}
	chunks := []core.Chunk{}
	for c := range ChunkDocument(ctx, ChunkDocumentParam{
		Filepath:     pack.Path,
		Contents:     contents,
		MaxChunkSize: c.maxChunkSize,
		Digest:       pack.CacheKey,
	}) {
		chunks = append(chunks, c)
	}
	return chunks, nil
}

func (c *ChunkCodebaseIndex) computeChunks(ctx context.Context, paths []indexing.PathAndCacheKey) ([]core.Chunk, error) {
	chunks := []core.Chunk{}
	for _, p := range paths {
		list, err := c.packToChunks(ctx, p)
		if err != nil {
			return nil, err
		}
		chunks = append(chunks, list...)
	}
	return chunks, nil
}

func tableExists(ctx context.Context, db *sql.DB, table string) (bool, error) {
	row := indexing.QueryRowInCtx(ctx, db,
		"SELECT name FROM sqlite_master WHERE type IN ('table', 'view') AND name = ?", table)
	var name string
	if err := row.Scan(&name); err != nil {
		if err == sql.ErrNoRows {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func (c *ChunkCodebaseIndex) insertChunks(ctx context.Context, db *sql.DB, tagString string, chunks []core.Chunk) error {
	return indexing.RunInTransaction(ctx, db, func(ctx context.Context) error {
		for _, c := range chunks {
			res, err := indexing.ExecInCtx(ctx, db,
				"INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, ?, ?, ?, ?)",
				c.Digest, c.Filepath, c.Index, c.StartLine, c.EndLine, c.Content,
			)
			if err != nil {
				return err
			}
			lastID, _ := res.LastInsertId()
			if _, err := indexing.ExecInCtx(ctx, db, "INSERT INTO chunk_tags (chunkId, tag) VALUES (?, ?)", lastID, tagString); err != nil {
				return err
			}
		}
		return nil
	})
}

func execSQL(ctx context.Context, db *sql.DB, query string, args ...any) error {
	_, err := indexing.ExecInCtx(ctx, db, query, args...)
	return err
}

func selectChunkIDs(ctx context.Context, db *sql.DB, query string, args ...any) ([]int64, error) {
	rows, err := indexing.QueryInCtx(ctx, db, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}
