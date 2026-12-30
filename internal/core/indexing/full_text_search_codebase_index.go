// 全文检索索引：用 sqlite fts5 trigram 建索引并按 BM25 排序检索分块。
//
// 来源：core/indexing/FullTextSearchCodebaseIndex.ts
package indexing

import (
	"context"
	"database/sql"
	"fmt"
	"math"
	"regexp"
	"sort"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

var questionMarkRe = regexp.MustCompile(`\?`)

// RetrieveConfig 是全文检索参数。
type RetrieveConfig struct {
	Tags          []core.BranchAndDir
	Text          string
	N             int
	Directory     string
	FilterPaths   []string
	BM25Threshold *float64
}

// FullTextSearchCodebaseIndex 是全文检索索引器。
type FullTextSearchCodebaseIndex struct {
	pathWeightMultiplier float64
}

// NewFullTextSearchCodebaseIndex 创建全文检索索引器。
func NewFullTextSearchCodebaseIndex() *FullTextSearchCodebaseIndex {
	return &FullTextSearchCodebaseIndex{pathWeightMultiplier: 10.0}
}

// ArtifactID 返回索引器标识。
func (f *FullTextSearchCodebaseIndex) ArtifactID() string { return "sqliteFts" }

// RelativeExpectedTime 返回相对耗时权重。
func (f *FullTextSearchCodebaseIndex) RelativeExpectedTime() float64 { return 0.2 }

func (f *FullTextSearchCodebaseIndex) createTables(ctx context.Context, db *sql.DB) error {
	if _, err := execInCtx(ctx, db, `CREATE VIRTUAL TABLE IF NOT EXISTS fts USING fts5(
        path,
        content,
        tokenize = 'trigram'
    )`); err != nil {
		return err
	}
	_, err := execInCtx(ctx, db, `CREATE TABLE IF NOT EXISTS fts_metadata (
        id INTEGER PRIMARY KEY,
        path TEXT NOT NULL,
        cacheKey TEXT NOT NULL,
        chunkId INTEGER NOT NULL,
        FOREIGN KEY (chunkId) REFERENCES chunks (id),
        FOREIGN KEY (id) REFERENCES fts (rowid)
    )`)
	return err
}

// Update 按标签更新全文索引。
func (f *FullTextSearchCodebaseIndex) Update(
	ctx context.Context,
	tag core.IndexTag,
	results RefreshIndexResults,
	markComplete MarkCompleteCallback,
	repoName *string,
) <-chan core.IndexingProgressUpdate {
	return runIndexUpdate(ctx, func(ctx context.Context, emit func(core.IndexingProgressUpdate)) error {
		db, err := SqliteDb.Get(ctx)
		if err != nil {
			return err
		}
		if err := f.createTables(ctx, db); err != nil {
			return err
		}

		const updateBatchSize = 200
		for start := 0; start < len(results.Compute); start += updateBatchSize {
			end := start + updateBatchSize
			if end > len(results.Compute) {
				end = len(results.Compute)
			}
			batch := results.Compute[start:end]
			err := RunInTransaction(ctx, db, func(ctx context.Context) error {
				type chunkRow struct {
					id      int64
					content string
				}
				for _, item := range batch {
					rows, err := queryInCtx(ctx, db, "SELECT id, content FROM chunks WHERE path = ? AND cacheKey = ?", item.Path, item.CacheKey)
					if err != nil {
						return err
					}
					chunks := []chunkRow{}
					for rows.Next() {
						var row chunkRow
						if err := rows.Scan(&row.id, &row.content); err != nil {
							rows.Close()
							return err
						}
						chunks = append(chunks, row)
					}
					rows.Close()

					for _, chunk := range chunks {
						res, err := execInCtx(ctx, db,
							"INSERT INTO fts (path, content) VALUES (?, ?)",
							item.Path, chunk.content,
						)
						if err != nil {
							return err
						}
						lastID, _ := res.LastInsertId()
						if _, err := execInCtx(ctx, db, `INSERT INTO fts_metadata (id, path, cacheKey, chunkId)
             VALUES (?, ?, ?, ?)
             ON CONFLICT(id) DO UPDATE SET
             path = excluded.path,
             cacheKey = excluded.cacheKey,
             chunkId = excluded.chunkId`,
							lastID, item.Path, item.CacheKey, chunk.id); err != nil {
							return err
						}
					}
				}
				return markComplete(ctx, batch, IndexResultTypeCompute)
			})
			if err != nil {
				return err
			}
			for i := start; i < end; i++ {
				emit(core.IndexingProgressUpdate{
					Progress: float64(i) / float64(len(results.Compute)),
					Desc:     "Indexing " + util.GetURIPathBasename(results.Compute[i].Path),
					Status:   "indexing",
				})
			}
		}

		if len(results.AddTag) > 0 {
			if err := markComplete(ctx, results.AddTag, IndexResultTypeAddTag); err != nil {
				return err
			}
		}
		if len(results.RemoveTag) > 0 {
			if err := markComplete(ctx, results.RemoveTag, IndexResultTypeRemoveTag); err != nil {
				return err
			}
		}

		for start := 0; start < len(results.Del); start += updateBatchSize {
			end := start + updateBatchSize
			if end > len(results.Del) {
				end = len(results.Del)
			}
			batch := results.Del[start:end]
			err := RunInTransaction(ctx, db, func(ctx context.Context) error {
				for _, item := range batch {
					if _, err := execInCtx(ctx, db, `
          DELETE FROM fts WHERE rowid IN (
            SELECT id FROM fts_metadata WHERE path = ? AND cacheKey = ?
          )`, item.Path, item.CacheKey); err != nil {
						return err
					}
					if _, err := execInCtx(ctx, db, "DELETE FROM fts_metadata WHERE path = ? AND cacheKey = ?", item.Path, item.CacheKey); err != nil {
						return err
					}
				}
				return markComplete(ctx, batch, IndexResultTypeDelete)
			})
			if err != nil {
				return err
			}
		}
		return nil
	})
}

// FTSHit 是全文命中：BM25Rank 为 sqlite bm25() 原始分，越小越相关。
type FTSHit struct {
	Chunk    core.Chunk
	BM25Rank float64
}

// Retrieve 按 BM25 检索分块。
func (f *FullTextSearchCodebaseIndex) Retrieve(ctx context.Context, config RetrieveConfig) ([]core.Chunk, error) {
	hits, err := f.RetrieveScored(ctx, config)
	if err != nil {
		return nil, err
	}
	chunks := make([]core.Chunk, len(hits))
	for i, hit := range hits {
		chunks[i] = hit.Chunk
	}
	return chunks, nil
}

// RetrieveScored 按 BM25 检索分块并返回原始 BM25 分，结果按相关度从高到低排序。
func (f *FullTextSearchCodebaseIndex) RetrieveScored(ctx context.Context, config RetrieveConfig) ([]FTSHit, error) {
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, err
	}
	query := f.buildRetrieveQuery(config)
	parameters := f.getRetrieveQueryParameters(config)

	rows, err := queryInCtx(ctx, db, query, parameters...)
	if err != nil {
		return nil, err
	}
	threshold := util.RetrievalParams.Bm25Threshold
	if config.BM25Threshold != nil {
		threshold = *config.BM25Threshold
	}
	rankByChunk := map[int64]float64{}
	ids := []int64{}
	for rows.Next() {
		var chunkID int64
		var path string
		var content sql.NullString
		var rank float64
		if err := rows.Scan(&chunkID, &path, &content, &rank); err != nil {
			rows.Close()
			return nil, err
		}
		if rank <= threshold {
			if _, seen := rankByChunk[chunkID]; !seen {
				ids = append(ids, chunkID)
			}
			rankByChunk[chunkID] = rank
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if len(ids) == 0 {
		return []FTSHit{}, nil
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	chunkRows, err := queryInCtx(ctx, db,
		fmt.Sprintf("SELECT id, path, idx, startLine, endLine, content, cacheKey FROM chunks WHERE id IN (%s)", placeholdersFor(len(ids))),
		args...)
	if err != nil {
		return nil, err
	}
	defer chunkRows.Close()
	byID := map[int64]core.Chunk{}
	for chunkRows.Next() {
		var id int64
		var path, content, cacheKey string
		var idx, startLine, endLine int
		if err := chunkRows.Scan(&id, &path, &idx, &startLine, &endLine, &content, &cacheKey); err != nil {
			return nil, err
		}
		byID[id] = core.Chunk{
			ChunkWithoutID: core.ChunkWithoutID{Content: content, StartLine: startLine, EndLine: endLine},
			Digest:         cacheKey,
			Filepath:       path,
			Index:          idx,
		}
	}
	if err := chunkRows.Err(); err != nil {
		return nil, err
	}
	hits := make([]FTSHit, 0, len(byID))
	for id, rank := range rankByChunk {
		chunk, ok := byID[id]
		if !ok {
			continue
		}
		hits = append(hits, FTSHit{Chunk: chunk, BM25Rank: rank})
	}
	// bm25() 越小越相关；同分时按文件路径与行号保持稳定顺序。
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].BM25Rank != hits[j].BM25Rank {
			return hits[i].BM25Rank < hits[j].BM25Rank
		}
		if hits[i].Chunk.Filepath != hits[j].Chunk.Filepath {
			return hits[i].Chunk.Filepath < hits[j].Chunk.Filepath
		}
		return hits[i].Chunk.StartLine < hits[j].Chunk.StartLine
	})
	return hits, nil
}

func (f *FullTextSearchCodebaseIndex) buildTagFilter(tags []core.BranchAndDir) string {
	tagStrings := f.convertTags(tags)
	return fmt.Sprintf("AND chunk_tags.tag IN (%s)", placeholdersFor(len(tagStrings)))
}

func (f *FullTextSearchCodebaseIndex) buildPathFilter(filterPaths []string) string {
	if len(filterPaths) == 0 {
		return ""
	}
	return fmt.Sprintf("AND fts_metadata.path IN (%s)", placeholdersFor(len(filterPaths)))
}

func (f *FullTextSearchCodebaseIndex) buildRetrieveQuery(config RetrieveConfig) string {
	return fmt.Sprintf(`
      SELECT fts_metadata.chunkId, fts_metadata.path, fts.content, rank
      FROM fts
      JOIN fts_metadata ON fts.rowid = fts_metadata.id
      JOIN chunk_tags ON fts_metadata.chunkId = chunk_tags.chunkId
      WHERE fts MATCH ?
      %s
      %s
      ORDER BY bm25(fts, %v)
      LIMIT ?
    `, f.buildTagFilter(config.Tags), f.buildPathFilter(config.FilterPaths), f.pathWeightMultiplier)
}

func (f *FullTextSearchCodebaseIndex) getRetrieveQueryParameters(config RetrieveConfig) []any {
	tagStrings := f.convertTags(config.Tags)
	params := []any{questionMarkRe.ReplaceAllString(config.Text, "")}
	for _, t := range tagStrings {
		params = append(params, t)
	}
	for _, p := range config.FilterPaths {
		params = append(params, p)
	}
	params = append(params, int(math.Ceil(float64(config.N))))
	return params
}

func (f *FullTextSearchCodebaseIndex) convertTags(tags []core.BranchAndDir) []string {
	out := make([]string, len(tags))
	for i, tag := range tags {
		out[i] = TagToString(core.IndexTag{BranchAndDir: tag, ArtifactID: ChunkCodebaseIndexArtifactID})
	}
	return out
}

// 避免与 chunk 包循环引用：artifactId 常量与 ChunkCodebaseIndex 保持一致。
const ChunkCodebaseIndexArtifactID = "chunks"
