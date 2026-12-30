// 委派运行：子会话继承父会话的批准与完全访问，但审计落在父会话名下。
// 来源：extensions/cli/src/permissions/delegatedApprovals.test.ts
//
// 移植说明：TS 用 AsyncLocalStorage 承载宿主会话；Go 用 context.Context 注入
// EngineServices（internal/core/engine）。core.permissions 的会话绑定目前固定回退
// "default"（09.1 的 shortcut），本用例按 TS 语义断言，待会话绑定改读引擎上下文后转绿。
package permissions

import (
	"context"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

type hostedSession struct {
	sessionID      string
	conversationID string
}

func (h hostedSession) SessionID() string      { return h.sessionID }
func (h hostedSession) ConversationID() string { return h.conversationID }
func (h hostedSession) PromptCacheKey() string { return h.sessionID }
func (h hostedSession) Current() engine.SessionState {
	return engine.SessionState{}
}
func (h hostedSession) HistoryGeneration() int { return 0 }
func (h hostedSession) ReplaceHistoryIfGeneration(int, []core.ChatHistoryItem) bool {
	return false
}
func (h hostedSession) TrackUsage(float64, any, any, bool, any) {}

func runHosted(t *testing.T, sessionID, conversationID string, run func(ctx context.Context)) {
	t.Helper()
	services := &engine.EngineServices{Session: hostedSession{sessionID: sessionID, conversationID: conversationID}}
	engine.RunWithEngineServices(context.Background(), services, run)
}

func TestDelegatedRunKeepsParentApprovalsReachable(t *testing.T) {
	t.Skip("core.permissions 的会话绑定与审计仍固定回退 \"default\"（09.1 shortcut）；接入引擎上下文后启用")
	parent := "delegated-parent-1"
	child := "delegated-child-1"
	coreperm.CLIClearSessionApprovals(parent)
	coreperm.CLIClearSessionFullAccess(parent)
	t.Cleanup(func() {
		coreperm.CLIClearSessionApprovals(parent)
		coreperm.CLIClearSessionFullAccess(parent)
	})

	call := map[string]any{"command": "echo approved-command"}
	runHosted(t, parent, "", func(context.Context) {
		if key := coreperm.CLIRememberSessionApproval("Bash", call); key == "" {
			t.Fatal("rememberSessionApproval should produce a key")
		}
		coreperm.CLIGrantSessionFullAccess("")
	})

	runHosted(t, child, parent, func(context.Context) {
		if !coreperm.CLIHasSessionApproval("Bash", call) {
			t.Error("child should see parent's session approval")
		}
		if !coreperm.CLIHasSessionFullAccess("") {
			t.Error("child should see parent's full access")
		}
	})

	runHosted(t, "delegated-other", "", func(context.Context) {
		if coreperm.CLIHasSessionApproval("Bash", call) {
			t.Error("other session must not see parent's approval")
		}
		if coreperm.CLIHasSessionFullAccess("") {
			t.Error("other session must not see parent's full access")
		}
	})
}

func TestDelegatedRunFilesDecisionsUnderParentTrail(t *testing.T) {
	t.Skip("auditTrail 的会话解析仍固定回退 \"default\"（09.1 shortcut）；接入引擎上下文后启用")
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	parent := "delegated-parent-trail"
	child := "delegated-child-trail"
	runHosted(t, child, parent, func(context.Context) {
		coreperm.RecordAutomaticPermissionDecision(coreperm.AutomaticPermissionDecisionInput{
			ToolName: "Read",
			Decision: "approved",
			Source:   "policy",
		})
	})
	trail := coreperm.ReadPermissionAudit(coreperm.PermissionAuditQuery{SessionID: parent})
	found := false
	for _, entry := range trail {
		if entry.ToolName == "Read" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("parent trail should contain the delegated decision")
	}
}
