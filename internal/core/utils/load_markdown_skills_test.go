package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func writeMarkdownSkill(t *testing.T, dir, name, description, body string) {
	t.Helper()
	path := filepath.Join(dir, name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: " + name + "\ndescription: " + description + "\n---\n" + body
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadMarkdownSkillsSuppressesIdenticalDuplicate(t *testing.T) {
	global := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", global)
	t.Setenv("HOME", t.TempDir())
	cwd := t.TempDir()
	writeMarkdownSkill(t, filepath.Join(cwd, ".tnt", "skills"), "use-tnt", "manual", "same body")
	writeMarkdownSkill(t, filepath.Join(global, "skills"), "use-tnt", "manual", "same body")

	result := LoadMarkdownSkills(cwd)
	if len(result.Skills) != 1 || result.Skills[0].Path != filepath.Join(".", ".tnt", "skills", "use-tnt", "SKILL.md") {
		t.Fatalf("skills = %+v, want project copy only", result.Skills)
	}
	if len(result.Diagnostics) != 0 {
		t.Fatalf("identical copies should not warn: %+v", result.Diagnostics)
	}

	writeMarkdownSkill(t, filepath.Join(global, "skills"), "use-tnt", "manual", "different body")
	result = LoadMarkdownSkills(cwd)
	if len(result.Diagnostics) != 1 || result.Diagnostics[0].Kind != "duplicate" {
		t.Fatalf("different copies should still warn: %+v", result.Diagnostics)
	}
}
