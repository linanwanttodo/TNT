// `tnt session` 的导出脱敏、导入与本地检索入口测试。
package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func isolateSessionCLI(t *testing.T) {
	t.Helper()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(t.TempDir(), "tnt"))
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	session.SessionStoreSingleton.ReleaseAll()
	t.Cleanup(func() { session.SessionStoreSingleton.ReleaseAll() })
}

func runSessionCommand(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := RunSessionCLI(args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestSessionCLIExportSanitizeImportSearch(t *testing.T) {
	isolateSessionCLI(t)
	original := core.Session{
		SessionID:          "cli-transfer-1",
		Title:              "CLI Transfer Session",
		WorkspaceDirectory: "/private/work",
		History: []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "connect with password=hunter2 to the staging cluster"}},
			{Message: core.ChatMessage{Role: "assistant", Content: "the pterodactyl checklist is ready"}},
		},
	}
	if err := session.SessionStoreSingleton.EnsureSession(original, session.EnsureSessionOptions{PersistEmpty: true}); err != nil {
		t.Fatalf("EnsureSession: %v", err)
	}

	exportPath := filepath.Join(t.TempDir(), "sanitized.json")
	code, _, errOut := runSessionCommand(t, "export", original.SessionID, "--sanitize", "--output", exportPath, "--json")
	if code != 0 {
		t.Fatalf("export code=%d stderr=%s", code, errOut)
	}
	raw, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read export: %v", err)
	}
	if strings.Contains(string(raw), "hunter2") || strings.Contains(string(raw), "/private/work") {
		t.Fatalf("sanitized export leaked data: %s", raw)
	}

	code, out, errOut := runSessionCommand(t, "import", exportPath, "--json")
	if code != 0 {
		t.Fatalf("import code=%d stderr=%s", code, errOut)
	}
	var imported struct {
		SessionID string `json:"sessionId"`
		Imported  bool   `json:"imported"`
	}
	if err := json.Unmarshal([]byte(out), &imported); err != nil {
		t.Fatalf("parse import JSON: %v\n%s", err, out)
	}
	if !imported.Imported || imported.SessionID == "" {
		t.Fatalf("unexpected import doc: %+v", imported)
	}

	code, out, errOut = runSessionCommand(t, "search", "pterodactyl checklist", "--json")
	if code != 0 {
		t.Fatalf("search code=%d stderr=%s", code, errOut)
	}
	var hits []session.SessionSearchHit
	if err := json.Unmarshal([]byte(out), &hits); err != nil {
		t.Fatalf("parse search JSON: %v\n%s", err, out)
	}
	if len(hits) == 0 || hits[0].SessionID != imported.SessionID {
		t.Fatalf("unexpected hits: %+v", hits)
	}

	code, out, errOut = runSessionCommand(t, "search", "pterodactyl")
	if code != 0 || !strings.Contains(out, imported.SessionID) {
		t.Fatalf("text search code=%d out=%s stderr=%s", code, out, errOut)
	}

	code, _, errOut = runSessionCommand(t, "import", filepath.Join(t.TempDir(), "missing.json"))
	if code == 0 {
		t.Fatalf("importing a missing file should fail: %s", errOut)
	}
}
