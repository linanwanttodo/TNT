// 索引抽象类型：索引结果分类、索引器接口与待刷新条目结构。
// 来源：core/indexing/types.ts
package indexing

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core"
)

// IndexResultType 是索引完成回调的结果类型。
type IndexResultType string

const (
	IndexResultTypeCompute           IndexResultType = "compute"
	IndexResultTypeDelete            IndexResultType = "del"
	IndexResultTypeAddTag            IndexResultType = "addTag"
	IndexResultTypeRemoveTag         IndexResultType = "removeTag"
	IndexResultTypeUpdateLastUpdated IndexResultType = "updateLastUpdated"
)

// MarkCompleteCallback 通知索引器一批条目已处理完成。
type MarkCompleteCallback func(ctx context.Context, items []PathAndCacheKey, resultType IndexResultType) error

// CodebaseIndex 是各代码库索引器共用的接口。
type CodebaseIndex interface {
	ArtifactID() string
	RelativeExpectedTime() float64
	Update(
		ctx context.Context,
		tag core.IndexTag,
		results RefreshIndexResults,
		markComplete MarkCompleteCallback,
		repoName *string,
	) <-chan core.IndexingProgressUpdate
}

// PathAndCacheKey 是索引条目的路径与内容缓存键。
type PathAndCacheKey struct {
	Path     string `json:"path"`
	CacheKey string `json:"cacheKey"`
}

// RefreshIndexResults 是一次刷新需要计算/删除/增删标签的条目集合。
type RefreshIndexResults struct {
	Compute   []PathAndCacheKey `json:"compute"`
	Del       []PathAndCacheKey `json:"del"`
	AddTag    []PathAndCacheKey `json:"addTag"`
	RemoveTag []PathAndCacheKey `json:"removeTag"`
}

// RefreshIndex 按标签刷新索引并返回待处理结果。
type RefreshIndex func(ctx context.Context, tag core.IndexTag) (RefreshIndexResults, error)
