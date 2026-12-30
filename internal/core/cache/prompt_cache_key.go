// 提示缓存 key：把一段对话钉在同一个 prompt cache 上，
// 让每一轮都复用同一份缓存前缀，子代理也共享父会话的 key。
//
// 来源：core/cache/promptCacheKey.ts
package cache

import (
	"fmt"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// PromptCacheKeyForSession 由会话 id 派生提示缓存 key；子会话沿用父会话 id。
func PromptCacheKeyForSession(sessionID, parentSessionID string) string {
	if parentSessionID != "" {
		return fmt.Sprintf("tnt-%s", parentSessionID)
	}
	return fmt.Sprintf("tnt-%s", sessionID)
}

// shortcut: core/session（batch 14）与 sessionScope 未落盘；
// 宿主会话 key 与当前会话由钩子注入，未注入时返回 nil 并记 debug 日志。
var CurrentHostedPromptCacheKey = func() string { return "" }

// CurrentSessionIDs 返回当前会话的 sessionId 与 parentSessionId；第二个返回值为 false 表示尚无会话。
var CurrentSessionIDs = func() (sessionID, parentSessionID string, ok bool) {
	return "", "", false
}

// CurrentPromptCacheKey 返回本进程正在处理的对话的缓存 key；尚无会话时返回 nil。
func CurrentPromptCacheKey() *string {
	if hosted := CurrentHostedPromptCacheKey(); hosted != "" {
		return &hosted
	}
	if sessionID, parentSessionID, ok := CurrentSessionIDs(); ok {
		key := PromptCacheKeyForSession(sessionID, parentSessionID)
		return &key
	}
	coreutil.SessionLog.Debug("No session available to derive a prompt cache key", map[string]any{})
	return nil
}
