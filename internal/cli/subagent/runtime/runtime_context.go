// 文件用途：一次委派运行的运行时上下文：先解析该运行自己的 realm，再经由
// 该 realm 解析父上下文。这保证“子代理看到自己的工具”，而不是“子代理看到
// 父代理的工具”。
//
// realmId 是委派运行自己的 realm：团队 realm 或从根分叉出来的代理 realm。
//
// 来源：extensions/cli/src/subagent/runtime/runtimeContext.ts
package runtime

import (
	"github.com/linanwanttodo/TNT/internal/core/realm"
	coreruntime "github.com/linanwanttodo/TNT/internal/core/subagent/runtime"
)

// RuntimeContext 是一次委派运行的运行时上下文。
type RuntimeContext struct {
	// RealmID 是委派运行自己的 realm（团队 realm 或从根分叉的子 realm）。
	RealmID coreruntime.RealmID
	// ParentContext 是父运行上下文。
	ParentContext coreruntime.AgentRunContext
}

// RealmTreeForker 是 realmTree 的最小分叉接口（core/realm.RealmTree 满足它）。
type RealmTreeForker interface {
	Fork(parent realm.RealmID) (realm.RealmID, error)
}

// ResolveRuntimeContext 为委派运行从父 realm 分叉出自己的子 realm。
//
// shortcut: coreruntime.AgentRunContext 当前没有 realmId 字段（core/subagent 的
// 完整上下文尚未接入本包），因此始终从 ROOT_REALM 分叉；接入完整运行上下文
// 后应改为读取父上下文的 realmId。
func ResolveRuntimeContext(parentContext coreruntime.AgentRunContext, realmTree RealmTreeForker) RuntimeContext {
	parentRealm := realm.RootRealm
	realmID, err := realmTree.Fork(parentRealm)
	if err != nil {
		realmID = parentRealm
	}
	return RuntimeContext{RealmID: coreruntime.RealmID(realmID), ParentContext: parentContext}
}
