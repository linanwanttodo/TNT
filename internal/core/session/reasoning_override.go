// /think 命令为本会话固定的推理深度。流式层在 getDefaultCompletionOptions 读取它，
// 状态栏读取它以显示实时值；进程级懒恢复持久化选择只做一次。
// 来源：core/session/reasoningOverride.ts
package session

import (
	"os"
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// ReasoningDepth 是推理深度。
type ReasoningDepth string

const (
	ReasoningOff     ReasoningDepth = "off"
	ReasoningLow     ReasoningDepth = "low"
	ReasoningMedium  ReasoningDepth = "medium"
	ReasoningHigh    ReasoningDepth = "high"
	ReasoningXHigh   ReasoningDepth = "xhigh"
	ReasoningMax     ReasoningDepth = "max"
	ReasoningDefault ReasoningDepth = "default"
)

// ReasoningDepthValues 是请求真正能携带的深度（不含 default）。
var ReasoningDepthValues = []ReasoningDepth{
	ReasoningOff,
	ReasoningLow,
	ReasoningMedium,
	ReasoningHigh,
	ReasoningXHigh,
	ReasoningMax,
}

var effortValues = []ReasoningDepth{
	ReasoningLow,
	ReasoningMedium,
	ReasoningHigh,
	ReasoningXHigh,
	ReasoningMax,
}

// depthAliases 是 /think 回显的中文标签，先于 ASCII token 匹配。
var depthAliases = map[string]ReasoningDepth{
	"关闭": ReasoningOff,
	"默认": ReasoningDefault,
	"低":  ReasoningLow,
	"中":  ReasoningMedium,
	"高":  ReasoningHigh,
	"极高": ReasoningXHigh,
	"最高": ReasoningMax,
}

var (
	reasoningMu        sync.Mutex
	reasoningOverride  *ReasoningDepth
	reasoningRestored  bool
	reasoningListeners = map[int]func(){}
	reasoningSeq       int
)

func emitReasoningChange() {
	reasoningMu.Lock()
	listeners := make([]func(), 0, len(reasoningListeners))
	for _, listener := range reasoningListeners {
		listeners = append(listeners, listener)
	}
	reasoningMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// SubscribeReasoningOverride 订阅深度变化；返回取消函数。
func SubscribeReasoningOverride(listener func()) func() {
	reasoningMu.Lock()
	reasoningSeq++
	id := reasoningSeq
	reasoningListeners[id] = listener
	reasoningMu.Unlock()
	return func() {
		reasoningMu.Lock()
		delete(reasoningListeners, id)
		reasoningMu.Unlock()
	}
}

// SetReasoningOverride 固定会话推理深度；nil 清除覆盖。
func SetReasoningOverride(depth *ReasoningDepth) {
	reasoningMu.Lock()
	if depth == nil {
		reasoningOverride = nil
	} else {
		copied := *depth
		reasoningOverride = &copied
	}
	reasoningMu.Unlock()
	emitReasoningChange()
}

// GetReasoningOverride 返回当前固定深度。
func GetReasoningOverride() *ReasoningDepth {
	reasoningMu.Lock()
	defer reasoningMu.Unlock()
	if reasoningOverride == nil {
		return nil
	}
	copied := *reasoningOverride
	return &copied
}

// ParseReasoningDepth 解析 /think 参数；未知深度返回 nil。
func ParseReasoningDepth(value string) *ReasoningDepth {
	trimmed := strings.TrimSpace(value)
	if alias, ok := depthAliases[trimmed]; ok {
		return &alias
	}
	normalized := strings.ToLower(trimmed)
	switch normalized {
	case "default":
		depth := ReasoningDefault
		return &depth
	case "off":
		depth := ReasoningOff
		return &depth
	}
	for _, effort := range effortValues {
		if string(effort) == normalized {
			depth := effort
			return &depth
		}
	}
	return nil
}

// RestoreReasoningOverride 把持久化的 /think 选择恢复到内存，每个进程只做一次。
func RestoreReasoningOverride() {
	reasoningMu.Lock()
	if reasoningRestored {
		reasoningMu.Unlock()
		return
	}
	reasoningRestored = true
	reasoningMu.Unlock()
	cwd, _ := os.Getwd()
	home, _ := os.UserHomeDir()
	persisted, ok := settings.ReadSettingsString("reasoningEffort", cwd, home)
	if !ok || persisted == "" {
		return
	}
	if depth := ParseReasoningDepth(persisted); depth != nil {
		reasoningMu.Lock()
		copied := *depth
		reasoningOverride = &copied
		reasoningMu.Unlock()
	}
}

// ResetReasoningRestoreForTest 重置懒恢复标记（测试用）。
func ResetReasoningRestoreForTest() {
	reasoningMu.Lock()
	reasoningRestored = false
	reasoningMu.Unlock()
}
