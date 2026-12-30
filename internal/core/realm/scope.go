// Realm 作用域：当前 goroutine 链路所属的 realm id（对应 TS 的 AsyncLocalStorage）。
// Go 用 context 承载，CurrentRealmID 未设置时返回根 realm。
// 来源：core/realm/scope.ts
package realm

import "context"

type realmScopeKey struct{}

// CurrentRealmID 返回当前上下文所属的 realm；未设置时为 RootRealm。
func CurrentRealmID(ctx context.Context) RealmID {
	if ctx != nil {
		if id, ok := ctx.Value(realmScopeKey{}).(RealmID); ok {
			return id
		}
	}
	return RootRealm
}

// RunInRealmScope 在指定 realm 作用域下运行任务并返回结果。
func RunInRealmScope[T any](ctx context.Context, realmID RealmID, task func(context.Context) T) T {
	if ctx == nil {
		ctx = context.Background()
	}
	return task(context.WithValue(ctx, realmScopeKey{}, realmID))
}
