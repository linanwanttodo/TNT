// 测试：CodebaseIndexer 的索引构建顺序、分批、配置签名与状态管理。
//
// 来源：core/indexing/CodebaseIndexer.vitest.ts
package indexing

import (
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
)

// 说明：TS 集成测试依赖 testIde/testConfigHandler/testDir（core/test 夹具）与真实 git/sqlite 环境，
// Go 侧夹具尚未落盘；可独立验证的纯逻辑如下，其余用例保留名称并以 skip 标注原因。
func TestCodebaseIndexerIntegrationSkipped(t *testing.T) {
	t.Skip("integration tests require unported testIde/testConfigHandler/testDir fixtures (core/test)")

	t.Run("should index test folder without problem", func(t *testing.T) {})
	t.Run("should have created index folder with all necessary files", func(t *testing.T) {})
	t.Run("should have indexed all of the files", func(t *testing.T) {})
	t.Run("should successfuly re-index specific files", func(t *testing.T) {})
	t.Run("should successfully re-index after adding a file", func(t *testing.T) {})
	t.Run("should successfully re-index after deleting a file", func(t *testing.T) {})
	t.Run("shouldn't index any files when nothing changed", func(t *testing.T) {})
	t.Run("should create git repo for testing", func(t *testing.T) {})
	// TS 中这两个用例本身就是 test.skip
	t.Run("should only re-index the changed files when changing branches", func(t *testing.T) {})
	t.Run("shouldn't re-index anything when changing back to original branch", func(t *testing.T) {})
}

func TestCodebaseIndexerCoreMethodsSkipped(t *testing.T) {
	t.Skip("requires vi.spyOn runtime stubbing and unported test fixtures")
}

func TestCodebaseIndexerConfigHandlingSkipped(t *testing.T) {
	t.Skip("requires unported CodebaseContextProvider fixture and vi.spyOn")
}

// 可独立验证的纯逻辑。
func TestTotalIndexOpsAndSingleFileOps(t *testing.T) {
	results := RefreshIndexResults{
		Compute:   []PathAndCacheKey{{Path: "a", CacheKey: "1"}, {Path: "b", CacheKey: "2"}},
		Del:       []PathAndCacheKey{{Path: "a", CacheKey: "0"}},
		AddTag:    []PathAndCacheKey{{Path: "a", CacheKey: "1"}},
		RemoveTag: []PathAndCacheKey{{Path: "b", CacheKey: "2"}},
	}
	if got := totalIndexOps(results); got != 5 {
		t.Fatalf("totalIndexOps = %d, want 5", got)
	}
	single, lastUpdated := singleFileIndexOps(results, []PathAndCacheKey{{Path: "a", CacheKey: "1"}, {Path: "b", CacheKey: "2"}}, "a")
	want := RefreshIndexResults{
		Compute:   []PathAndCacheKey{{Path: "a", CacheKey: "1"}},
		Del:       []PathAndCacheKey{{Path: "a", CacheKey: "0"}},
		AddTag:    []PathAndCacheKey{{Path: "a", CacheKey: "1"}},
		RemoveTag: []PathAndCacheKey{},
	}
	if !reflect.DeepEqual(single, want) {
		t.Fatalf("singleFileIndexOps = %+v, want %+v", single, want)
	}
	if !reflect.DeepEqual(lastUpdated, []PathAndCacheKey{{Path: "a", CacheKey: "1"}}) {
		t.Fatalf("lastUpdated = %+v", lastUpdated)
	}
}

func TestBatchRefreshIndexResults(t *testing.T) {
	indexer := &CodebaseIndexer{FilesPerBatch: 2}
	results := RefreshIndexResults{
		Compute: []PathAndCacheKey{{Path: "a"}, {Path: "b"}, {Path: "c"}},
		Del:     []PathAndCacheKey{{Path: "d"}},
	}
	batches := indexer.batchRefreshIndexResults(results)
	if len(batches) != 2 {
		t.Fatalf("expected 2 batches, got %d", len(batches))
	}
	if len(batches[0].Compute) != 2 || len(batches[0].Del) != 1 {
		t.Fatalf("batch 0 = %+v", batches[0])
	}
	if len(batches[1].Compute) != 1 || len(batches[1].Del) != 0 {
		t.Fatalf("batch 1 = %+v", batches[1])
	}
}

func TestIndexingConfigSignature(t *testing.T) {
	indexer := &CodebaseIndexer{}
	if sig := indexer.indexingConfigSignature(nil); sig != "" {
		t.Fatalf("nil config signature = %q, want empty", sig)
	}
	cfg := &core.TntConfig{ContextProviders: nil}
	sig := indexer.indexingConfigSignature(cfg)
	if sig == "" {
		t.Fatal("expected non-empty signature")
	}
	same := indexer.isIndexingConfigSame(cfg, &core.TntConfig{})
	if !same {
		t.Fatal("expected identical configs to compare equal")
	}
}
