// 测试：全文与向量检索按 BM25/余弦权重合并、降级路径、BM25 阈值与增量重新分块。
package indexing_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/indexing/chunk"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type hybridProvider struct{}

func (hybridProvider) EmbeddingID() string        { return "test:hybrid-vector" }
func (hybridProvider) MaxEmbeddingChunkSize() int { return 500 }
func (hybridProvider) Embed(_ context.Context, texts []string) ([][]float64, error) {
	out := make([][]float64, len(texts))
	for i, text := range texts {
		switch {
		case strings.Contains(text, "beta"), strings.TrimSpace(text) == "alpha":
			out[i] = []float64{1, 0}
		default:
			out[i] = []float64{0, 1}
		}
	}
	return out, nil
}

type hybridCorpus struct {
	workspace string
	dirURI    string
	alphaPath string
	betaPath  string
	fts       *indexing.FullTextSearchCodebaseIndex
	vector    *indexing.LanceDbIndex
}

func seedHybridCorpus(t *testing.T) hybridCorpus {
	t.Helper()
	ctx := context.Background()
	workspace := t.TempDir()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })

	alphaFile := filepath.Join(workspace, "alpha.ts")
	betaFile := filepath.Join(workspace, "beta.ts")
	alphaContent := "export const alphaOne = 'alpha alpha alpha alpha alpha';\n"
	betaContent := "export const alphaBeta = 'alpha beta beta beta beta';\n"
	if err := os.WriteFile(alphaFile, []byte(alphaContent), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(betaFile, []byte(betaContent), 0o644); err != nil {
		t.Fatal(err)
	}
	alphaURI := util.LocalPathToUri(alphaFile)
	betaURI := util.LocalPathToUri(betaFile)
	dirURI := util.LocalPathToUri(workspace)

	db, err := indexing.SqliteDb.Get(ctx)
	if err != nil {
		t.Fatalf("sqlite: %v", err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS chunks (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      cacheKey TEXT NOT NULL,
      path TEXT NOT NULL,
      idx INTEGER NOT NULL,
      startLine INTEGER NOT NULL,
      endLine INTEGER NOT NULL,
      content TEXT NOT NULL
    )`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS chunk_tags (
      id INTEGER PRIMARY KEY AUTOINCREMENT,
      tag TEXT NOT NULL,
      chunkId INTEGER NOT NULL,
      UNIQUE (tag, chunkId)
    )`); err != nil {
		t.Fatal(err)
	}
	tag := core.IndexTag{
		BranchAndDir: core.BranchAndDir{Directory: dirURI, Branch: "main"},
		ArtifactID:   "chunks",
	}
	chunkTag := indexing.TagToString(tag)
	insertChunk := func(path, cacheKey, content string) {
		res, err := db.ExecContext(ctx,
			"INSERT INTO chunks (cacheKey, path, idx, startLine, endLine, content) VALUES (?, ?, 0, 1, 2, ?)",
			cacheKey, path, content)
		if err != nil {
			t.Fatal(err)
		}
		id, _ := res.LastInsertId()
		if _, err := db.ExecContext(ctx, "INSERT INTO chunk_tags (tag, chunkId) VALUES (?, ?)", chunkTag, id); err != nil {
			t.Fatal(err)
		}
	}
	insertChunk(alphaURI, "cache-alpha", alphaContent)
	insertChunk(betaURI, "cache-beta", betaContent)

	fts := indexing.NewFullTextSearchCodebaseIndex()
	markComplete := func(context.Context, []indexing.PathAndCacheKey, indexing.IndexResultType) error {
		return nil
	}
	items := []indexing.PathAndCacheKey{
		{Path: alphaURI, CacheKey: "cache-alpha"},
		{Path: betaURI, CacheKey: "cache-beta"},
	}
	ftsTag := core.IndexTag{
		BranchAndDir: core.BranchAndDir{Directory: dirURI, Branch: "main"},
		ArtifactID:   fts.ArtifactID(),
	}
	for range fts.Update(ctx, ftsTag, indexing.RefreshIndexResults{Compute: items}, markComplete, nil) {
	}

	vector, err := indexing.CreateLanceDbIndex(hybridProvider{}, func(filepath string) (string, error) {
		data, err := os.ReadFile(util.LocalPathOrUriToPath(filepath))
		return string(data), err
	})
	if err != nil {
		t.Fatalf("create vector index: %v", err)
	}
	if vector == nil {
		t.Fatal("expected sqlite-backed vector index")
	}
	vectorTag := core.IndexTag{
		BranchAndDir: core.BranchAndDir{Directory: dirURI, Branch: "main"},
		ArtifactID:   vector.ArtifactID(),
	}
	for range vector.Update(ctx, vectorTag, indexing.RefreshIndexResults{Compute: items}, markComplete, nil) {
	}

	return hybridCorpus{
		workspace: workspace,
		dirURI:    dirURI,
		alphaPath: alphaURI,
		betaPath:  betaURI,
		fts:       fts,
		vector:    vector,
	}
}

func (c hybridCorpus) searchConfig() indexing.RetrieveConfig {
	threshold := 100.0
	return indexing.RetrieveConfig{
		Tags:          []core.BranchAndDir{{Directory: c.dirURI, Branch: "main"}},
		Text:          "alpha",
		N:             5,
		BM25Threshold: &threshold,
	}
}

func TestHybridSearchWeightsRankBM25AndCosine(t *testing.T) {
	corpus := seedHybridCorpus(t)
	ctx := context.Background()

	bm25Heavy := &indexing.HybridSearcher{
		FullText: corpus.fts,
		Vector:   corpus.vector,
		Weights:  indexing.SearchWeights{BM25: 1, Cosine: 0},
	}
	result, err := bm25Heavy.Search(ctx, corpus.searchConfig())
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if result.FTSOnly {
		t.Fatalf("expected hybrid results, degraded: %s", result.DegradedReason)
	}
	if len(result.Hits) < 2 {
		t.Fatalf("hits = %d, want >= 2", len(result.Hits))
	}
	if result.Hits[0].Chunk.Filepath != corpus.alphaPath {
		t.Fatalf("BM25-heavy first hit = %s, want %s", result.Hits[0].Chunk.Filepath, corpus.alphaPath)
	}
	if result.Hits[0].BM25Score < result.Hits[len(result.Hits)-1].BM25Score {
		t.Fatalf("BM25 scores not ordered: %+v", result.Hits)
	}

	cosineHeavy := &indexing.HybridSearcher{
		FullText: corpus.fts,
		Vector:   corpus.vector,
		Weights:  indexing.SearchWeights{BM25: 0, Cosine: 1},
	}
	result, err = cosineHeavy.Search(ctx, corpus.searchConfig())
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if result.Hits[0].Chunk.Filepath != corpus.betaPath {
		t.Fatalf("cosine-heavy first hit = %s, want %s", result.Hits[0].Chunk.Filepath, corpus.betaPath)
	}
	if result.Hits[0].CosineScore < result.Hits[len(result.Hits)-1].CosineScore {
		t.Fatalf("cosine scores not ordered: %+v", result.Hits)
	}
	for _, hit := range result.Hits {
		if hit.BM25Score > 0 && hit.CosineScore > 0 {
			want := 0.6*hit.BM25Score + 0.4*hit.CosineScore
			if hit.Score > want+1e-9 {
				t.Fatalf("unexpected fused score %v", hit.Score)
			}
		}
	}
}

func TestHybridSearchDegradesToFTSWithoutVectorIndex(t *testing.T) {
	corpus := seedHybridCorpus(t)
	ctx := context.Background()
	searcher := &indexing.HybridSearcher{FullText: corpus.fts}
	result, err := searcher.Search(ctx, corpus.searchConfig())
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if !result.FTSOnly {
		t.Fatal("expected FTS-only degradation without vector index")
	}
	if result.DegradedReason == "" {
		t.Fatal("expected degradation reason")
	}
	if len(result.Hits) == 0 || result.Hits[0].Chunk.Filepath != corpus.alphaPath {
		t.Fatalf("FTS fallback hits = %+v", result.Hits)
	}
	for _, hit := range result.Hits {
		if hit.CosineScore != 0 {
			t.Fatalf("expected zero cosine score when degraded, got %v", hit.CosineScore)
		}
	}
}

func TestFullTextSearchBM25ThresholdAndOrder(t *testing.T) {
	corpus := seedHybridCorpus(t)
	ctx := context.Background()

	strict := -1e9
	hits, err := corpus.fts.RetrieveScored(ctx, indexing.RetrieveConfig{
		Tags:          []core.BranchAndDir{{Directory: corpus.dirURI, Branch: "main"}},
		Text:          "alpha",
		N:             5,
		BM25Threshold: &strict,
	})
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if len(hits) != 0 {
		t.Fatalf("strict threshold hits = %d, want 0", len(hits))
	}

	cfg := corpus.searchConfig()
	hits, err = corpus.fts.RetrieveScored(ctx, cfg)
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if len(hits) < 2 {
		t.Fatalf("hits = %d, want >= 2", len(hits))
	}
	if hits[0].BM25Rank > hits[len(hits)-1].BM25Rank {
		t.Fatalf("BM25 ranks not ascending: %+v", hits)
	}
	if hits[0].Chunk.Filepath != corpus.alphaPath {
		t.Fatalf("best BM25 hit = %s, want %s", hits[0].Chunk.Filepath, corpus.alphaPath)
	}

	threshold := hits[0].BM25Rank
	chunks, err := corpus.fts.Retrieve(ctx, indexing.RetrieveConfig{
		Tags:          []core.BranchAndDir{{Directory: corpus.dirURI, Branch: "main"}},
		Text:          "alpha",
		N:             5,
		BM25Threshold: &threshold,
	})
	if err != nil {
		t.Fatalf("retrieve: %v", err)
	}
	if len(chunks) != 1 {
		t.Fatalf("threshold-at-top hits = %d, want 1", len(chunks))
	}
}

func TestIncrementalRefreshRechunksStaleFile(t *testing.T) {
	ctx := context.Background()
	workspace := t.TempDir()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })

	file := filepath.Join(workspace, "stale.ts")
	uri := util.LocalPathToUri(file)
	readFile := func(p string) (string, error) {
		data, err := os.ReadFile(util.LocalPathOrUriToPath(p))
		return string(data), err
	}
	if err := os.WriteFile(file, []byte("export const staleMarker = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	chunkIndex := chunk.NewChunkCodebaseIndex(readFile, 500)
	tag := core.IndexTag{
		BranchAndDir: core.BranchAndDir{Directory: util.LocalPathToUri(workspace), Branch: "main"},
		ArtifactID:   chunkIndex.ArtifactID(),
	}

	apply := func(stats core.FileStatsMap) indexing.RefreshIndexResults {
		results, _, markComplete, err := indexing.GetComputeDeleteAddRemove(ctx, tag, stats, readFile, nil)
		if err != nil {
			t.Fatalf("diff: %v", err)
		}
		for progress := range chunkIndex.Update(ctx, tag, results, markComplete, nil) {
			if progress.Status == "error" {
				t.Fatalf("update error: %s", progress.Desc)
			}
		}
		return results
	}

	baseTime := time.Now().UnixMilli()
	oldContent := "export const staleMarker = 1;\n"
	first := apply(core.FileStatsMap{uri: {Size: int64(len(oldContent)), LastModified: baseTime}})
	if len(first.Compute) != 1 {
		t.Fatalf("initial compute = %+v, want 1 item", first.Compute)
	}
	oldCacheKey := first.Compute[0].CacheKey

	newContent := "export const freshMarker = 2;\n"
	if err := os.WriteFile(file, []byte(newContent), 0o644); err != nil {
		t.Fatal(err)
	}
	second := apply(core.FileStatsMap{uri: {Size: int64(len(newContent)), LastModified: baseTime + 60_000}})
	if len(second.Compute) != 1 {
		t.Fatalf("stale file compute = %+v, want 1 item", second.Compute)
	}
	if second.Compute[0].CacheKey == oldCacheKey {
		t.Fatal("content change must produce a new cache key and re-chunk the file")
	}
	foundDel := false
	for _, item := range second.Del {
		if item.CacheKey == oldCacheKey {
			foundDel = true
		}
	}
	if !foundDel {
		t.Fatalf("old version %s not queued for deletion: %+v", oldCacheKey, second.Del)
	}

	db, err := indexing.SqliteDb.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var oldCount, newCount int
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM chunks WHERE cacheKey = ?", oldCacheKey).Scan(&oldCount); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*) FROM chunks WHERE cacheKey = ?", second.Compute[0].CacheKey).Scan(&newCount); err != nil {
		t.Fatal(err)
	}
	if oldCount != 0 || newCount == 0 {
		t.Fatalf("chunks after refresh: old=%d new=%d", oldCount, newCount)
	}
	var content string
	if err := db.QueryRowContext(ctx, "SELECT content FROM chunks WHERE cacheKey = ?", second.Compute[0].CacheKey).Scan(&content); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(content, "freshMarker") {
		t.Fatalf("re-chunked content = %q", content)
	}
}
