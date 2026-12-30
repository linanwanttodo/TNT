// 运行中工作所属的会话（对应 TS 的 HostedSession + AsyncLocalStorage）。
// Go 用 context 承载：宿主为一轮命名会话，按 session id 索引的存储据此区分对话。
// 来源：core/session/sessionScope.ts
package session

import "context"

// HostedSession 是宿主命名的一次对话。
type HostedSession struct {
	// SessionID 是对话 id。
	SessionID string
	// ConversationID 是这段工作效力的对话（委派运行属于派生它的对话）。
	ConversationID string
	// PromptCacheKey 是该对话请求使用的提示缓存 key。
	PromptCacheKey string
}

type hostedSessionKey struct{}

// RunWithHostedSession 在命名对话作用域下运行任务。
func RunWithHostedSession[T any](ctx context.Context, hosted HostedSession, run func(context.Context) T) T {
	if ctx == nil {
		ctx = context.Background()
	}
	return run(context.WithValue(ctx, hostedSessionKey{}, hosted))
}

// CurrentHostedSession 返回当前工作所属的命名对话。
func CurrentHostedSession(ctx context.Context) *HostedSession {
	if ctx == nil {
		return nil
	}
	hosted, ok := ctx.Value(hostedSessionKey{}).(HostedSession)
	if !ok {
		return nil
	}
	return &hosted
}
