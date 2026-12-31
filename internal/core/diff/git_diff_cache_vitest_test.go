// Git 差异缓存测试（翻译自 core/diff/gitDiffCache.vitest.ts）。
//
// 来源：core/diff/gitDiffCache.vitest.ts
package diff

import (
	"context"
	"errors"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestGitDiffCacheReturnsCachedResultsWithinCacheTime(t *testing.T) {
	ResetGitDiffCacheForTests()
	defer ResetGitDiffCacheForTests()
	mockDiff := []string{"file1.ts", "file2.ts"}
	var calls int32
	getDiffFn := func(ctx context.Context) ([]string, error) {
		atomic.AddInt32(&calls, 1)
		return mockDiff, nil
	}
	cache := GetGitDiffCacheInstance(getDiffFn, 1)

	r1 := cache.Get(context.Background())
	r2 := cache.Get(context.Background())
	if !reflect.DeepEqual(r1, mockDiff) || !reflect.DeepEqual(r2, mockDiff) {
		t.Fatalf("results mismatch: %v %v", r1, r2)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestGitDiffCacheRefreshesAfterExpiration(t *testing.T) {
	ResetGitDiffCacheForTests()
	defer ResetGitDiffCacheForTests()
	mockDiff := []string{"file1.ts"}
	var calls int32
	getDiffFn := func(ctx context.Context) ([]string, error) {
		atomic.AddInt32(&calls, 1)
		return mockDiff, nil
	}
	cache := GetGitDiffCacheInstance(getDiffFn, 0.1)
	_ = cache.Get(context.Background())
	// 缓存按 0.1 秒过期，轮询到第二次真正取数再断言。
	deadline := time.Now().Add(3 * time.Second)
	for atomic.LoadInt32(&calls) < 2 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		_ = cache.Get(context.Background())
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestGitDiffCacheReturnsEmptyOnError(t *testing.T) {
	ResetGitDiffCacheForTests()
	defer ResetGitDiffCacheForTests()
	getDiffFn := func(ctx context.Context) ([]string, error) {
		return nil, errors.New("Git error")
	}
	cache := GetGitDiffCacheInstance(getDiffFn)
	result := cache.Get(context.Background())
	if len(result) != 0 {
		t.Fatalf("result = %v, want empty", result)
	}
}

func TestGitDiffCacheReusesPendingRequest(t *testing.T) {
	ResetGitDiffCacheForTests()
	defer ResetGitDiffCacheForTests()
	mockDiff := []string{"file1.ts"}
	started := make(chan struct{})
	release := make(chan struct{})
	var calls int32
	getDiffFn := func(ctx context.Context) ([]string, error) {
		atomic.AddInt32(&calls, 1)
		close(started)
		<-release
		return mockDiff, nil
	}
	cache := GetGitDiffCacheInstance(getDiffFn)

	var wg sync.WaitGroup
	results := make([][]string, 2)
	wg.Add(2)
	go func() { defer wg.Done(); results[0] = cache.Get(context.Background()) }()
	<-started
	go func() { defer wg.Done(); results[1] = cache.Get(context.Background()) }()
	// 稍微让第二个调用进入 pending 分支
	time.Sleep(20 * time.Millisecond)
	close(release)
	wg.Wait()

	if !reflect.DeepEqual(results[0], mockDiff) || !reflect.DeepEqual(results[1], mockDiff) {
		t.Fatalf("results mismatch: %v", results)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestGitDiffCacheInvalidateClearsCache(t *testing.T) {
	ResetGitDiffCacheForTests()
	defer ResetGitDiffCacheForTests()
	mockDiff := []string{"file1.ts"}
	var calls int32
	getDiffFn := func(ctx context.Context) ([]string, error) {
		atomic.AddInt32(&calls, 1)
		return mockDiff, nil
	}
	cache := GetGitDiffCacheInstance(getDiffFn)
	_ = cache.Get(context.Background())
	cache.Invalidate()
	_ = cache.Get(context.Background())
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}
}

func TestGitDiffCacheMaintainsSingletonInstance(t *testing.T) {
	ResetGitDiffCacheForTests()
	defer ResetGitDiffCacheForTests()
	c1 := GetGitDiffCacheInstance(func(ctx context.Context) ([]string, error) { return nil, nil })
	c2 := GetGitDiffCacheInstance(func(ctx context.Context) ([]string, error) { return nil, nil })
	if c1 != c2 {
		t.Fatal("expected singleton instance")
	}
}
