// `tnt audit` 的测试：JSON/表格输出、会话与时间过滤、缺会话与非法时间参数。
//
// 来源：extensions/cli/src/commands/audit.test.ts
package commands

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

func captureStdout(t *testing.T, fn func()) string {
	t.Helper()
	original := os.Stdout
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatalf("pipe: %v", err)
	}
	os.Stdout = writer
	defer func() { os.Stdout = original }()
	fn()
	_ = writer.Close()
	data, _ := io.ReadAll(reader)
	_ = reader.Close()
	return string(data)
}

type auditFixture struct {
	root        string
	sessionID   string
	originalDir func() string
}

func setupAuditTest(t *testing.T) *auditFixture {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", root)
	fixture := &auditFixture{root: root, sessionID: "session-a"}
	originalResolver := currentOrLatestSessionID
	currentOrLatestSessionID = func() string { return fixture.sessionID }
	t.Cleanup(func() {
		currentOrLatestSessionID = originalResolver
	})
	return fixture
}

func recordAudit(fixture *auditFixture, toolName, command, sessionID string, source permissions.PermissionAuditSource) {
	if sessionID == "" {
		sessionID = "session-a"
	}
	permissions.RecordPermissionDecision(permissions.RecordPermissionDecisionInput{
		SessionID: sessionID,
		ToolName:  toolName,
		Decision:  permissions.AuditApproved,
		Source:    source,
		ToolArgs:  map[string]any{"command": command},
	})
}

func appendAuditEntry(t *testing.T, fixture *auditFixture, timestamp, command string) {
	t.Helper()
	dir := filepath.Join(fixture.root, "audit")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	line, _ := json.Marshal(map[string]any{
		"timestamp": timestamp,
		"sessionId": "session-a",
		"toolName":  "Bash",
		"decision":  "approved",
		"arguments": `{"command":"` + command + `"}`,
	})
	file, err := os.OpenFile(filepath.Join(dir, "permissions.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatalf("open audit log: %v", err)
	}
	defer file.Close()
	_, _ = file.Write(append(line, '\n'))
}

func auditStrPtr(value string) *string { return &value }

func TestAuditCommand(t *testing.T) {
	t.Run("prints the trail as JSON", func(t *testing.T) {
		fixture := setupAuditTest(t)
		recordAudit(fixture, "Bash", "git status", "session-a", "")
		output := captureStdout(t, func() {
			if err := AuditCommand(AuditOptions{JSON: true}); err != nil {
				t.Fatalf("audit: %v", err)
			}
		})
		var entries []map[string]any
		if err := json.Unmarshal([]byte(output), &entries); err != nil {
			t.Fatalf("parse output %q: %v", output, err)
		}
		if len(entries) != 1 {
			t.Fatalf("entries = %d, want 1", len(entries))
		}
		if entries[0]["toolName"] != "Bash" || entries[0]["decision"] != "approved" {
			t.Errorf("entry = %v", entries[0])
		}
		arguments, _ := entries[0]["arguments"].(string)
		if !strings.Contains(arguments, "git status") {
			t.Errorf("arguments = %q, want git status", arguments)
		}
	})

	t.Run("filters by session and limits the newest entries", func(t *testing.T) {
		fixture := setupAuditTest(t)
		recordAudit(fixture, "Bash", "one", "session-a", "")
		recordAudit(fixture, "Bash", "two", "session-b", "")
		recordAudit(fixture, "Bash", "three", "session-a", "")
		output := captureStdout(t, func() {
			if err := AuditCommand(AuditOptions{JSON: true, SessionRequested: true, SessionID: "session-a", Limit: auditStrPtr("1")}); err != nil {
				t.Fatalf("audit: %v", err)
			}
		})
		var entries []map[string]any
		if err := json.Unmarshal([]byte(output), &entries); err != nil {
			t.Fatalf("parse output %q: %v", output, err)
		}
		if len(entries) != 1 {
			t.Fatalf("entries = %d, want 1", len(entries))
		}
		arguments, _ := entries[0]["arguments"].(string)
		if !strings.Contains(arguments, "three") {
			t.Errorf("arguments = %q, want three", arguments)
		}
	})

	t.Run("filters by the current session when no id is given", func(t *testing.T) {
		fixture := setupAuditTest(t)
		recordAudit(fixture, "Bash", "one", "session-a", "")
		recordAudit(fixture, "Bash", "two", "session-b", "")
		output := captureStdout(t, func() {
			if err := AuditCommand(AuditOptions{JSON: true, SessionRequested: true}); err != nil {
				t.Fatalf("audit: %v", err)
			}
		})
		var entries []map[string]any
		if err := json.Unmarshal([]byte(output), &entries); err != nil {
			t.Fatalf("parse output %q: %v", output, err)
		}
		if len(entries) != 1 {
			t.Fatalf("entries = %d, want 1", len(entries))
		}
		arguments, _ := entries[0]["arguments"].(string)
		if !strings.Contains(arguments, "one") {
			t.Errorf("arguments = %q, want one", arguments)
		}
	})

	t.Run("shows nothing when a session is requested but none can be named", func(t *testing.T) {
		fixture := setupAuditTest(t)
		recordAudit(fixture, "Bash", "one", "session-a", "")
		fixture.sessionID = ""
		output := captureStdout(t, func() {
			if err := AuditCommand(AuditOptions{JSON: true, SessionRequested: true}); err != nil {
				t.Fatalf("audit: %v", err)
			}
		})
		var entries []any
		if err := json.Unmarshal([]byte(output), &entries); err != nil {
			t.Fatalf("parse output %q: %v", output, err)
		}
		if len(entries) != 0 {
			t.Errorf("entries = %v, want []", entries)
		}
	})

	t.Run("prints a table and a message when nothing was recorded", func(t *testing.T) {
		fixture := setupAuditTest(t)
		empty := captureStdout(t, func() {
			if err := AuditCommand(AuditOptions{}); err != nil {
				t.Fatalf("audit: %v", err)
			}
		})
		if !strings.Contains(empty, "No permission decisions") {
			t.Errorf("output = %q, want no-entries message", empty)
		}

		recordAudit(fixture, "Write", "file.txt", "session-a", "")
		full := captureStdout(t, func() {
			if err := AuditCommand(AuditOptions{}); err != nil {
				t.Fatalf("audit: %v", err)
			}
		})
		for _, fragment := range []string{"Timestamp", "Source", "Write", "file.txt"} {
			if !strings.Contains(full, fragment) {
				t.Errorf("output missing %q: %s", fragment, full)
			}
		}
	})

	t.Run("shows the decision source and falls back to manual for older entries", func(t *testing.T) {
		fixture := setupAuditTest(t)
		recordAudit(fixture, "Bash", "auto-command", "session-a", permissions.AuditSourceAuto)
		recordAudit(fixture, "Bash", "policy-command", "session-a", permissions.AuditSourcePolicy)
		recordAudit(fixture, "Write", "legacy-command", "session-a", "")
		output := captureStdout(t, func() {
			if err := AuditCommand(AuditOptions{}); err != nil {
				t.Fatalf("audit: %v", err)
			}
		})
		lines := strings.Split(strings.TrimSpace(output), "\n")
		if len(lines) < 4 {
			t.Fatalf("lines = %q", lines)
		}
		header, rows := lines[0], lines[1:]
		if !strings.Contains(header, "Source") {
			t.Errorf("header = %q, want Source", header)
		}
		if !regexp.MustCompile(`  auto   `).MatchString(rows[0]) || !strings.Contains(rows[0], "auto-command") {
			t.Errorf("auto row = %q", rows[0])
		}
		if !regexp.MustCompile(`  policy `).MatchString(rows[1]) || !strings.Contains(rows[1], "policy-command") {
			t.Errorf("policy row = %q", rows[1])
		}
		if !regexp.MustCompile(`  manual `).MatchString(rows[2]) || !strings.Contains(rows[2], "legacy-command") {
			t.Errorf("manual row = %q", rows[2])
		}
	})

	t.Run("filters by inclusive --since and --until and keeps JSON unchanged", func(t *testing.T) {
		fixture := setupAuditTest(t)
		appendAuditEntry(t, fixture, "2026-12-20T10:00:00.000Z", "before")
		appendAuditEntry(t, fixture, "2026-12-21T10:00:00.000Z", "start")
		appendAuditEntry(t, fixture, "2026-12-22T10:00:00.000Z", "end")
		appendAuditEntry(t, fixture, "2026-12-23T10:00:00.000Z", "after")
		output := captureStdout(t, func() {
			if err := AuditCommand(AuditOptions{
				JSON:  true,
				Since: auditStrPtr("2026-12-21T10:00:00Z"),
				Until: auditStrPtr("2026-12-22T10:00:00Z"),
			}); err != nil {
				t.Fatalf("audit: %v", err)
			}
		})
		var entries []map[string]any
		if err := json.Unmarshal([]byte(output), &entries); err != nil {
			t.Fatalf("parse output %q: %v", output, err)
		}
		got := []string{}
		for _, entry := range entries {
			got = append(got, entry["arguments"].(string))
		}
		want := []string{`{"command":"start"}`, `{"command":"end"}`}
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("arguments = %v, want %v", got, want)
		}
		if _, exists := entries[0]["source"]; exists {
			t.Errorf("entry has source: %v", entries[0])
		}
	})

	t.Run("rejects invalid --since and --until values", func(t *testing.T) {
		setupAuditTest(t)
		err := AuditCommand(AuditOptions{Since: auditStrPtr("not-a-date")})
		if err == nil || err.Error() != `Error: --since expects a valid date or time, got "not-a-date".` {
			t.Errorf("since err = %v", err)
		}
		err = AuditCommand(AuditOptions{Until: auditStrPtr("2026-99-99")})
		if err == nil || err.Error() != `Error: --until expects a valid date or time, got "2026-99-99".` {
			t.Errorf("until err = %v", err)
		}
	})
}
