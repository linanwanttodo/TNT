package config

import (
	"os"
	"path/filepath"
	"testing"
)

func writeTrustFixture(t *testing.T, root, rel, content string) string {
	t.Helper()
	file := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestTrustLedgerListAndUntrust(t *testing.T) {
	globalDir := t.TempDir()
	project := t.TempDir()
	writeTrustFixture(t, project, filepath.Join(".tnt", "settings.json"), `{"ui":{"codeWrap":true}}`)

	if err := TrustProjectIn(project, globalDir); err != nil {
		t.Fatalf("TrustProjectIn: %v", err)
	}
	list := ListTrustedProjects(globalDir)
	if len(list) != 1 || list[0].Status != "trusted" || list[0].Path != projectKey(project) {
		t.Fatalf("unexpected trusted list: %+v", list)
	}
	if len(list[0].ConfigFiles) != 1 || list[0].ConfigFiles[0] != filepath.Join(".tnt", "settings.json") {
		t.Fatalf("unexpected config files: %+v", list[0].ConfigFiles)
	}

	writeTrustFixture(t, project, filepath.Join(".tnt", "settings.json"), `{"ui":{"codeWrap":false}}`)
	if list = ListTrustedProjects(globalDir); len(list) != 1 || list[0].Status != "changed" {
		t.Fatalf("expected changed status, got %+v", list)
	}

	removed, err := UntrustProject(project, globalDir)
	if err != nil {
		t.Fatalf("UntrustProject: %v", err)
	}
	if !removed {
		t.Fatal("expected trust entry to be removed")
	}
	if got := ListTrustedProjects(globalDir); len(got) != 0 {
		t.Fatalf("expected empty trust list, got %+v", got)
	}
}

func TestProjectProgramLedgerLifecycle(t *testing.T) {
	globalDir := t.TempDir()
	project := t.TempDir()
	settingsFile := writeTrustFixture(t, project, filepath.Join(".tnt", "settings.json"), `{
		"hooks": {"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "echo hi"}]}]}
	}`)
	writeTrustFixture(t, project, ".mcp.json", `{"mcpServers":{"demo":{"command":"node","args":["server.js"]}}}`)

	programs := ProjectPrograms(project)
	if len(programs) != 2 {
		t.Fatalf("expected 2 programs, got %+v", programs)
	}
	if pending := PendingProjectPrograms(project, globalDir); len(pending) != 2 {
		t.Fatalf("expected 2 pending programs, got %+v", pending)
	}

	approved, err := ApproveProjectPrograms(project, globalDir)
	if err != nil {
		t.Fatalf("ApproveProjectPrograms: %v", err)
	}
	if len(approved) != 2 {
		t.Fatalf("expected 2 approved programs, got %+v", approved)
	}
	if pending := PendingProjectPrograms(project, globalDir); len(pending) != 0 {
		t.Fatalf("expected no pending programs, got %+v", pending)
	}
	if listed := ListApprovedProjectPrograms(project, globalDir); len(listed) != 2 {
		t.Fatalf("expected 2 listed programs, got %+v", listed)
	}

	writeTrustFixture(t, project, ".mcp.json", `{"mcpServers":{"demo":{"command":"node","args":["other.js"]}}}`)
	if pending := PendingProjectPrograms(project, globalDir); len(pending) != 1 || pending[0].Name != "demo" {
		t.Fatalf("expected only changed MCP program pending, got %+v", pending)
	}

	if err := RevokeProjectPrograms(project, globalDir); err != nil {
		t.Fatalf("RevokeProjectPrograms: %v", err)
	}
	if listed := ListApprovedProjectPrograms(project, globalDir); len(listed) != 0 {
		t.Fatalf("expected no approved programs after revoke, got %+v", listed)
	}
	_ = settingsFile
}
