// 当前会话保存失败状态，保存成功或失败时变化；订阅请用 session.SubscribeSessionSaveStatus。
//
// 来源：extensions/cli/src/ui/hooks/useSessionSaveFailure.ts
package hooks

import "github.com/linanwanttodo/TNT/internal/core/session"

// UseSessionSaveFailure 返回最近一次保存失败；无失败时返回 nil。
func UseSessionSaveFailure() *session.SessionSaveFailure {
	return session.GetLastSessionSaveFailure()
}
