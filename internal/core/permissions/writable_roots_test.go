package permissions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/sandbox"
)

// resolvedPath 返回与生产代码一致的规范路径，便于跨平台比较符号链接与 8.3 短路径。
func resolvedPath(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatalf("resolve %q: %v", path, err)
	}
	abs, err := filepath.Abs(real)
	if err != nil {
		t.Fatalf("abs %q: %v", real, err)
	}
	return abs
}

func TestWriteRootForPath(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	targetDir := filepath.Join(outside, "out")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	boundary := NewWorkspaceBoundary(workspace)

	wantRoot := resolvedPath(t, targetDir)
	root, ok := WriteRootForPath(boundary, filepath.Join(targetDir, "report.txt"))
	if !ok || root != wantRoot {
		t.Fatalf("WriteRootForPath(file) = %q, %v; want %q, true", root, ok, wantRoot)
	}
	root, ok = WriteRootForPath(boundary, targetDir)
	if !ok || root != wantRoot {
		t.Fatalf("WriteRootForPath(dir) = %q, %v; want %q, true", root, ok, wantRoot)
	}
	if _, ok := WriteRootForPath(boundary, filepath.Join(workspace, "main.go")); ok {
		t.Fatal("path inside the workspace needs no extra writable root")
	}
}

func TestWriteScopedRootsFromAllowRules(t *testing.T) {
	workspace := t.TempDir()
	outside := t.TempDir()
	outDir := filepath.Join(outside, "reports")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	boundary := NewWorkspaceBoundary(workspace)
	policies := []ToolPermissionPolicy{
		{Tool: "Write", Permission: PermissionAllow, ArgumentMatches: map[string]any{"filepath": filepath.Join(outDir, "*.md")}},
		{Tool: "Write", Permission: PermissionAllow, ArgumentMatches: map[string]any{"filepath": "src/**"}},
		{Tool: "Edit", Permission: PermissionAllow, ArgumentMatches: map[string]any{"file_path": filepath.Join(outside, "other.txt")}},
	}
	wantOut := resolvedPath(t, outDir)
	roots := WriteScopedRoots(boundary, policies)
	if len(roots) != 1 || roots[0] != wantOut {
		t.Fatalf("roots = %v, want [%s]", roots, wantOut)
	}
}

func TestEngineExpandsWritableRootFromWriteRuleAndAudits(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	workspace := t.TempDir()
	outside := t.TempDir()
	outDir := filepath.Join(outside, "generated")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sandbox.ResetWritableRoots(workspace)
	t.Cleanup(func() { sandbox.ResetWritableRoots(workspace) })

	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode:      PermissionModeDefault,
		SessionID: "session-roots",
		Boundary:  NewWorkspaceBoundary(workspace),
		AgentPolicies: []ToolPermissionPolicy{{
			Tool:            "Write",
			Permission:      PermissionAllow,
			ArgumentMatches: map[string]any{"filepath": filepath.Join(outDir, "**")},
		}},
	})
	defer engine.Dispose()

	wantOut := resolvedPath(t, outDir)
	roots := sandbox.DynamicWritableRoots(workspace)
	if len(roots) != 1 || roots[0] != wantOut {
		t.Fatalf("dynamic roots = %v, want [%s]", roots, wantOut)
	}
	entries := ReadPermissionAudit(PermissionAuditQuery{SessionID: "session-roots"})
	found := false
	for _, entry := range entries {
		if entry.Event != EventWritableRoot {
			continue
		}
		var args []string
		if json.Unmarshal([]byte(entry.Arguments), &args) != nil {
			continue
		}
		for _, arg := range args {
			if arg == wantOut {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("expected a writable-root audit entry for %s, got %+v", wantOut, entries)
	}
}

func TestAuthorizeWriteGrantExpandsWritableRoot(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	workspace := t.TempDir()
	outside := t.TempDir()
	outDir := filepath.Join(outside, "shared")
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatal(err)
	}
	sandbox.ResetWritableRoots(workspace)
	t.Cleanup(func() { sandbox.ResetWritableRoots(workspace) })

	engine := NewPermissionEngine(PermissionEngineOptions{
		Mode:      PermissionModeDefault,
		SessionID: "session-grant",
		Boundary:  NewWorkspaceBoundary(workspace),
		Prompter: func(toolCall ToolCallRequest, options AuthorizeOptions) PermissionRequestResult {
			return PermissionRequestResult{Approved: true, Decision: PermissionDecisionOnce}
		},
	})
	defer engine.Dispose()

	result := engine.Authorize(ToolCallRequest{
		Name:      "Write",
		Arguments: map[string]any{"filepath": filepath.Join(outDir, "note.txt")},
	}, AuthorizeOptions{})
	if !result.Approved {
		t.Fatal("Write approval was expected")
	}
	wantOut := resolvedPath(t, outDir)
	roots := sandbox.DynamicWritableRoots(workspace)
	if len(roots) != 1 || roots[0] != wantOut {
		t.Fatalf("dynamic roots = %v, want [%s]", roots, wantOut)
	}
}
