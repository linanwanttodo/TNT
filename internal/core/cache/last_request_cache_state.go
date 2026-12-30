// 最近一次请求的缓存状态：会话级命中率是平均值，看不出本次请求是否又重读了一遍前缀，
// 这里保存上次请求的状态与移动字段，供状态栏展示。
//
// 来源：core/cache/lastRequestCacheState.ts
package cache

import (
	"fmt"
	"strings"
	"sync"
)

// LastRequestCacheState 是最近一次请求的缓存判定。
type LastRequestCacheState struct {
	State   CachePrefixState `json:"state"`
	Reasons []string         `json:"reasons"`
	// HitRate 是 provider 已经持有的提示词比例，0..1。
	HitRate float64 `json:"hitRate"`
	// ReportPath 是缓存断点报告的写入位置（若有）。
	ReportPath string `json:"reportPath,omitempty"`
}

const lastStateScopeKey = "__session__"

var (
	lastStateMu    sync.Mutex
	lastStates     = map[string]LastRequestCacheState{}
	lastStateScope = lastStateScopeKey
)

// RememberLastRequestCacheState 记录某作用域的最近请求状态。
func RememberLastRequestCacheState(state LastRequestCacheState, scope *string) {
	key := lastStateScopeKey
	if scope != nil {
		key = *scope
	}
	lastStateMu.Lock()
	defer lastStateMu.Unlock()
	lastStates[key] = state
	lastStateScope = key
}

// GetLastRequestCacheState 读取最近请求状态；scope 为 nil 时读最近一次写入的作用域。
func GetLastRequestCacheState(scope *string) *LastRequestCacheState {
	lastStateMu.Lock()
	defer lastStateMu.Unlock()
	if scope == nil {
		if state, ok := lastStates[lastStateScope]; ok {
			copied := state
			return &copied
		}
		return nil
	}
	if state, ok := lastStates[*scope]; ok {
		copied := state
		return &copied
	}
	if state, ok := lastStates[lastStateScopeKey]; ok {
		copied := state
		return &copied
	}
	return nil
}

// ForgetLastRequestCacheState 清除某作用域（nil 表示全部）的最近请求状态。
func ForgetLastRequestCacheState(scope *string) {
	lastStateMu.Lock()
	defer lastStateMu.Unlock()
	if scope == nil {
		lastStates = map[string]LastRequestCacheState{}
		lastStateScope = lastStateScopeKey
		return
	}
	delete(lastStates, *scope)
}

// CacheStateLabels 是状态栏展示用的文案标签。
type CacheStateLabels struct {
	States map[CachePrefixState]string
	Prefix string
}

// CacheStateText 返回状态栏片段；前缀未变（full）时返回 nil，避免每轮刷噪音。
// 状态词带上原因："invalidated: tools" 才是可行动的。
func CacheStateText(state *LastRequestCacheState, labels CacheStateLabels) *string {
	if state == nil || state.State == CachePrefixFull {
		return nil
	}
	word, ok := labels.States[state.State]
	if !ok {
		word = string(state.State)
	}
	reasons := ""
	if len(state.Reasons) > 0 {
		reasons = ": " + strings.Join(state.Reasons, ", ")
	}
	text := fmt.Sprintf("%s %s%s", labels.Prefix, word, reasons)
	return &text
}
