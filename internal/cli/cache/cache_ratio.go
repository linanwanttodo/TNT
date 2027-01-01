// 会话缓存命中率：返回百分比、保留两位小数。命中率按
// cache_read / (cache_read + cache_creation + uncached input) 计算，与 provider 计费的三分法一致。
// 没有缓存活动时返回 nil，让调用方隐藏字段而不是显示误导性的 0%。
//
// 来源：extensions/cli/src/cache/cacheRatio.ts
package cache

import (
	"math"

	corecache "github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/stream"
)

// GetCacheHitRatio 返回缓存命中百分比（两位小数）；无缓存活动或用量为空返回 nil。
func GetCacheHitRatio(usage any) *float64 {
	split := corecache.CacheSplitFromUsage(usage)
	if split == nil {
		return nil
	}
	// 两位小数，因为状态栏打印两位：先四舍五入到整百分比会把 85.30 印成 "85.00"，
	// 与会话对 provider 控制台的计费数字不一致。
	value := math.Round(split.HitRate*100*100) / 100
	return &value
}

// SessionCacheHitRate 返回会话缓存命中率（0..1）：优先会话账本，回退最近一次请求。
func SessionCacheHitRate() *float64 {
	if percent := GetCacheHitRatio(session.GetSessionUsage()); percent != nil {
		value := *percent / 100
		return &value
	}
	if last := corecache.GetLastRequestCacheState(nil); last != nil {
		value := last.HitRate
		return &value
	}
	return stream.LastRoundCacheRate()
}
