package builtinskills

import (
	"os"
	"path/filepath"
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
