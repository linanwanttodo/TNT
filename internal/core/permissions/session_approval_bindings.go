// CLI 绑定：以 CLI 会话单例为键的共享批准存储。
//
// 来源：core/permissions/sessionApprovalBindings.ts
package permissions

// resolveCLISessionID 懒解析 CLI 会话 id；会话模块缺失时回退 "default"。
// shortcut: core/session 尚未落盘，这里固定回退 "default"；落盘后改为调用其 currentSessionId。
func resolveCLISessionID() string {
	return "default"
}

// CliSessionApprovalStore 是 CLI 绑定的批准存储。
var CliSessionApprovalStore = NewSessionApprovalStore(SessionApprovalStoreOptions{
	SessionIDProvider: resolveCLISessionID,
	Boundary:          DefaultWorkspaceBoundary,
})

// CLISessionApprovalKey 是绑定入口的批准键计算。
// 注：TS 与核心导出同名，Go 同包内改用 CLI 前缀。
func CLISessionApprovalKey(toolName string, toolArgs any) string {
	return CliSessionApprovalStore.Key(toolName, toolArgs)
}

// CLIRememberSessionApproval 是绑定入口的记住批准。
func CLIRememberSessionApproval(toolName string, toolArgs any) string {
	return CliSessionApprovalStore.Remember(toolName, toolArgs, "")
}

// CLIHasSessionApproval 是绑定入口的批准查询。
func CLIHasSessionApproval(toolName string, toolArgs any) bool {
	return CliSessionApprovalStore.Has(toolName, toolArgs, "")
}

// CLISessionApprovalKeys 是绑定入口的批准键列表。
func CLISessionApprovalKeys() []string {
	return CliSessionApprovalStore.Keys("")
}

// CLIGrantSessionFullAccess 是绑定入口的完全访问授予。
func CLIGrantSessionFullAccess(sessionID string) {
	CliSessionApprovalStore.GrantFullAccess(sessionID)
}

// CLIHasSessionFullAccess 是绑定入口的完全访问查询。
func CLIHasSessionFullAccess(sessionID string) bool {
	return CliSessionApprovalStore.HasFullAccess(sessionID)
}

// CLIClearSessionFullAccess 是绑定入口的完全访问清理。
func CLIClearSessionFullAccess(sessionID string) {
	CliSessionApprovalStore.ClearFullAccess(sessionID)
}

// CLIClearSessionApprovals 是绑定入口的会话批准清理。
func CLIClearSessionApprovals(sessionID string) {
	CliSessionApprovalStore.Clear(sessionID)
}
