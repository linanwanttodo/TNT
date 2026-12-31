// 索引失配对账单测：进程外改了文件能查出新内容、进程外删了文件就不再返回、
// 并发的对账调用方共享一次后台构建。私有全局目录由同包 service_vitest_test.go 的
// TestMain 建立（TS 里是模块加载前设置 TNT_GLOBAL_DIR，Go 里等价）。
//
// 来源：core/retrieval/service.reconcile.vitest.ts
package retrieval_test

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/retrieval"
)

// externalWrite 绕开所有 TNT 写路径去改文件，像编辑器那样；mtime 就是对账与目录比较的依据。
// 写入后把 mtime 拨到未来几秒：同一毫秒内完成建索引与改写时，粗粒度文件时钟看不出变化。
func externalWrite(t *testing.T, file, content string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	bumped := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(file, bumped, bumped); err != nil {
		t.Fatal(err)
	}
}

func TestReconcilePicksUpExternalModificationAfterIndexBuilt(t *testing.T) {
	requireIndexingBackend(t)
	workspace := t.TempDir()
	file := filepath.Join(workspace, "changed.ts")
	if err := os.WriteFile(file, []byte("export const reconcileOldMarker = 1;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "README.md"), []byte("# anchor\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := retrieval.NewRetrievalService(context.Background(), workspace)
	if err := service.Update(context.Background(), retrieval.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}

	externalWrite(t, file, "export const reconcileFreshMarker = 42;\n")

	service.EnsureIndexed(context.Background())
	// 对账在后台跑；它干活时检索继续作答，落定后就能查到新内容。
	sawNewContent := waitFor(func() bool {
		hits := service.Search(context.Background(), "reconcileFreshMarker", 10)
		return containsString(hitBasenames(hits), filepath.Base(file))
	})
	if !sawNewContent {
		t.Fatal("search never saw the external modification")
	}
}

func TestReconcileStopsReturningFileDeletedOutsideProcess(t *testing.T) {
	requireIndexingBackend(t)
	workspace := t.TempDir()
	file := filepath.Join(workspace, "removed.ts")
	if err := os.WriteFile(file, []byte("export const reconcileVanishingMarker = 7;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	service := retrieval.NewRetrievalService(context.Background(), workspace)
	if err := service.Update(context.Background(), retrieval.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}

	before := service.Search(context.Background(), "reconcileVanishingMarker", 10)
	if !containsString(hitBasenames(before), filepath.Base(file)) {
		t.Fatalf("hit names %v missing %q", hitBasenames(before), filepath.Base(file))
	}

	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	service.EnsureIndexed(context.Background())

	hitGone := waitFor(func() bool {
		hits := service.Search(context.Background(), "reconcileVanishingMarker", 10)
		return !containsString(hitBasenames(hits), filepath.Base(file))
	})
	if !hitGone {
		t.Fatal("deleted file still returned by search")
	}
}

// countingIndexer 统计 refreshCodebaseIndex 被调了几次（对应 TS 里临时改写 indexer 方法）。
type countingIndexer struct {
	retrieval.CodebaseIndexer
	mu     sync.Mutex
	builds [][]string
}

func (c *countingIndexer) RefreshCodebaseIndex(ctx context.Context, dirs []string, options retrieval.UpdateOptions) error {
	c.mu.Lock()
	c.builds = append(c.builds, append([]string{}, dirs...))
	c.mu.Unlock()
	return c.CodebaseIndexer.RefreshCodebaseIndex(ctx, dirs, options)
}

func (c *countingIndexer) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.builds)
}

// reset 清空计数，等价于 TS 在 update() 之后才开始计数。
func (c *countingIndexer) reset() {
	c.mu.Lock()
	c.builds = nil
	c.mu.Unlock()
}

func TestReconcileSharesOneBackgroundBuildBetweenConcurrentCallers(t *testing.T) {
	requireIndexingBackend(t)
	workspace := t.TempDir()
	file := filepath.Join(workspace, "shared.ts")
	if err := os.WriteFile(file, []byte("export const reconcileSingleFlightMarker = 3;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	original := retrieval.NewCodebaseIndexerHook
	counted := &countingIndexer{}
	retrieval.NewCodebaseIndexerHook = func(ide core.IDE, handler *config.ConfigHandler) retrieval.CodebaseIndexer {
		counted.CodebaseIndexer = original(ide, handler)
		return counted
	}
	defer func() { retrieval.NewCodebaseIndexerHook = original }()

	service := retrieval.NewRetrievalService(context.Background(), workspace)
	if err := service.Update(context.Background(), retrieval.UpdateOptions{}); err != nil {
		t.Fatal(err)
	}
	counted.reset()

	externalWrite(t, file, "export const reconcileSecondMarker = 4;\n")

	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			service.EnsureIndexed(context.Background())
		}()
	}
	wg.Wait()
	// 对账是异步决定的；先等构建冒头再判断它有几个。
	waitFor(func() bool { return counted.count() > 0 })
	waitFor(func() bool { return !service.IsIndexing() })

	// 一次外部改动、一次对账判定、一次构建：单飞模式在对账路径上也成立。
	if counted.count() != 1 {
		t.Fatalf("builds = %d, want 1", counted.count())
	}
	if len(counted.builds[0]) != 1 {
		t.Fatalf("build dirs = %v, want single dir", counted.builds[0])
	}
}
