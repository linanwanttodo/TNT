// GitDiffCache 兼容导出测试（翻译自 core/autocomplete/snippets/gitDiffCache.vitest.ts）。
//
// 来源：core/autocomplete/snippets/gitDiffCache.vitest.ts
package snippets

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
	t.Cleanup(ResetGitDiffCacheForTests)

	mockDiff := []string{"file1.ts", "file2.ts"}
	var calls int32
	getDiffFn := func(ctx context.Context) ([]string, error) {
		atomic.AddInt32(&calls, 1)
		return mockDiff, nil
	}
	cache := GetGitDiffCacheInstance(getDiffFn, 1)

	result1 := cache.Get(context.Background())
	result2 := cache.Get(context.Background())

	if !reflect.DeepEqual(result1, mockDiff) || !reflect.DeepEqual(result2, mockDiff) {
		t.Fatalf("results = %v, %v, want %v", result1, result2, mockDiff)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("getDiffFn called %d times, want 1", calls)
	}
}

func TestGitDiffCacheRefreshesCacheAfterExpiration(t *testing.T) {
	ResetGitDiffCacheForTests()
	t.Cleanup(ResetGitDiffCacheForTests)

	mockDiff := []string{"file1.ts"}
	var calls int32
	getDiffFn := func(ctx context.Context) ([]string, error) {
		atomic.AddInt32(&calls, 1)
		return mockDiff, nil
	}
	cache := GetGitDiffCacheInstance(getDiffFn, 0.1)

	_ = cache.Get(context.Background())
	time.Sleep(200 * time.Millisecond)
	_ = cache.Get(context.Background())

	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("getDiffFn called %d times, want 2", calls)
	}
}

func TestGitDiffCacheReturnsEmptyArrayOnError(t *testing.T) {
	ResetGitDiffCacheForTests()
	t.Cleanup(ResetGitDiffCacheForTests)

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
	t.Cleanup(ResetGitDiffCacheForTests)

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
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i] = cache.Get(context.Background())
		}(i)
	}
	<-started
	close(release)
	wg.Wait()

	if !reflect.DeepEqual(results[0], mockDiff) || !reflect.DeepEqual(results[1], mockDiff) {
		t.Fatalf("results = %v, %v, want %v", results[0], results[1], mockDiff)
	}
	if atomic.LoadInt32(&calls) != 1 {
		t.Fatalf("getDiffFn called %d times, want 1", calls)
	}
}

func TestGitDiffCacheInvalidateClearsCache(t *testing.T) {
	ResetGitDiffCacheForTests()
	t.Cleanup(ResetGitDiffCacheForTests)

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

	if atomic.LoadInt32(&calls) != 2 {
		t.Fatalf("getDiffFn called %d times, want 2", calls)
	}
}

func TestGitDiffCacheMaintainsSingletonInstance(t *testing.T) {
	ResetGitDiffCacheForTests()
	t.Cleanup(ResetGitDiffCacheForTests)

	getDiffFn1 := func(ctx context.Context) ([]string, error) { return nil, nil }
	getDiffFn2 := func(ctx context.Context) ([]string, error) { return nil, nil }

	instance1 := GetGitDiffCacheInstance(getDiffFn1)
	instance2 := GetGitDiffCacheInstance(getDiffFn2)

	if instance1 != instance2 {
		t.Fatal("expected singleton instance")
	}
}
