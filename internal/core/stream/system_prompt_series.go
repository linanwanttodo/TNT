// 跨轮存活的系统提示词序列：以提示缓存键为作用域保存每轮状态，
// 避免每轮都因 previous 为空而重写系统前缀、重新计费缓存。
//
// 来源：core/stream/systemPromptSeries.ts
package stream

import (
	"strings"
	"sync"
)

// MAX_SERIES_ENTRIES 是序列状态的最大条目数。
const MAX_SERIES_ENTRIES = 32

var (
	seriesStatesMu sync.Mutex
	seriesStates   = map[string]*SystemPromptRoundState{}
	// seriesOrder 按 LRU 顺序保存键（旧 → 新），替代 JS Map 的插入顺序。
	seriesOrder []string
)

func seriesKey(cacheKey string, overrideSystemMessage string) string {
	if cacheKey == "" {
		cacheKey = "default"
	}
	if overrideSystemMessage != "" {
		return cacheKey + "::run::" + overrideSystemMessage
	}
	return cacheKey
}

// evictOneEntry 淘汰最旧的、没有最近读取的条目；调用方持锁。
func evictOneEntry(cacheKey string, entryKey string) {
	runPrefix := cacheKey + "::run::"
	for i, key := range seriesOrder {
		if key == entryKey || key == cacheKey || strings.HasPrefix(key, runPrefix) {
			continue
		}
		delete(seriesStates, key)
		seriesOrder = append(seriesOrder[:i], seriesOrder[i+1:]...)
		return
	}
}

// SystemPromptSeriesState 取得（或创建）某个提示缓存键对应的序列状态。
// overrideSystemMessage 非空时以完整覆盖文本作为独立序列键，供委托运行使用。
func SystemPromptSeriesState(cacheKey string, overrideSystemMessage string) *SystemPromptRoundState {
	if cacheKey == "" {
		cacheKey = "default"
	}
	key := seriesKey(cacheKey, overrideSystemMessage)

	seriesStatesMu.Lock()
	defer seriesStatesMu.Unlock()

	state, ok := seriesStates[key]
	if ok {
		// 刷新 LRU 位置：持续对话的序列要比久未触碰的条目更新。
		for i, existing := range seriesOrder {
			if existing == key {
				seriesOrder = append(seriesOrder[:i], seriesOrder[i+1:]...)
				break
			}
		}
	} else {
		if len(seriesStates) >= MAX_SERIES_ENTRIES {
			evictOneEntry(cacheKey, key)
		}
		state = &SystemPromptRoundState{Updates: []string{}}
	}
	seriesStates[key] = state
	seriesOrder = append(seriesOrder, key)
	return state
}

// ClearSeriesSectionBaselines 丢弃某个序列的按 section 基线（回滚或历史编辑后）。
// 幂等，对从未规划 section 的序列安全。
func ClearSeriesSectionBaselines(cacheKey string, overrideSystemMessage string) {
	if cacheKey == "" {
		cacheKey = "default"
	}
	key := seriesKey(cacheKey, overrideSystemMessage)
	seriesStatesMu.Lock()
	state := seriesStates[key]
	seriesStatesMu.Unlock()
	if state != nil && state.Sections != nil {
		ClearSectionBaselines(state.Sections)
	}
}

// ResetSystemPromptSeries 丢弃某个缓存键下的全部序列状态（会话关闭、压缩或显式重置）。
func ResetSystemPromptSeries(cacheKey string) {
	if cacheKey == "" {
		cacheKey = "default"
	}
	runPrefix := cacheKey + "::run::"
	seriesStatesMu.Lock()
	defer seriesStatesMu.Unlock()
	kept := seriesOrder[:0]
	for _, key := range seriesOrder {
		if key == cacheKey || strings.HasPrefix(key, runPrefix) {
			delete(seriesStates, key)
			continue
		}
		kept = append(kept, key)
	}
	seriesOrder = kept
}
