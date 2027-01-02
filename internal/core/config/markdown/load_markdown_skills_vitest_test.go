// 技能列表加载测试（真实临时目录 + 最小 IDE 桩）。
//
// 来源：core/config/markdown/loadMarkdownSkills.vitest.ts
package markdown

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type skillsMockIDE struct {
	core.IDE
	root string
}

func (m *skillsMockIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{util.LocalPathToUri(m.root)}, nil
}

func (m *skillsMockIDE) FileExists(ctx context.Context, uri string) (bool, error) {
	_, err := os.Stat(util.LocalPathOrUriToPath(uri))
	return err == nil, nil
}

func (m *skillsMockIDE) ReadFile(ctx context.Context, uri string) (string, error) {
	data, err := os.ReadFile(util.LocalPathOrUriToPath(uri))
	return string(data), err
}

func (m *skillsMockIDE) ListDir(ctx context.Context, dirURI string) ([][2]any, error) {
	dir := util.LocalPathOrUriToPath(dirURI)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	result := make([][2]any, 0, len(entries))
	for _, entry := range entries {
		entryType := core.FileTypeFile
		if entry.IsDir() {
			entryType = core.FileTypeDirectory
		}
		result = append(result, [2]any{entry.Name(), int(entryType)})
	}
	return result, nil
}

func makeSkillsWorkspace(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	skillDir := filepath.Join(root, ".claude", "skills", "my-skill")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := strings.Join([]string{
		"---",
		"name: my-skill",
		"description: A test skill",
		"---",
		"",
		"# My Skill",
		"",
		"Instructions here.",
	}, "\n")
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "helper.txt"), []byte("bundled file"), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestListMarkdownSkills(t *testing.T) {
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := makeSkillsWorkspace(t)
	ide := &skillsMockIDE{root: root}
	view := ListMarkdownSkills(context.Background(), ide)

	if len(view.Errors) != 0 {
		t.Fatalf("unexpected errors: %+v", view.Errors)
	}
	var skill *SkillView
	for i := range view.Skills {
		if view.Skills[i].Name == "my-skill" {
			skill = &view.Skills[i]
			break
		}
	}
	if skill == nil {
		t.Fatalf("my-skill not listed: %+v", view.Skills)
	}
	if skill.Description != "A test skill" {
		t.Fatalf("description = %q", skill.Description)
	}
	if skill.Scope != "workspace" {
		t.Fatalf("scope = %q, want workspace", skill.Scope)
	}
	if !strings.HasSuffix(skill.URI, "SKILL.md") {
		t.Fatalf("uri = %q", skill.URI)
	}
	foundHelper := false
	for _, file := range skill.Files {
		if strings.Contains(file, "helper.txt") {
			foundHelper = true
		}
	}
	if !foundHelper {
		t.Fatalf("bundled file missing from skill files: %v", skill.Files)
	}
}
