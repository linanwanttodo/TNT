// 权限审计日志与提示管理器的审计行为测试。
//
// 来源：core/permissions/auditLog.vitest.ts
package permissions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func startPermissionRequest(t *testing.T, manager *ToolPermissionManager, call ToolCallRequest, timeoutMs int, options PermissionRequestOptions) (string, <-chan PermissionRequestResult) {
	t.Helper()
	eventCh := make(chan string, 1)
	manager.On("permissionRequested", func(payload map[string]any) {
		if id, ok := payload["requestId"].(string); ok {
			eventCh <- id
		}
	})
	resultCh := make(chan PermissionRequestResult, 1)
	go func() {
		resultCh <- manager.RequestPermission(call, timeoutMs, options)
	}()
	select {
	case id := <-eventCh:
		return id, resultCh
	case <-time.After(2 * time.Second):
		t.Fatal("permission request was never emitted")
		return "", nil
	}
}

func readAuditSession(sessionID string) []PermissionAuditEntry {
	return ReadPermissionAudit(PermissionAuditQuery{SessionID: sessionID})
}

func TestPermissionAuditRecordsApprovalWithCall(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", root)
	currentSession := "session-a"
	manager := NewToolPermissionManager(ToolPermissionManagerOptions{
		SessionIDProvider: func() string { return currentSession },
	})

	id, pending := startPermissionRequest(t, manager, ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status"}}, DefaultPermissionTimeoutMs, PermissionRequestOptions{})
	if !manager.ApproveRequest(id, true) {
		t.Fatal("ApproveRequest returned false")
	}
	<-pending

	if _, err := os.Stat(PermissionAuditPath()); err != nil {
		t.Fatalf("audit file missing: %v", err)
	}
	entries := readAuditSession(currentSession)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	entry := entries[0]
	if entry.SessionID != "session-a" || entry.ToolName != "Bash" || entry.Decision != AuditApproved || !entry.Remember {
		t.Fatalf("unexpected entry: %+v", entry)
	}
	if !strings.Contains(entry.Arguments, "git status") {
		t.Fatalf("arguments missing command: %q", entry.Arguments)
	}
	if !regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T`).MatchString(entry.Timestamp) {
		t.Fatalf("unexpected timestamp: %q", entry.Timestamp)
	}
}

func TestPermissionAuditRecordsDenial(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	manager := NewToolPermissionManager(ToolPermissionManagerOptions{})
	id, pending := startPermissionRequest(t, manager, ToolCallRequest{Name: "Write", Arguments: map[string]any{"file_path": "/etc/passwd"}}, DefaultPermissionTimeoutMs, PermissionRequestOptions{})
	if !manager.RejectRequest(id, false) {
		t.Fatal("RejectRequest returned false")
	}
	<-pending
	entries := ReadPermissionAudit(PermissionAuditQuery{})
	if len(entries) == 0 || entries[0].ToolName != "Write" || entries[0].Decision != AuditDenied {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}

func TestPermissionAuditRecordsTimeoutAsRefusal(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	manager := NewToolPermissionManager(ToolPermissionManagerOptions{})
	result := manager.RequestPermission(ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "rm -rf build"}}, 5, PermissionRequestOptions{})
	if !result.TimedOut {
		t.Fatalf("expected timeout, got %+v", result)
	}
	entries := ReadPermissionAudit(PermissionAuditQuery{})
	if len(entries) == 0 || entries[0].ToolName != "Bash" || entries[0].Decision != AuditTimedOut {
		t.Fatalf("unexpected entries: %+v", entries)
	}
}

func TestPermissionAuditFiltersBySession(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	currentSession := "session-a"
	manager := NewToolPermissionManager(ToolPermissionManagerOptions{
		SessionIDProvider: func() string { return currentSession },
	})
	id, first := startPermissionRequest(t, manager, ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "one"}}, DefaultPermissionTimeoutMs, PermissionRequestOptions{})
	manager.ApproveRequest(id, false)
	<-first

	currentSession = "session-b"
	id2, second := startPermissionRequest(t, manager, ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "two"}}, DefaultPermissionTimeoutMs, PermissionRequestOptions{})
	manager.RejectRequest(id2, false)
	<-second

	if got := readAuditSession(currentSession); len(got) != 1 {
		t.Fatalf("session filter expected 1, got %d", len(got))
	}
	if got := ReadPermissionAudit(PermissionAuditQuery{}); len(got) != 2 {
		t.Fatalf("all entries expected 2, got %d", len(got))
	}
	limit := 1
	limited := ReadPermissionAudit(PermissionAuditQuery{Limit: &limit})
	if len(limited) != 1 || !strings.Contains(limited[0].Arguments, "two") {
		t.Fatalf("limit filter unexpected: %+v", limited)
	}
}

func TestPermissionAuditSkipsTornLinesAndCapsArguments(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	RecordPermissionDecision(RecordPermissionDecisionInput{
		SessionID: "session-a",
		ToolName:  "Bash",
		Decision:  AuditApproved,
		ToolArgs:  map[string]any{"command": strings.Repeat("x", 5000)},
	})
	f, err := os.OpenFile(PermissionAuditPath(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("{torn json\n")
	_ = f.Close()

	entries := ReadPermissionAudit(PermissionAuditQuery{})
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if !strings.Contains(entries[0].Arguments, "... [truncated]") {
		t.Fatalf("arguments were not truncated: %q", entries[0].Arguments)
	}
	if len(entries[0].Arguments) > 4020 {
		t.Fatalf("arguments too long: %d", len(entries[0].Arguments))
	}
}

func TestPermissionAuditCanBeHeldOff(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	disabled := false
	quiet := NewToolPermissionManager(ToolPermissionManagerOptions{Audit: &disabled})
	id, pending := startPermissionRequest(t, quiet, ToolCallRequest{Name: "Bash", Arguments: map[string]any{"command": "git status"}}, DefaultPermissionTimeoutMs, PermissionRequestOptions{})
	quiet.ApproveRequest(id, false)
	<-pending
	if entries := ReadPermissionAudit(PermissionAuditQuery{}); len(entries) != 0 {
		t.Fatalf("expected no entries, got %+v", entries)
	}
}

func TestPermissionAuditRecordsAutomaticSourceAndCappedReason(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	RecordPermissionDecision(RecordPermissionDecisionInput{
		SessionID: "session-a",
		ToolName:  "Bash",
		Decision:  AuditDenied,
		Source:    AuditSourceAuto,
		Mode:      "auto",
		Reason:    "blocked: " + strings.Repeat("why ", 400),
		ToolArgs:  map[string]any{"command": "rm -rf build"},
	})
	entries := readAuditSession("session-a")
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	entry := entries[0]
	if entry.ToolName != "Bash" || entry.Decision != AuditDenied || entry.Source != AuditSourceAuto || entry.Mode != "auto" {
		t.Fatalf("unexpected entry: %+v", entry)
	}
	if !strings.Contains(entry.Reason, "blocked: why") {
		t.Fatalf("reason missing: %q", entry.Reason)
	}
	if len(entry.Reason) > 1020 {
		t.Fatalf("reason too long: %d", len(entry.Reason))
	}
}

func TestPermissionAuditFiltersByInclusiveBounds(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	timestamps := []string{
		"2026-12-20T10:00:00.000Z",
		"2026-12-21T10:00:00.000Z",
		"2026-12-22T10:00:00.000Z",
		"2026-12-23T10:00:00.000Z",
	}
	if err := os.MkdirAll(filepath.Dir(PermissionAuditPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	var lines []string
	for index, timestamp := range timestamps {
		payload, _ := json.Marshal(map[string]any{
			"timestamp": timestamp,
			"sessionId": "session-a",
			"toolName":  "Tool" + string(rune('0'+index)),
			"decision":  "approved",
		})
		lines = append(lines, string(payload))
	}
	if err := os.WriteFile(PermissionAuditPath(), []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	toolNames := func(query PermissionAuditQuery) []string {
		out := []string{}
		for _, entry := range ReadPermissionAudit(query) {
			out = append(out, entry.ToolName)
		}
		return out
	}
	since := mustParseMs(t, "2026-12-21T10:00:00.000Z")
	until := mustParseMs(t, "2026-12-22T10:00:00.000Z")
	if got := toolNames(PermissionAuditQuery{Since: &since, Until: &until}); strings.Join(got, ",") != "Tool1,Tool2" {
		t.Fatalf("since/until window got %v", got)
	}
	if got := toolNames(PermissionAuditQuery{Since: &since}); strings.Join(got, ",") != "Tool1,Tool2,Tool3" {
		t.Fatalf("since only got %v", got)
	}
	until21 := mustParseMs(t, "2026-12-21T10:00:00.000Z")
	if got := toolNames(PermissionAuditQuery{Until: &until21}); strings.Join(got, ",") != "Tool0,Tool1" {
		t.Fatalf("until only got %v", got)
	}
	if got := toolNames(PermissionAuditQuery{Since: &since, SessionID: "session-b"}); len(got) != 0 {
		t.Fatalf("session filter got %v", got)
	}
}

func mustParseMs(t *testing.T, value string) int64 {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.UnixMilli()
}

func TestPermissionAuditRedactsSecretsInArguments(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	manager := NewToolPermissionManager(ToolPermissionManagerOptions{})
	secret := "sk-" + "testkey" + "1234567890"
	id, pending := startPermissionRequest(t, manager, ToolCallRequest{
		Name:      "Bash",
		Arguments: map[string]any{"command": `curl -H "Authorization: Bearer ` + secret + `"`},
	}, DefaultPermissionTimeoutMs, PermissionRequestOptions{})
	manager.ApproveRequest(id, false)
	<-pending
	limit := 1
	entries := ReadPermissionAudit(PermissionAuditQuery{Limit: &limit})
	if len(entries) == 0 {
		t.Fatal("expected an entry")
	}
	recorded := entries[0].Arguments
	if strings.Contains(recorded, secret) {
		t.Fatalf("secret leaked: %q", recorded)
	}
	if !strings.Contains(recorded, "REDACTED") {
		t.Fatalf("expected REDACTED placeholder: %q", recorded)
	}
}

func TestPermissionAuditSkipsUnparseableTimestampsWhenBounded(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	if err := os.MkdirAll(filepath.Dir(PermissionAuditPath()), 0o700); err != nil {
		t.Fatal(err)
	}
	records := []string{
		`{"timestamp":"not-a-date","sessionId":"session-a","toolName":"Bad","decision":"approved"}`,
		`{"timestamp":"2026-12-22T10:00:00.000Z","sessionId":"session-a","toolName":"Good","decision":"approved"}`,
	}
	if err := os.WriteFile(PermissionAuditPath(), []byte(strings.Join(records, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	zero := int64(0)
	names := []string{}
	for _, entry := range ReadPermissionAudit(PermissionAuditQuery{Since: &zero}) {
		names = append(names, entry.ToolName)
	}
	if strings.Join(names, ",") != "Good" {
		t.Fatalf("bounded read got %v", names)
	}
	if entries := ReadPermissionAudit(PermissionAuditQuery{}); len(entries) != 2 {
		t.Fatalf("unbounded read expected 2, got %d", len(entries))
	}
}
