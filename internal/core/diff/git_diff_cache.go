// Git 差异缓存：在指定时间窗口内复用 getDiff 结果，并合并并发请求。
//
// 来源：core/diff/gitDiffCache.ts
package diff

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// GetDiffFn 返回 IDE 的 git diff 行列表。
type GetDiffFn func(ctx context.Context) ([]string, error)

type pendingDiff struct {
	done   chan struct{}
	result []string
	err    error
}

// GitDiffCache 是进程内单例缓存。
type GitDiffCache struct {
	mu            sync.Mutex
	cachedDiff    []string
	hasCached     bool
	lastFetchTime time.Time
	pending       *pendingDiff
	getDiffFn     GetDiffFn
	cacheTimeMs   time.Duration
}

var (
	gitDiffCacheMu   sync.Mutex
	gitDiffCacheInst *GitDiffCache
)

// GetGitDiffCacheInstance 获取/创建单例。cacheTimeSeconds 缺省 60 秒。
func GetGitDiffCacheInstance(getDiffFn GetDiffFn, cacheTimeSeconds ...float64) *GitDiffCache {
	gitDiffCacheMu.Lock()
	defer gitDiffCacheMu.Unlock()
	if gitDiffCacheInst == nil {
		seconds := 60.0
		if len(cacheTimeSeconds) > 0 {
			seconds = cacheTimeSeconds[0]
		}
		gitDiffCacheInst = &GitDiffCache{
			getDiffFn:   getDiffFn,
			cacheTimeMs: time.Duration(seconds * float64(time.Second)),
		}
	}
	return gitDiffCacheInst
}

// ResetGitDiffCacheForTests 清空单例，供测试隔离（对应测试里重置 private static instance）。
func ResetGitDiffCacheForTests() {
	gitDiffCacheMu.Lock()
	defer gitDiffCacheMu.Unlock()
	gitDiffCacheInst = nil
}

func (c *GitDiffCache) getDiffPromise() {
	p := c.pending
	diff, err := c.getDiffFn(context.Background())

	c.mu.Lock()
	if err != nil {
		fmt.Printf("Error fetching git diff: %v\n", err)
		diff = []string{}
	} else {
		c.cachedDiff = diff
		c.hasCached = true
		c.lastFetchTime = time.Now()
	}
	c.mu.Unlock()

	p.result = diff
	p.err = nil
	close(p.done)

	c.mu.Lock()
	if c.pending == p {
		c.pending = nil
	}
	c.mu.Unlock()
}

// Get 返回缓存的 diff；过期时重新拉取，并发调用共享同一请求。
func (c *GitDiffCache) Get(ctx context.Context) []string {
	c.mu.Lock()
	if c.hasCached && time.Since(c.lastFetchTime) < c.cacheTimeMs {
		result := c.cachedDiff
		c.mu.Unlock()
		return result
	}
	if c.pending != nil {
		p := c.pending
		c.mu.Unlock()
		<-p.done
		return p.result
	}
	p := &pendingDiff{done: make(chan struct{})}
	c.pending = p
	c.mu.Unlock()

	go c.getDiffPromise()
	select {
	case <-p.done:
		return p.result
	case <-ctx.Done():
		return p.result
	}
}

// Invalidate 清除缓存与在途请求。
func (c *GitDiffCache) Invalidate() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cachedDiff = nil
	c.hasCached = false
	c.pending = nil
}

// GetDiffFnForIDE 构造 IDE 的 getDiff(true) 函数。
func GetDiffFnForIDE(ide core.IDE) GetDiffFn {
	return func(ctx context.Context) ([]string, error) {
		return ide.GetDiff(ctx, true)
	}
}

// GetDiffsFromCache 通过单例缓存读取 IDE 的 diff。
func GetDiffsFromCache(ctx context.Context, ide core.IDE) []string {
	return GetGitDiffCacheInstance(GetDiffFnForIDE(ide)).Get(ctx)
}
