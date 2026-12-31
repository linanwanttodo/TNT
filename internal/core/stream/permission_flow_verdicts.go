// 权限判定的纯函数部分：hook allow 改写、headless 拒绝与用户提示结果转忠告。
//
// 来源：core/stream/permissionFlow.verdicts.ts
package stream

import (
	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

// PermissionApprovalResult 是一次权限判定结果。
type PermissionApprovalResult struct {
	// UpdatedArguments 是 hook 改写后的输入，已由规则层判定。
	UpdatedArguments any
	Message          *string
	// DenialReason 是拒绝来源："user" 或 "policy"。
	DenialReason string
	Approved     bool
	// StopStream 表示界面拒绝并要求停止本轮。
	StopStream bool
	// Code 是稳定拒绝码（permissions.Refusal*），供无头输出统计 permission_denials。
	Code string
}

// HookAllowVerdict 处理 PermissionRequest hook 返回的 allow。
// 改写不算绕过：规则层会判定真正执行的输入，hook 不能借此把被拒调用偷渡过去；
// "ask" 判定不需要再弹窗——hook 的 allow 就是 ask 的答案。
func HookAllowVerdict(
	updatedInput map[string]any,
	toolCall PreprocessedToolCall,
	perms ToolPermissions,
	engine PermissionEngine,
	callerTable bool,
) PermissionApprovalResult {
	if updatedInput == nil {
		return PermissionApprovalResult{Approved: true}
	}
	rewrittenCall := toolCall
	rewrittenCall.Arguments = updatedInput
	var rewrittenCheck PermissionCheckResult
	if engine != nil && !callerTable {
		rewrittenCheck = engine.Check(rewrittenCall)
	} else {
		rewrittenCheck = CheckToolPermission(permissions.ToolCallRequest{
			Name:      rewrittenCall.Name,
			Arguments: updatedInput,
		}, perms)
	}
	if rewrittenCheck.Permission == permissions.PermissionExclude {
		return PermissionApprovalResult{
			Approved:     false,
			DenialReason: "policy",
			Message:      rewrittenCheck.Reason,
			Code:         permissions.RefusalDenyRule,
		}
	}
	return PermissionApprovalResult{
		Approved:         true,
		UpdatedArguments: updatedInput,
	}
}

// HeadlessAskRefusal 在 headless 且没有 auto/完全访问时拒绝 ask 判定：
// ask 工具在 headless 已被排除，走到这里的只会是策略判定落到 ask 或 hook 升级，无人可答就拒绝。
func HeadlessAskRefusal(
	isHeadless bool,
	autoActive bool,
	fullAccessApplies bool,
	permissionCheck PermissionCheckResult,
) *PermissionApprovalResult {
	if !isHeadless || autoActive || fullAccessApplies {
		return nil
	}
	return &PermissionApprovalResult{
		Approved:     false,
		DenialReason: "policy",
		Message:      permissionCheck.Reason,
		Code:         permissions.RefusalUnattended,
	}
}

// PromptVerdict 把用户对权限提示的回答转成判定。
func PromptVerdict(promptResult permissions.PermissionRequestResult) PermissionApprovalResult {
	if promptResult.Approved {
		return PermissionApprovalResult{Approved: true}
	}
	var message *string
	switch {
	case promptResult.TimedOut:
		text := "Permission request timed out unanswered."
		message = &text
	case promptResult.Aborted:
		text := "Permission request cancelled."
		message = &text
	}
	return PermissionApprovalResult{
		Approved:     false,
		DenialReason: "user",
		Message:      message,
		StopStream:   promptResult.StopStream,
		Code:         permissions.RefusalDeclined,
	}
}
