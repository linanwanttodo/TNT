// CLI 权限管理器的审计绑定测试：回答权限提示后按 CLI 会话 id 写入审计日志。
//
// 来源：extensions/cli/src/permissions/cliAuditTrail.test.ts
package permissions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestCLIPermissionManagerAuditBindingRecordsAnsweredPrompt(t *testing.T) {
	testRoot := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", testRoot)
	t.Setenv("TNT_TEST_SESSION_ID", "session-cli-audit")

	manager := coreperm.ToolPermissionManagerInstance
	// shortcut: CLI 会话 id 绑定依赖 core/engine/context（batch 17.7）与 core/session（batch 14.2）；
	// 这两包落盘前，测试显式把管理器会话查询接到 TNT_TEST_SESSION_ID，与 TS 的 currentEngineConversationId 路径等价。
	manager.SetSessionIDProvider(func() string {
		if value := os.Getenv("TNT_TEST_SESSION_ID"); value != "" {
			return value
		}
		return "default"
	})
	t.Cleanup(func() { manager.SetSessionIDProvider(nil) })

	resultCh := make(chan coreperm.PermissionRequestResult, 1)
	go func() {
		resultCh <- manager.RequestPermission(
			coreperm.ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status"}},
			0,
			coreperm.PermissionRequestOptions{},
		)
	}()

	var requestID string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ids := manager.GetPendingRequestIDs(); len(ids) > 0 {
			requestID = ids[0]
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if requestID == "" {
		t.Fatal("permission request never became pending")
	}
	if !manager.ApproveRequest(requestID, false) {
		t.Fatal("ApproveRequest returned false")
	}
	select {
	case <-resultCh:
	case <-time.After(5 * time.Second):
		t.Fatal("permission request did not settle")
	}

	file := filepath.Join(testRoot, "audit", "permissions.jsonl")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("audit file missing: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected 1 audit line, got %d", len(lines))
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("audit line not JSON: %v", err)
	}
	if entry["sessionId"] != "session-cli-audit" {
		t.Errorf("sessionId = %v, want session-cli-audit", entry["sessionId"])
	}
	if entry["toolName"] != "Bash" {
		t.Errorf("toolName = %v, want Bash", entry["toolName"])
	}
	if entry["decision"] != "approved" {
		t.Errorf("decision = %v, want approved", entry["decision"])
	}
	if entry["source"] != "manual" {
		t.Errorf("source = %v, want manual", entry["source"])
	}
	arguments, _ := entry["arguments"].(string)
	if !strings.Contains(arguments, "git status") {
		t.Errorf("arguments = %q, want to contain git status", arguments)
	}
}
