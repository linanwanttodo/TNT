package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunManualCLI(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	manualRoot := filepath.Join(root, ".tnt", "manual")
	if err := os.MkdirAll(filepath.Join(manualRoot, "docker"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manualRoot, "INDEX.md"), []byte("# Root\n\nRoot index."), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manualRoot, "docker", "INDEX.md"), []byte("# Docker\n\nDocker index."), 0o644); err != nil {
		t.Fatal(err)
	}
	page := "---\ntitle: Port already in use\ndomain: docker\ntags: [docker, ports]\nsymptoms: [\"port is already allocated\"]\nrisk: low\n---\n\n# Port already in use\n\nFind the process holding the port.\n"
	if err := os.WriteFile(filepath.Join(manualRoot, "docker", "port.md"), []byte(page), 0o644); err != nil {
		t.Fatal(err)
	}
	oldWD, _ := os.Getwd()
	if err := os.Chdir(root); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	var stdout, stderr bytes.Buffer
	if code := RunManualCLI(nil, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Root index.") {
		t.Fatalf("bare manual code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := RunManualCLI([]string{"--domain", "docker", "port", "is", "already", "allocated"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "port.md") {
		t.Fatalf("search manual code=%d out=%q err=%q", code, stdout.String(), stderr.String())
	}
}
