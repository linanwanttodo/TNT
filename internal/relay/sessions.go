// remote 会话表：内置 ACP 控制端把会话注册到这里，中继状态快照与手机端会话列表读取。
package relay

import "sync"

var acpSessionTable struct {
	mu       sync.Mutex
	provider func() any
}

// SetACPSessionsProvider 注册 ACP 会话表来源；传入 nil 表示清空注册。
func SetACPSessionsProvider(fn func() any) {
	acpSessionTable.mu.Lock()
	acpSessionTable.provider = fn
	acpSessionTable.mu.Unlock()
}

// ACPSessions 返回当前注册的 ACP 会话列表；未注册时返回空切片。
func ACPSessions() any {
	acpSessionTable.mu.Lock()
	provider := acpSessionTable.provider
	acpSessionTable.mu.Unlock()
	if provider == nil {
		return []any{}
	}
	return provider()
}
