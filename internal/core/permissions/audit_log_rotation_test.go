package permissions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPermissionAuditRotatesAtCap(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", root)
	path := PermissionAuditPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := file.Truncate(auditLogMaxBytes); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	_ = file.Close()

	RecordPermissionDecision(RecordPermissionDecisionInput{
		SessionID: "session-rotate",
		ToolName:  "Bash",
		Decision:  AuditApproved,
		Source:    AuditSourceManual,
	})

	if _, err := os.Stat(path + ".1"); err != nil {
		t.Fatalf("permissions.jsonl was not rotated: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 1 || !strings.Contains(lines[0], "session-rotate") {
		t.Fatalf("active audit file = %q, want only the new record", string(raw))
	}
}

func TestReadPermissionAuditIncludesRotatedFiles(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", root)
	path := PermissionAuditPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	oldLine := `{"timestamp":"2027-01-01T00:00:00.000Z","sessionId":"older","toolName":"Read","decision":"approved"}` + "\n"
	newLine := `{"timestamp":"2027-01-02T00:00:00.000Z","sessionId":"newer","toolName":"Bash","decision":"approved"}` + "\n"
	if err := os.WriteFile(path+".1", []byte(oldLine), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(newLine), 0o600); err != nil {
		t.Fatal(err)
	}

	entries := ReadPermissionAudit(PermissionAuditQuery{})
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].SessionID != "older" || entries[1].SessionID != "newer" {
		t.Fatalf("entry order = %q, %q; want older then newer", entries[0].SessionID, entries[1].SessionID)
	}
}
