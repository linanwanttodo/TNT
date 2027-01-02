// 正文引用的发送时引用块：保留用户原文，只在末尾追加名称/描述/路径清单。
package utils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppendReferenceBlock(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("TNT_PLUGINS_DIR", filepath.Join(root, "plugins"))
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "none"))
	skillDir := filepath.Join(root, ".tnt", "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: demo\ndescription: Demo skill\n---\n\nSECRET FULL BODY\n"
	skillPath := filepath.Join(skillDir, "SKILL.md")
	if err := os.WriteFile(skillPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	pluginDir := filepath.Join(root, "plugins", "cache", "market", "acme", "1.0.0")
	if err := os.MkdirAll(filepath.Join(pluginDir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pluginDir, ".claude-plugin", "plugin.json"), []byte(`{"name":"acme","description":"Acme plugin"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)

	plain := "just text"
	if got := AppendReferenceBlock(plain); got != plain {
		t.Fatalf("message without refs changed: %q", got)
	}

	got := AppendReferenceBlock("use skill:demo and plugin:acme please")
	if !strings.HasPrefix(got, "use skill:demo and plugin:acme please\n\n") {
		t.Fatalf("user text not preserved:\n%s", got)
	}
	resolvedSkillPath, err := filepath.EvalSymlinks(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<referenced_skills>", "name: demo", "description: Demo skill", "path: " + resolvedSkillPath, "<referenced_plugins>", "name: acme", "description: Acme plugin", "Read tool"} {
		if !strings.Contains(got, want) {
			t.Fatalf("reference block missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "SECRET FULL BODY") {
		t.Fatalf("skill body leaked into prompt:\n%s", got)
	}
}
