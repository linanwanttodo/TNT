// 把 core/indexing 的真实索引实现接到 RetrievalService 的钩子上：
// 全文检索、向量检索与后台构建都走同一个 SQLite 索引库。
package retrieval

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	_ "github.com/linanwanttodo/TNT/internal/core/indexing/chunk"
)

type indexingBackend struct {
	idx *indexing.CodebaseIndexer
}

func (b *indexingBackend) WaitInit(ctx context.Context) {
	b.idx.WaitInit()
}

func (b *indexingBackend) RefreshCodebaseIndex(ctx context.Context, dirs []string, options UpdateOptions) error {
	b.idx.RefreshCodebaseIndex(ctx, dirs, options.MaxFiles)
	return nil
}

func (b *indexingBackend) RefreshFile(ctx context.Context, file string, dirs []string) error {
	return b.idx.RefreshFile(ctx, file, dirs)
}

func (b *indexingBackend) IsRefreshing() bool { return b.idx.IsRefreshing() }

func (b *indexingBackend) CurrentIndexingState() IndexingState {
	state := b.idx.CurrentIndexingState()
	return IndexingState{Status: state.Status, Desc: state.Desc, Progress: state.Progress}
}

type indexingVectorIndex struct {
	idx *indexing.LanceDbIndex
}

func (v *indexingVectorIndex) Retrieve(ctx context.Context, query string, n int, tags []core.BranchAndDir) ([]core.Chunk, error) {
	return v.idx.Retrieve(ctx, query, n, tags, "")
}

func init() {
	NewCodebaseIndexerHook = func(ide core.IDE, configHandler *config.ConfigHandler) CodebaseIndexer {
		return &indexingBackend{idx: indexing.NewCodebaseIndexer(configHandler, ide, nil, false)}
	}
	SqliteQueryHook = func(ctx context.Context, query string, params []any) ([]map[string]any, error) {
		db, err := indexing.SqliteDb.Get(ctx)
		if err != nil {
			return nil, err
		}
		rows, err := db.QueryContext(ctx, query, params...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		columns, err := rows.Columns()
		if err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for rows.Next() {
			values := make([]any, len(columns))
			targets := make([]any, len(columns))
			for i := range values {
				targets[i] = &values[i]
			}
			if err := rows.Scan(targets...); err != nil {
				return nil, err
			}
			row := make(map[string]any, len(columns))
			for i, column := range columns {
				row[column] = values[i]
			}
			out = append(out, row)
		}
		return out, rows.Err()
	}
	FullTextRetrieveHook = func(ctx context.Context, dir, branch, query string, n int) ([]core.Chunk, error) {
		idx := indexing.NewFullTextSearchCodebaseIndex()
		threshold := 0.0
		return idx.Retrieve(ctx, indexing.RetrieveConfig{
			Tags:          []core.BranchAndDir{{Directory: dir, Branch: branch}},
			Text:          query,
			N:             n,
			BM25Threshold: &threshold,
		})
	}
	CreateVectorIndexHook = func(ctx context.Context, embedModel core.ILLM, readFile func(string) (string, error)) (VectorIndex, error) {
		idx, err := indexing.CreateLanceDbIndex(indexing.NewLLMEmbeddingsProvider(embedModel), readFile)
		if err != nil || idx == nil {
			return nil, err
		}
		return &indexingVectorIndex{idx: idx}, nil
	}
}
