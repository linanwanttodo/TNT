package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestManualToolSearchesProjectManual(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	manualRoot := filepath.Join(root, ".tnt", "manual")
	if err := os.MkdirAll(filepath.Join(manualRoot, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manualRoot, "INDEX.md"), []byte("# Root\n\nRoot index."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manualRoot, "git", "INDEX.md"), []byte("# Git\n\nGit index."), 0o644); err != nil {
		t.Fatal(err)
	}
	page := "---\ntitle: Recover a lost commit\ndomain: git\ntags: [git, reflog]\nsymptoms:\n  - \"fatal: bad revision\"\nrisk: medium\n---\n\n# Recover a lost commit\n\nRun git reflog.\n"
	if err := os.WriteFile(filepath.Join(manualRoot, "git", "undo.md"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	result, err := ManualTool.Run(map[string]any{"query": "fatal: bad revision"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	text := ToolResultContent(result)
	if !strings.Contains(text, filepath.Join(manualRoot, "git", "undo.md")) {
		t.Fatalf("result = %q", text)
	}
	rootResult, err := ManualTool.Run(map[string]any{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ToolResultContent(rootResult), "Root index.") {
		t.Fatalf("root result = %q", ToolResultContent(rootResult))
	}
	domainResult, err := ManualTool.Run(map[string]any{"domain": "git"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(ToolResultContent(domainResult), "Git index.") {
		t.Fatalf("domain result = %q", ToolResultContent(domainResult))
	}
}
