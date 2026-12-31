package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateTrustCLI(t *testing.T) (string, string) {
	t.Helper()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("HOME", t.TempDir())
	project := t.TempDir()
	t.Chdir(project)
	if err := os.MkdirAll(filepath.Join(project, ".tnt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".tnt", "settings.json"), []byte(`{"hooks":{"PreToolUse":[{"hooks":[{"type":"command","command":"echo hi"}]}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".mcp.json"), []byte(`{"mcpServers":{"demo":{"command":"node","args":["s.js"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return globalDir, project
}

func runTrustCLIForTest(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := RunTrustCLI(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestTrustCLITrustListProgramsAndUntrust(t *testing.T) {
	_, project := isolateTrustCLI(t)

	code, _, _ := runTrustCLIForTest(t, "trust")
	if code == 0 {
		t.Fatal("trust without --yes should fail when not interactive")
	}

	code, out, errOut := runTrustCLIForTest(t, "trust", "--yes", "--json")
	if code != 0 {
		t.Fatalf("trust code=%d stderr=%s", code, errOut)
	}
	var trustResult struct {
		Path     string `json:"path"`
		Trusted  bool   `json:"trusted"`
		Programs []struct {
			Kind string `json:"kind"`
			Name string `json:"name"`
		} `json:"programs"`
	}
	if err := json.Unmarshal([]byte(out), &trustResult); err != nil {
		t.Fatalf("invalid trust JSON: %v\n%s", err, out)
	}
	if !trustResult.Trusted || len(trustResult.Programs) != 2 {
		t.Fatalf("unexpected trust result: %+v", trustResult)
	}

	code, out, errOut = runTrustCLIForTest(t, "list", "--json")
	if code != 0 {
		t.Fatalf("list code=%d stderr=%s", code, errOut)
	}
	var listResult struct {
		Projects []struct {
			Path     string `json:"path"`
			Status   string `json:"status"`
			Approved []any  `json:"approvedPrograms"`
			Pending  []any  `json:"pendingPrograms"`
		} `json:"projects"`
	}
	if err := json.Unmarshal([]byte(out), &listResult); err != nil {
		t.Fatalf("invalid list JSON: %v\n%s", err, out)
	}
	// 账本按目录真实路径记录（macOS 的 /private/var、Windows 的临时目录短名都会改写路径）。
	wantProject := project
	if resolved, err := filepath.EvalSymlinks(project); err == nil {
		if abs, err := filepath.Abs(resolved); err == nil {
			wantProject = abs
		} else {
			wantProject = resolved
		}
	}
	if len(listResult.Projects) != 1 || listResult.Projects[0].Path != wantProject || listResult.Projects[0].Status != "trusted" || len(listResult.Projects[0].Approved) != 2 || len(listResult.Projects[0].Pending) != 0 {
		t.Fatalf("unexpected list result: %+v", listResult)
	}

	if err := os.WriteFile(filepath.Join(project, ".mcp.json"), []byte(`{"mcpServers":{"demo":{"command":"node","args":["changed.js"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out, _ = runTrustCLIForTest(t, "programs", "--json")
	if code != 0 {
		t.Fatalf("programs code=%d", code)
	}
	var programsResult struct {
		Approved []any `json:"approved"`
		Pending  []struct {
			Name string `json:"name"`
		} `json:"pending"`
	}
	if err := json.Unmarshal([]byte(out), &programsResult); err != nil {
		t.Fatalf("invalid programs JSON: %v\n%s", err, out)
	}
	if len(programsResult.Approved) != 2 || len(programsResult.Pending) != 1 || programsResult.Pending[0].Name != "demo" {
		t.Fatalf("unexpected programs result: %+v", programsResult)
	}

	code, out, errOut = runTrustCLIForTest(t, "untrust", "--json")
	if code != 0 {
		t.Fatalf("untrust code=%d stderr=%s", code, errOut)
	}
	var untrustResult struct {
		Untrusted bool `json:"untrusted"`
	}
	if err := json.Unmarshal([]byte(out), &untrustResult); err != nil {
		t.Fatalf("invalid untrust JSON: %v\n%s", err, out)
	}
	if !untrustResult.Untrusted {
		t.Fatalf("unexpected untrust result: %+v", untrustResult)
	}

	code, out, _ = runTrustCLIForTest(t, "list", "--json")
	if code != 0 {
		t.Fatalf("list code=%d", code)
	}
	if err := json.Unmarshal([]byte(out), &listResult); err != nil {
		t.Fatalf("invalid list JSON: %v\n%s", err, out)
	}
	if len(listResult.Projects) != 0 {
		t.Fatalf("expected empty trust list, got %+v", listResult)
	}

	code, out, _ = runTrustCLIForTest(t, "programs")
	if code != 0 || !strings.Contains(out, "pending") {
		t.Fatalf("programs text code=%d out=%s", code, out)
	}
}

func TestTrustCLIEmptyProjectAndUsage(t *testing.T) {
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("HOME", t.TempDir())
	empty := t.TempDir()
	t.Chdir(empty)

	code, out, _ := runTrustCLIForTest(t, "trust", "--yes")
	if code != 0 || !strings.Contains(out, "nothing to trust") {
		t.Fatalf("unexpected empty trust: code=%d out=%s", code, out)
	}
	code, out, _ = runTrustCLIForTest(t, "--help")
	if code != 0 || !strings.Contains(out, "tnt trust") {
		t.Fatalf("help code=%d out=%s", code, out)
	}
	code, _, _ = runTrustCLIForTest(t, "--unknown")
	if code != 2 {
		t.Fatalf("unknown option code=%d, want 2", code)
	}
}
