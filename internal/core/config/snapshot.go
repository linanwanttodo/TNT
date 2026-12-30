// 一次运行开始时应冻结的配置输入：运行中途切换 mode 或重载权限不再改变系统提示与请求头。
//
// 依赖 cache/promptCacheKey 与 engine/context（属后续批次），此处通过可替换钩子取值，
// 读不到时回退安全默认（"default" / 非 headless）。
//
// 来源：core/config/snapshot.ts
package config

import (
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/cache"
)

// PermissionMode 是权限模式（default / auto / plan / bypass / dontAsk 等）。
type PermissionMode string

// RunConfigSnapshot 是不可变的运行期配置快照。
type RunConfigSnapshot struct {
	Revision   int            `json:"revision"`
	SessionID  string         `json:"sessionId"`
	Mode       PermissionMode `json:"mode"`
	IsHeadless bool           `json:"isHeadless"`
}

var (
	snapshotMu       sync.Mutex
	snapshotRevision int

	// currentPromptCacheKeyFn 返回当前 prompt cache key（缺失时返回空串）。
	currentPromptCacheKeyFn = func() string {
		if key := cache.CurrentPromptCacheKey(); key != nil {
			return *key
		}
		return ""
	}
	// currentPermissionStateFn 返回当前 mode 与 headless 状态。
	currentPermissionStateFn = func() (PermissionMode, bool) { return "default", false }
)

// SetCurrentPermissionStateProvider 注入当前权限状态来源（TS 直接读 engineServices）。
func SetCurrentPermissionStateProvider(provider func() (PermissionMode, bool)) {
	if provider != nil {
		currentPermissionStateFn = provider
	}
}

// RunSnapshotOverrides 是 captureRunSnapshot 的可选覆盖值。
type RunSnapshotOverrides struct {
	SessionID  *string
	Mode       *PermissionMode
	IsHeadless *bool
}

// CaptureRunSnapshot 捕获当前输入并返回不可变快照。
func CaptureRunSnapshot(overrides RunSnapshotOverrides) RunConfigSnapshot {
	snapshotMu.Lock()
	snapshotRevision++
	revision := snapshotRevision
	snapshotMu.Unlock()

	sessionID := ""
	if overrides.SessionID != nil {
		sessionID = *overrides.SessionID
	} else if key := currentPromptCacheKeyFn(); key != "" {
		sessionID = key
	} else {
		sessionID = "session"
	}

	var mode PermissionMode
	var isHeadless bool
	if overrides.Mode != nil || overrides.IsHeadless != nil {
		currentMode, currentHeadless := currentPermissionStateFn()
		if overrides.Mode != nil {
			mode = *overrides.Mode
		} else {
			mode = currentMode
		}
		if overrides.IsHeadless != nil {
			isHeadless = *overrides.IsHeadless
		} else {
			isHeadless = currentHeadless
		}
	} else {
		mode, isHeadless = currentPermissionStateFn()
	}

	return RunConfigSnapshot{
		Revision:   revision,
		SessionID:  sessionID,
		Mode:       mode,
		IsHeadless: isHeadless,
	}
}

// ResetRunSnapshot 重置修订计数，仅用于测试与会话清理。
func ResetRunSnapshot() {
	snapshotMu.Lock()
	snapshotRevision = 0
	snapshotMu.Unlock()
}
