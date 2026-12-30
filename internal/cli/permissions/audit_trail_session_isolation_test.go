// 会话级权限审计隔离测试：同一进程服务多个会话时，各会话的决定只出现在自己的过滤结果里。
//
// 来源：extensions/cli/src/permissions/auditTrail.sessionIsolation.test.ts
package permissions

import (
	"testing"
)

func TestPermissionTrailOfOneSessionStaysOutOfAnother(t *testing.T) {
	// shortcut: TS 用 runWithEngineServices（extensions/cli/src/engine/context.ts，batch 17.7）
	// 与 core/session（batch 14.2）的 currentSessionId 来区分同进程内的多个会话；
	// Go 侧这两个包尚未落盘，core/permissions/audit_trail.go 的 resolveAuditSessionID 目前固定返回 "default"。
	// 待会话上下文落盘并给 auditTrail 提供会话注入点后，在本用例里分别为 audit-session-a / audit-session-b
	// 记录自动决定并断言 ReadPermissionAudit 按 SessionID 过滤只会读到各自那一条。
	t.Skip("会话上下文未落盘（core/session 14.2、engine/context 17.7），审计会话 id 解析尚为占位")
}
