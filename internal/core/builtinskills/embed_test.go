package builtinskills

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureInstalled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", home)
	path := filepath.Join(home, "skills", "use-tnt", "SKILL.md")

	EnsureInstalled()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("built-in skill not created: %v", err)
	}
	if string(data) != string(mustRead(t, "use-tnt/SKILL.md")) {
		t.Fatal("installed skill differs from embedded copy")
	}

	if err := os.WriteFile(path, []byte("user rewrite"), 0o644); err != nil {
		t.Fatal(err)
	}
	EnsureInstalled()
	if got, _ := os.ReadFile(path); string(got) != "user rewrite" {
		t.Fatal("user-modified skill must not be overwritten")
	}

	if err := os.WriteFile(path, []byte("<!-- builtin:use-tnt v0 -->\nold"), 0o644); err != nil {
		t.Fatal(err)
	}
	EnsureInstalled()
	if got, _ := os.ReadFile(path); string(got) != string(mustRead(t, "use-tnt/SKILL.md")) {
		t.Fatal("outdated built-in copy should be refreshed")
	}
}

func mustRead(t *testing.T, name string) []byte {
	t.Helper()
	data, err := files.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestProjectSkillMatchesBuiltin(t *testing.T) {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot locate test file")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..")
	projectCopy := filepath.Join(root, ".tnt", "skills", "use-tnt", "SKILL.md")
	got, err := os.ReadFile(projectCopy)
	if err != nil {
		t.Fatalf("project skill copy missing: %v", err)
	}
	if string(got) != string(mustRead(t, "use-tnt/SKILL.md")) {
		t.Fatal("project .tnt skill copy is stale; sync it with internal/core/builtinskills/use-tnt/SKILL.md")
	}
}
