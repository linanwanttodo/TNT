// 向量索引：把分块向量写入向量表与 sqlite 缓存，并支持按标签近邻检索。
//
// 来源：core/indexing/LanceDbIndex.ts
package indexing

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// EmbeddingsProvider 是向量索引需要的最小 embedding 能力。
type EmbeddingsProvider interface {
	EmbeddingID() string
	MaxEmbeddingChunkSize() int
	Embed(ctx context.Context, chunks []string) ([][]float64, error)
}

// LLMEmbeddingsProvider 把 core.ILLM 适配为 EmbeddingsProvider。
type LLMEmbeddingsProvider struct {
	LLM core.ILLM
}

// NewLLMEmbeddingsProvider 包装 ILLM。
func NewLLMEmbeddingsProvider(llm core.ILLM) EmbeddingsProvider {
	return &LLMEmbeddingsProvider{LLM: llm}
}

func (p *LLMEmbeddingsProvider) EmbeddingID() string { return EmbeddingIDOf(p.LLM) }

func (p *LLMEmbeddingsProvider) MaxEmbeddingChunkSize() int {
	info := LLMEmbedModelInfo(p.LLM)
	if info == nil {
		return 0
	}
	return info.MaxEmbeddingChunkSize
}

func (p *LLMEmbeddingsProvider) Embed(ctx context.Context, chunks []string) ([][]float64, error) {
	return p.LLM.Embed(ctx, chunks)
}

// LanceDBTable 是向量表的最小操作集合。
type LanceDBTable interface {
	Add(rows []map[string]any) error
	Delete(filter string) error
	// Search 返回带 _distance 字段的行，按距离升序。
	Search(vector []float64, n int, directory string) ([]map[string]any, error)
}

// LanceDBConnection 是向量库连接的最小操作集合。
type LanceDBConnection interface {
	TableNames() ([]string, error)
	OpenTable(name string) (LanceDBTable, error)
	CreateTable(name string, rows []map[string]any) (LanceDBTable, error)
}

// 原生 LanceDB 绑定可通过该钩子接入；未注册时使用 SQLite 向量表实现（见 sqlite_vector_store.go）。
var lanceConnectHook func(path string) (LanceDBConnection, error)

// RegisterLanceDBBackend 注册向量库连接工厂。
func RegisterLanceDBBackend(fn func(path string) (LanceDBConnection, error)) {
	lanceConnectHook = fn
}

func connectLanceDB(ctx context.Context) (LanceDBConnection, error) {
	if lanceConnectHook != nil {
		return lanceConnectHook(util.GetLanceDbPath())
	}
	db, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, err
	}
	return newSQLiteVectorStore(ctx, db), nil
}

// escapeSQL literal 转义单引号（LanceDB 过滤串不支持绑定参数）。
func escapeSQLLiteral(value string) string {
	return strings.ReplaceAll(value, "'", "''")
}

func lanceTableNameForTag(tag core.IndexTag) string { return LanceTableNameForTag(tag) }

type itemWithChunks struct {
	item   PathAndCacheKey
	chunks []core.Chunk
}

// LanceDbIndex 是向量索引器。
type LanceDbIndex struct {
	embeddingsProvider EmbeddingsProvider
	readFile           func(filepath string) (string, error)
}

// CreateLanceDbIndex 创建向量索引器；未注册原生后端时走 SQLite 向量表。
func CreateLanceDbIndex(embeddingsProvider EmbeddingsProvider, readFile func(filepath string) (string, error)) (*LanceDbIndex, error) {
	if embeddingsProvider == nil {
		return nil, nil
	}
	return &LanceDbIndex{embeddingsProvider: embeddingsProvider, readFile: readFile}, nil
}

// ArtifactID 返回带嵌入模型标识的索引器 id。
func (l *LanceDbIndex) ArtifactID() string {
	return "vectordb::" + l.embeddingsProvider.EmbeddingID()
}

// RelativeExpectedTime 返回相对耗时权重。
func (l *LanceDbIndex) RelativeExpectedTime() float64 { return 13 }

// TableNameForTag 返回标签对应的表名。
func (l *LanceDbIndex) TableNameForTag(tag core.IndexTag) string {
	return lanceTableNameForTag(tag)
}

func (l *LanceDbIndex) createSQLiteCacheTable(ctx context.Context, db *sql.DB) error {
	if _, err := execInCtx(ctx, db, `CREATE TABLE IF NOT EXISTS lance_db_cache (
        uuid TEXT PRIMARY KEY,
        cacheKey TEXT NOT NULL,
        path TEXT NOT NULL,
        artifact_id TEXT NOT NULL,
        vector TEXT NOT NULL,
        startLine INTEGER NOT NULL,
        endLine INTEGER NOT NULL,
        contents TEXT NOT NULL
    )`); err != nil {
		return err
	}
	return util.Migrate("lancedb_sqlite_artifact_id_column", func() error {
		rows, err := queryInCtx(ctx, db, "PRAGMA table_info(lance_db_cache)")
		if err != nil {
			return err
		}
		hasColumn := false
		for rows.Next() {
			var cid, notnull, pk int
			var name, ctype string
			var dflt sql.NullString
			if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				rows.Close()
				return err
			}
			if name == "artifact_id" {
				hasColumn = true
			}
		}
		rows.Close()
		if !hasColumn {
			_, err = execInCtx(ctx, db, "ALTER TABLE lance_db_cache ADD COLUMN artifact_id TEXT NOT NULL DEFAULT 'UNDEFINED'")
		}
		return err
	}, nil)
}

func (l *LanceDbIndex) collectChunks(ctx context.Context, items []PathAndCacheKey) ([]itemWithChunks, error) {
	chunkMap := []itemWithChunks{}
	for _, item := range items {
		contents, err := l.readFile(item.Path)
		if err != nil {
			continue
		}
		if shouldChunkHook == nil || !shouldChunkHook(item.Path, contents) {
			continue
		}
		chunks, err := l.getChunks(ctx, item, contents)
		if err != nil {
			continue
		}
		chunkMap = append(chunkMap, itemWithChunks{item: item, chunks: chunks})
	}
	return chunkMap, nil
}

func (l *LanceDbIndex) getChunks(ctx context.Context, item PathAndCacheKey, content string) ([]core.Chunk, error) {
	if l.embeddingsProvider == nil {
		return []core.Chunk{}, nil
	}
	if chunkDocumentHook == nil {
		return []core.Chunk{}, nil
	}
	chunks := chunkDocumentHook(ctx, item.Path, content, l.maxChunkSize(), item.CacheKey)
	for _, chunk := range chunks {
		if len(chunk.Content) == 0 {
			return nil, fmt.Errorf("did not chunk properly")
		}
	}
	return chunks, nil
}

func (l *LanceDbIndex) getEmbeddings(ctx context.Context, chunks []core.Chunk) ([][]float64, error) {
	if l.embeddingsProvider == nil {
		return [][]float64{}, nil
	}
	texts := make([]string, len(chunks))
	for i, c := range chunks {
		texts[i] = c.Content
	}
	embeddings, err := l.embeddingsProvider.Embed(ctx, texts)
	if err != nil {
		return nil, fmt.Errorf("Failed to generate embeddings for %d chunks with provider: %s: %w", len(chunks), l.embeddingsProvider.EmbeddingID(), err)
	}
	return embeddings, nil
}

func (l *LanceDbIndex) createLanceDbRows(chunkMap []itemWithChunks, embeddings [][]float64) []map[string]any {
	results := []map[string]any{}
	embeddingIndex := 0
	for _, entry := range chunkMap {
		for _, chunk := range entry.chunks {
			var vector []float64
			if embeddingIndex < len(embeddings) {
				vector = embeddings[embeddingIndex]
			}
			results = append(results, map[string]any{
				"path":      entry.item.Path,
				"cachekey":  entry.item.CacheKey,
				"uuid":      uuid.NewString(),
				"vector":    vector,
				"startLine": chunk.StartLine,
				"endLine":   chunk.EndLine,
				"contents":  chunk.Content,
			})
			embeddingIndex++
		}
	}
	return results
}

func (l *LanceDbIndex) computeRows(ctx context.Context, items []PathAndCacheKey) ([]map[string]any, error) {
	chunkMap, err := l.collectChunks(ctx, items)
	if err != nil {
		return nil, err
	}
	allChunks := []core.Chunk{}
	for _, entry := range chunkMap {
		allChunks = append(allChunks, entry.chunks...)
	}
	embeddings, err := l.getEmbeddings(ctx, allChunks)
	if err != nil {
		return nil, err
	}
	// 过滤掉缺失向量的分块。
	for i := len(embeddings) - 1; i >= 0; i-- {
		if i >= len(embeddings) || embeddings[i] != nil {
			continue
		}
		if i < len(allChunks) {
			chunk := allChunks[i]
			for mi := range chunkMap {
				if chunkMap[mi].item.Path != chunk.Filepath {
					continue
				}
				for ci := range chunkMap[mi].chunks {
					if chunkMap[mi].chunks[ci].Index == chunk.Index && chunkMap[mi].chunks[ci].Content == chunk.Content {
						chunkMap[mi].chunks = append(chunkMap[mi].chunks[:ci], chunkMap[mi].chunks[ci+1:]...)
						break
					}
				}
			}
		}
		embeddings = append(embeddings[:i], embeddings[i+1:]...)
	}
	return l.createLanceDbRows(chunkMap, embeddings), nil
}

func (l *LanceDbIndex) parseVector(vector string) ([]float64, error) {
	var parsed []float64
	if err := json.Unmarshal([]byte(vector), &parsed); err == nil {
		return parsed, nil
	}
	if err := json.Unmarshal([]byte("["+vector+"]"), &parsed); err == nil {
		return parsed, nil
	}
	return nil, fmt.Errorf("Failed to parse vector: %s", vector)
}

// Update 按标签写入向量并维护 sqlite 缓存。
func (l *LanceDbIndex) Update(
	ctx context.Context,
	tag core.IndexTag,
	results RefreshIndexResults,
	markComplete MarkCompleteCallback,
	repoName *string,
) <-chan core.IndexingProgressUpdate {
	return RunUpdate(ctx, func(ctx context.Context, emit func(core.IndexingProgressUpdate)) error {
		if l.embeddingsProvider == nil {
			return fmt.Errorf("LanceDB not initialized")
		}
		sqliteDb, err := SqliteDb.Get(ctx)
		if err != nil {
			return err
		}
		if err := l.createSQLiteCacheTable(ctx, sqliteDb); err != nil {
			return err
		}

		tableName := l.TableNameForTag(tag)
		lanceDb, err := connectLanceDB(ctx)
		if err != nil {
			return err
		}
		existingTables, err := lanceDb.TableNames()
		if err != nil {
			return err
		}
		hasTable := func(name string) bool {
			for _, n := range existingTables {
				if n == name {
					return true
				}
			}
			return false
		}

		var lanceTable LanceDBTable
		needToCreateLanceTable := !hasTable(tableName)

		addComputedRows := func(pathAndCacheKeys []PathAndCacheKey, computedRows []map[string]any) error {
			if lanceTable != nil {
				if len(computedRows) > 0 {
					if err := lanceTable.Add(computedRows); err != nil {
						return err
					}
				}
			} else if hasTable(tableName) {
				t, err := lanceDb.OpenTable(tableName)
				if err != nil {
					return err
				}
				lanceTable = t
				needToCreateLanceTable = false
				if len(computedRows) > 0 {
					if err := lanceTable.Add(computedRows); err != nil {
						return err
					}
				}
			} else if len(computedRows) > 0 {
				t, err := lanceDb.CreateTable(tableName, computedRows)
				if err != nil {
					return err
				}
				lanceTable = t
				needToCreateLanceTable = false
			}
			return markComplete(ctx, pathAndCacheKeys, IndexResultTypeCompute)
		}

		word := "file"
		if len(results.Compute) > 1 {
			word = "files"
		}
		emit(core.IndexingProgressUpdate{
			Progress: 0,
			Desc:     fmt.Sprintf("Computing embeddings for %d %s", len(results.Compute), word),
			Status:   "indexing",
		})

		dbRows, err := l.computeRows(ctx, results.Compute)
		if err != nil {
			return err
		}
		if err := l.insertRows(ctx, sqliteDb, dbRows); err != nil {
			return err
		}
		if err := addComputedRows(results.Compute, dbRows); err != nil {
			return err
		}
		accumulatedProgress := 0.0

		for _, item := range results.AddTag {
			rows, err := queryInCtx(ctx, sqliteDb,
				"SELECT uuid, startLine, endLine, contents, vector, path FROM lance_db_cache WHERE cacheKey = ? AND artifact_id = ?",
				item.CacheKey, l.ArtifactID())
			if err != nil {
				return err
			}
			lanceRows := []map[string]any{}
			for rows.Next() {
				var rowUUID, contents, vectorStr, cachedPath string
				var startLine, endLine int
				if err := rows.Scan(&rowUUID, &startLine, &endLine, &contents, &vectorStr, &cachedPath); err != nil {
					rows.Close()
					return err
				}
				vector, err := l.parseVector(vectorStr)
				if err != nil {
					continue
				}
				lanceRows = append(lanceRows, map[string]any{
					"path":      item.Path,
					"uuid":      rowUUID,
					"startLine": startLine,
					"endLine":   endLine,
					"contents":  contents,
					"cachekey":  item.CacheKey,
					"vector":    vector,
				})
			}
			rows.Close()

			if len(lanceRows) > 0 {
				if needToCreateLanceTable {
					t, err := lanceDb.CreateTable(tableName, lanceRows)
					if err != nil {
						return err
					}
					lanceTable = t
					needToCreateLanceTable = false
				} else if lanceTable == nil {
					t, err := lanceDb.OpenTable(tableName)
					if err != nil {
						return err
					}
					lanceTable = t
					if err := lanceTable.Add(lanceRows); err != nil {
						return err
					}
				} else if err := lanceTable.Add(lanceRows); err != nil {
					return err
				}
			}

			if err := markComplete(ctx, []PathAndCacheKey{item}, IndexResultTypeAddTag); err != nil {
				return err
			}
			accumulatedProgress += 1 / float64(len(results.AddTag)) / 3
			emit(core.IndexingProgressUpdate{
				Progress: accumulatedProgress,
				Desc:     "Indexing " + util.GetURIPathBasename(item.Path),
				Status:   "indexing",
			})
		}

		if !needToCreateLanceTable {
			toDel := append(append([]PathAndCacheKey{}, results.RemoveTag...), results.Del...)
			if lanceTable == nil {
				t, err := lanceDb.OpenTable(tableName)
				if err != nil {
					return err
				}
				lanceTable = t
			}
			for _, item := range toDel {
				if err := lanceTable.Delete(fmt.Sprintf("cachekey = '%s' AND path = '%s'", escapeSQLLiteral(item.CacheKey), escapeSQLLiteral(item.Path))); err != nil {
					return err
				}
				accumulatedProgress += 1 / float64(len(toDel)) / 3
				emit(core.IndexingProgressUpdate{
					Progress: accumulatedProgress,
					Desc:     "Stashing " + util.GetURIPathBasename(item.Path),
					Status:   "indexing",
				})
			}
		}

		if err := markComplete(ctx, results.RemoveTag, IndexResultTypeRemoveTag); err != nil {
			return err
		}

		err = RunInTransaction(ctx, sqliteDb, func(ctx context.Context) error {
			for _, item := range results.Del {
				if _, err := execInCtx(ctx, sqliteDb,
					"DELETE FROM lance_db_cache WHERE cacheKey = ? AND path = ? AND artifact_id = ?",
					item.CacheKey, item.Path, l.ArtifactID()); err != nil {
					return err
				}
			}
			return markComplete(ctx, results.Del, IndexResultTypeDelete)
		})
		if err != nil {
			return err
		}
		if len(results.Del) > 0 {
			accumulatedProgress += 1 / 3.0
			emit(core.IndexingProgressUpdate{
				Progress: accumulatedProgress,
				Desc:     "Removing " + util.GetURIPathBasename(results.Del[len(results.Del)-1].Path),
				Status:   "indexing",
			})
		}

		emit(core.IndexingProgressUpdate{Progress: 1, Desc: "Completed Calculating Embeddings", Status: "done"})
		return nil
	})
}

func (l *LanceDbIndex) retrieveForTag(
	ctx context.Context,
	tag core.IndexTag,
	n int,
	directory string,
	vector []float64,
	db LanceDBConnection,
) ([]map[string]any, error) {
	tableName := l.TableNameForTag(tag)
	tableNames, err := db.TableNames()
	if err != nil {
		return nil, err
	}
	found := false
	for _, name := range tableNames {
		if name == tableName {
			found = true
			break
		}
	}
	if !found {
		return []map[string]any{}, nil
	}
	table, err := db.OpenTable(tableName)
	if err != nil {
		return nil, err
	}
	results, err := table.Search(vector, n, directory)
	if err != nil {
		return nil, err
	}
	if len(results) > n {
		results = results[:n]
	}
	return results, nil
}

// VectorHit 是向量检索命中：Cosine 越大越相关。
type VectorHit struct {
	Chunk  core.Chunk
	Cosine float64
}

// Retrieve 按标签检索最近邻分块。
func (l *LanceDbIndex) Retrieve(ctx context.Context, query string, n int, tags []core.BranchAndDir, filterDirectory string) ([]core.Chunk, error) {
	hits, err := l.RetrieveScored(ctx, query, n, tags, filterDirectory)
	if err != nil {
		return nil, err
	}
	chunks := make([]core.Chunk, len(hits))
	for i, hit := range hits {
		chunks[i] = hit.Chunk
	}
	return chunks, nil
}

// RetrieveScored 按标签检索最近邻分块并返回余弦相似度。
func (l *LanceDbIndex) RetrieveScored(ctx context.Context, query string, n int, tags []core.BranchAndDir, filterDirectory string) ([]VectorHit, error) {
	if l.embeddingsProvider == nil {
		return []VectorHit{}, nil
	}
	maxChunkSize := l.maxChunkSize()
	queryChunks := []core.ChunkWithoutID{}
	if basicChunkerHook != nil {
		queryChunks = basicChunkerHook(query, maxChunkSize)
	}
	var vector []float64
	texts := make([]string, len(queryChunks))
	for i, c := range queryChunks {
		texts[i] = c.Content
	}
	embeddings, err := l.embeddingsProvider.Embed(ctx, texts)
	if err != nil || len(embeddings) == 0 {
		embeddings, err = l.embeddingsProvider.Embed(ctx, []string{query})
		if err != nil {
			return nil, err
		}
	}
	if len(embeddings) > 0 {
		vector = embeddings[0]
	}

	db, err := connectLanceDB(ctx)
	if err != nil {
		return nil, err
	}

	allResults := []map[string]any{}
	for _, tag := range tags {
		results, err := l.retrieveForTag(ctx, core.IndexTag{BranchAndDir: tag, ArtifactID: l.ArtifactID()}, n, filterDirectory, vector, db)
		if err != nil {
			return nil, err
		}
		allResults = append(allResults, results...)
	}
	distanceOf := func(row map[string]any) float64 {
		switch v := row["_distance"].(type) {
		case float64:
			return v
		case float32:
			return float64(v)
		case int:
			return float64(v)
		}
		return 0
	}
	sort.SliceStable(allResults, func(i, j int) bool { return distanceOf(allResults[i]) < distanceOf(allResults[j]) })
	if len(allResults) > n {
		allResults = allResults[:n]
	}

	sqliteDb, err := SqliteDb.Get(ctx)
	if err != nil {
		return nil, err
	}
	if len(allResults) == 0 {
		return []VectorHit{}, nil
	}
	uuids := make([]string, 0, len(allResults))
	distanceByUUID := make(map[string]float64, len(allResults))
	for _, row := range allResults {
		if s, ok := row["uuid"].(string); ok && s != "" {
			uuids = append(uuids, "'"+s+"'")
			distanceByUUID[s] = distanceOf(row)
		}
	}
	if len(uuids) == 0 {
		return []VectorHit{}, nil
	}
	rows, err := queryInCtx(ctx, sqliteDb,
		fmt.Sprintf("SELECT uuid, cacheKey, path, startLine, endLine, contents FROM lance_db_cache WHERE uuid in (%s)", strings.Join(uuids, ",")))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	// 保持近邻顺序：按 distance 升序给出命中。
	ordered := make([]VectorHit, 0, len(allResults))
	byUUID := map[string]core.Chunk{}
	for rows.Next() {
		var uuid, cacheKey, path, contents string
		var startLine, endLine int
		if err := rows.Scan(&uuid, &cacheKey, &path, &startLine, &endLine, &contents); err != nil {
			return nil, err
		}
		byUUID[uuid] = core.Chunk{
			ChunkWithoutID: core.ChunkWithoutID{Content: contents, StartLine: startLine, EndLine: endLine},
			Digest:         cacheKey,
			Filepath:       path,
			Index:          0,
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, row := range allResults {
		uuid, _ := row["uuid"].(string)
		chunk, ok := byUUID[uuid]
		if !ok {
			continue
		}
		ordered = append(ordered, VectorHit{Chunk: chunk, Cosine: 1 - distanceByUUID[uuid]})
	}
	return ordered, nil
}

func (l *LanceDbIndex) maxChunkSize() int {
	if l.embeddingsProvider != nil {
		if size := l.embeddingsProvider.MaxEmbeddingChunkSize(); size > 0 {
			return size
		}
	}
	return DefaultMaxEmbeddingChunkSize
}

func (l *LanceDbIndex) insertRows(ctx context.Context, db *sql.DB, rows []map[string]any) error {
	return RunInTransaction(ctx, db, func(ctx context.Context) error {
		for _, r := range rows {
			vectorJSON, _ := json.Marshal(r["vector"])
			if _, err := execInCtx(ctx, db,
				"INSERT INTO lance_db_cache (uuid, cacheKey, path, artifact_id, vector, startLine, endLine, contents) VALUES (?, ?, ?, ?, ?, ?, ?, ?)",
				r["uuid"], r["cachekey"], r["path"], l.ArtifactID(), string(vectorJSON), r["startLine"], r["endLine"], r["contents"],
			); err != nil {
				return err
			}
		}
		return nil
	})
}
