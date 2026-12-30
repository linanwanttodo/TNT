// 会话缓存命中率下限守卫：用最近几轮的命中率均值判断缓存是否真的在复用，
// 而不是被早期的冷启动轮次掩盖。
//
// 来源：core/cache/cacheHitGuard.ts
package cache

import (
	"math"
	"os"
	"strconv"
	"strings"
)

// CacheHitTailRounds 是参与计算的尾部轮次数。
const CacheHitTailRounds = 3

// DefaultCacheHitFloor 是默认命中率下限。
const DefaultCacheHitFloor = 0.95

// CacheHitFloor 解析下限；环境变量覆盖仅在 (0,1] 内生效，否则回退默认值。
// 参数 raw 为 nil 时读取 TNT_CACHE_HIT_FLOOR。
func CacheHitFloor(raw *string) float64 {
	var value *string
	if raw == nil {
		env := os.Getenv("TNT_CACHE_HIT_FLOOR")
		value = &env
	} else {
		value = raw
	}
	if value == nil || strings.TrimSpace(*value) == "" {
		return DefaultCacheHitFloor
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(*value), 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed <= 0 || parsed > 1 {
		return DefaultCacheHitFloor
	}
	return parsed
}

// TailCacheHitRate 返回最近 rounds 个样本的平均命中率；样本不足时返回 nil（不算通过）。
func TailCacheHitRate(rates []float64, rounds ...int) *float64 {
	window := CacheHitTailRounds
	if len(rounds) > 0 {
		window = rounds[0]
	}
	if window <= 0 || len(rates) < window {
		return nil
	}
	tail := rates[len(rates)-window:]
	sum := 0.0
	for _, rate := range tail {
		sum += rate
	}
	avg := sum / float64(len(tail))
	return &avg
}

// MeetsCacheHitFloor 判断最近几轮的命中率均值是否达到下限。
func MeetsCacheHitFloor(rates []float64, floor ...float64) bool {
	limit := CacheHitFloor(nil)
	if len(floor) > 0 {
		limit = floor[0]
	}
	rate := TailCacheHitRate(rates)
	return rate != nil && *rate >= limit
}
