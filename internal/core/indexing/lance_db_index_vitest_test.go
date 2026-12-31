// 测试：向量索引写入后能按主题检索到最近的分块。
//
// 来源：core/indexing/LanceDbIndex.vitest.ts
package indexing_test

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	_ "github.com/linanwanttodo/TNT/internal/core/indexing/chunk"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// fakeLanceTable 是内存向量表，按欧氏距离返回最近的行。
type fakeLanceTable struct {
	rows []map[string]any
}

func (t *fakeLanceTable) Add(rows []map[string]any) error {
	t.rows = append(t.rows, rows...)
	return nil
}

func (t *fakeLanceTable) Delete(filter string) error {
	kept := []map[string]any{}
	for _, row := range t.rows {
		if fmt.Sprintf("cachekey = '%s' AND path = '%s'", row["cachekey"], row["path"]) == filter {
			continue
		}
		kept = append(kept, row)
	}
	t.rows = kept
	return nil
}

func toFloats(v any) []float64 {
	switch vec := v.(type) {
	case []float64:
		return vec
	case []any:
		out := make([]float64, len(vec))
		for i, item := range vec {
			out[i], _ = item.(float64)
		}
		return out
	}
	return nil
}

func (t *fakeLanceTable) Search(vector []float64, n int, directory string) ([]map[string]any, error) {
	results := []map[string]any{}
	for _, row := range t.rows {
		vec := toFloats(row["vector"])
		distance := 0.0
		for i := 0; i < len(vector) && i < len(vec); i++ {
			d := vector[i] - vec[i]
			distance += d * d
		}
		copied := map[string]any{}
		for k, v := range row {
			copied[k] = v
		}
		copied["_distance"] = math.Sqrt(distance)
		results = append(results, copied)
	}
	// 简单按距离排序。
	for i := 0; i < len(results); i++ {
		for j := i + 1; j < len(results); j++ {
			if results[j]["_distance"].(float64) < results[i]["_distance"].(float64) {
				results[i], results[j] = results[j], results[i]
			}
		}
	}
	return results, nil
}

type fakeLanceConnection struct {
	tables map[string]*fakeLanceTable
}

func (c *fakeLanceConnection) TableNames() ([]string, error) {
	names := []string{}
	for name := range c.tables {
		names = append(names, name)
	}
	return names, nil
}

func (c *fakeLanceConnection) OpenTable(name string) (indexing.LanceDBTable, error) {
	table, ok := c.tables[name]
	if !ok {
		return nil, fmt.Errorf("table not found: %s", name)
	}
	return table, nil
}

func (c *fakeLanceConnection) CreateTable(name string, rows []map[string]any) (indexing.LanceDBTable, error) {
	table := &fakeLanceTable{rows: append([]map[string]any{}, rows...)}
	// 深拷贝 vector 便于 JSON 往返。
	for _, row := range table.rows {
		data, _ := json.Marshal(row["vector"])
		var decoded []any
		_ = json.Unmarshal(data, &decoded)
		row["vector"] = decoded
	}
	c.tables[name] = table
	return table, nil
}

type fakeProvider struct{}

func (fakeProvider) EmbeddingID() string        { return "test:topic-vector" }
func (fakeProvider) MaxEmbeddingChunkSize() int { return 100 }
func (fakeProvider) Embed(_ context.Context, texts []string) ([][]float64, error) {
	out := make([][]float64, len(texts))
	for i, text := range texts {
		vector := []float64{0, 0, 0, 0}
		if contains(text, "alpha") {
			vector[0] = 1
		}
		if contains(text, "beta") {
			vector[1] = 1
		}
		out[i] = vector
	}
	return out, nil
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestLanceDbIndexNearestChunk(t *testing.T) {
	workspace := t.TempDir()
	alphaFile := filepath.Join(workspace, "alpha.ts")
	betaFile := filepath.Join(workspace, "beta.ts")
	if err := os.WriteFile(alphaFile, []byte("export const alphaTopic = 'alpha alpha alpha';\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(betaFile, []byte("export const betaTopic = 'beta beta beta';\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })

	conn := &fakeLanceConnection{tables: map[string]*fakeLanceTable{}}
	indexing.RegisterLanceDBBackend(func(string) (indexing.LanceDBConnection, error) { return conn, nil })
	t.Cleanup(func() { indexing.RegisterLanceDBBackend(nil) })

	idx, err := indexing.CreateLanceDbIndex(fakeProvider{}, func(filepath string) (string, error) {
		data, err := os.ReadFile(util.LocalPathOrUriToPath(filepath))
		return string(data), err
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if idx == nil {
		t.Fatal("expected non-nil index")
	}
	tag := core.IndexTag{
		BranchAndDir: core.BranchAndDir{Branch: "main", Directory: util.LocalPathToUri(workspace)},
		ArtifactID:   idx.ArtifactID(),
	}
	items := []indexing.PathAndCacheKey{
		{Path: util.LocalPathToUri(alphaFile), CacheKey: "cache-alpha.ts"},
		{Path: util.LocalPathToUri(betaFile), CacheKey: "cache-beta.ts"},
	}
	ctx := context.Background()
	for update := range idx.Update(ctx, tag, indexing.RefreshIndexResults{Compute: items}, func(context.Context, []indexing.PathAndCacheKey, indexing.IndexResultType) error { return nil }, nil) {
		if update.Status == "error" {
			t.Fatalf("update error: %s", update.Desc)
		}
	}

	t.Logf("tables=%v rows=%v", len(conn.tables), func() int {
		for _, tb := range conn.tables {
			return len(tb.rows)
		}
		return -1
	}())
	alphaHits, err := idx.Retrieve(ctx, "alphaTopic", 1, []core.BranchAndDir{tag.BranchAndDir}, "")
	if err != nil {
		t.Fatalf("retrieve alpha: %v", err)
	}
	if len(alphaHits) == 0 || alphaHits[0].Filepath != util.LocalPathToUri(alphaFile) {
		t.Fatalf("alpha hits: %+v", alphaHits)
	}
	betaHits, err := idx.Retrieve(ctx, "betaTopic", 1, []core.BranchAndDir{tag.BranchAndDir}, "")
	if err != nil {
		t.Fatalf("retrieve beta: %v", err)
	}
	if len(betaHits) == 0 || betaHits[0].Filepath != util.LocalPathToUri(betaFile) {
		t.Fatalf("beta hits: %+v", betaHits)
	}
}
