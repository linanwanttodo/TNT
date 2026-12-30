// 记录无人回答的决定（auto 分类器、策略拒绝或 headless 拒绝）到审计日志。
//
// 来源：core/permissions/auditTrail.ts
package permissions

// AutomaticPermissionDecisionInput 是自动决定的输入。
type AutomaticPermissionDecisionInput struct {
	ToolName string
	ToolArgs any
	Decision PermissionAuditDecision
	Source   PermissionAuditSource
	Mode     string
	Reason   string
}

// resolveAuditSessionID 解析当前会话 id；会话模块缺失时回退 "default"。
// shortcut: 会话单例（core/session）尚未落盘，这里固定回退 "default"；会话包落盘后改为调用其 currentSessionId。
func resolveAuditSessionID() string {
	return "default"
}

// RecordAutomaticPermissionDecision 记录无人回答的权限决定，与会话查询保持一致。
func RecordAutomaticPermissionDecision(input AutomaticPermissionDecisionInput) {
	RecordPermissionDecision(RecordPermissionDecisionInput{
		SessionID: resolveAuditSessionID(),
		ToolName:  input.ToolName,
		Decision:  input.Decision,
		Source:    input.Source,
		Mode:      input.Mode,
		Reason:    input.Reason,
		ToolArgs:  input.ToolArgs,
	})
}
