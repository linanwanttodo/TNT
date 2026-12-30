// 会话推理深度覆盖值；订阅请用 session.SubscribeReasoningOverride
// （对应 useSyncExternalStore）。
//
// 来源：extensions/cli/src/ui/hooks/useReasoningOverride.ts
package hooks

import "github.com/linanwanttodo/TNT/internal/core/session"

// UseReasoningOverride 返回当前固定的推理深度；未设置时返回 nil。
func UseReasoningOverride() *session.ReasoningDepth {
	return session.GetReasoningOverride()
}
