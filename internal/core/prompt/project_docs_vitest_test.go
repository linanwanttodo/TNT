// 项目指令文件发现的单元测试（翻译自 core/prompt/projectDocs.vitest.ts）。
package prompt

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func newProjectRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func writeProjectFile(t *testing.T, root, relative, content string) string {
	t.Helper()
	file := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestProjectDocsWalkRootToCwd(t *testing.T) {
	root := newProjectRepo(t)
	writeProjectFile(t, root, "AGENTS.md", "ROOT_RULE")
	writeProjectFile(t, root, "extensions/cli/AGENTS.md", "PACKAGE_RULE")
	writeProjectFile(t, root, "extensions/cli/src/CLAUDE.md", "DEEP_RULE")

	docs := LoadProjectDocs(filepath.Join(root, "extensions", "cli", "src"))
	labels := make([]string, 0, len(docs))
	texts := make([]string, 0, len(docs))
	for _, doc := range docs {
		labels = append(labels, doc.Label)
		texts = append(texts, doc.Text)
	}
	wantLabels := []string{"AGENTS.md", "extensions/cli/AGENTS.md", "extensions/cli/src/CLAUDE.md"}
	if !reflect.DeepEqual(labels, wantLabels) {
		t.Errorf("labels = %v", labels)
	}
	text := strings.Join(texts, "\n")
	if !(strings.Index(text, "ROOT_RULE") < strings.Index(text, "PACKAGE_RULE") &&
		strings.Index(text, "PACKAGE_RULE") < strings.Index(text, "DEEP_RULE")) {
		t.Errorf("order wrong: %q", text)
	}
	if !strings.HasPrefix(docs[1].Text, ProjectDocSeparator) {
		t.Error("second doc should start with separator")
	}
	if strings.Contains(docs[0].Text, ProjectDocSeparator) {
		t.Error("first doc should not contain separator")
	}
}

func TestProjectDocsOverridePreference(t *testing.T) {
	root := newProjectRepo(t)
	writeProjectFile(t, root, "AGENTS.md", "BASE_RULE")
	writeProjectFile(t, root, "AGENTS.override.md", "OVERRIDE_RULE")
	writeProjectFile(t, root, "sub/AGENTS.md", "SUBDIR_RULE")

	docs := LoadProjectDocs(filepath.Join(root, "sub"))
	if docs[0].Label != "AGENTS.override.md" {
		t.Errorf("label = %q", docs[0].Label)
	}
	if !strings.Contains(docs[0].Text, "OVERRIDE_RULE") || strings.Contains(docs[0].Text, "BASE_RULE") {
		t.Errorf("override text = %q", docs[0].Text)
	}
	if docs[1].Label != "sub/AGENTS.md" {
		t.Errorf("second label = %q", docs[1].Label)
	}
}

func TestProjectDocsAgentNames(t *testing.T) {
	root := newProjectRepo(t)
	writeProjectFile(t, root, ".tnt/AGENTS.md", "TNT_RULE")
	writeProjectFile(t, root, "AGENTS.md", "PLAIN_RULE")
	if docs := LoadProjectDocs(root); !strings.Contains(docs[0].Text, "PLAIN_RULE") || strings.Contains(docs[0].Text, "TNT_RULE") {
		t.Errorf("docs = %+v", docs)
	}

	fallback := newProjectRepo(t)
	writeProjectFile(t, fallback, ".tnt/AGENTS.md", "TNT_FALLBACK_RULE")
	writeProjectFile(t, fallback, "CLAUDE.md", "CLAUDE_RULE")
	if docs := LoadProjectDocs(fallback); !strings.Contains(docs[0].Text, "TNT_FALLBACK_RULE") {
		t.Errorf("fallback docs = %+v", docs)
	}
}

func TestProjectDocsStopAtProjectRoot(t *testing.T) {
	outer := t.TempDir()
	writeProjectFile(t, outer, "AGENTS.md", "ABOVE_ROOT_RULE")
	root := filepath.Join(outer, "project")
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeProjectFile(t, root, "sub/AGENTS.md", "PROJECT_RULE")

	if got := ProjectRoot(filepath.Join(root, "sub")); got != root {
		t.Errorf("project root = %q, want %q", got, root)
	}
	docs := LoadProjectDocs(filepath.Join(root, "sub"))
	texts := make([]string, 0, len(docs))
	for _, doc := range docs {
		texts = append(texts, doc.Text)
	}
	text := strings.Join(texts, "\n")
	if !strings.Contains(text, "PROJECT_RULE") || strings.Contains(text, "ABOVE_ROOT_RULE") {
		t.Errorf("text = %q", text)
	}
}

func TestProjectDocsNoGitMarker(t *testing.T) {
	dir := t.TempDir()
	writeProjectFile(t, dir, "AGENTS.md", "LOCAL_RULE")
	if got := ProjectRoot(dir); got != dir {
		t.Errorf("project root = %q", got)
	}
	docs := LoadProjectDocs(dir)
	if len(docs) != 1 || docs[0].Label != "AGENTS.md" {
		t.Errorf("docs = %+v", docs)
	}
}

func TestProjectDocsBudget(t *testing.T) {
	root := newProjectRepo(t)
	writeProjectFile(t, root, "AGENTS.md", strings.Repeat("A", 400))
	writeProjectFile(t, root, "sub/AGENTS.md", "LATER_RULE")

	docs := LoadProjectDocs(filepath.Join(root, "sub"), 120)
	if len(docs) != 1 {
		t.Fatalf("docs = %d", len(docs))
	}
	if !strings.Contains(docs[0].Text, "[Truncated: project instructions stop at") {
		t.Errorf("text = %q", docs[0].Text)
	}
	if strings.Contains(docs[0].Text, "LATER_RULE") {
		t.Error("later rule should be cut")
	}
	if !strings.Contains(docs[0].Text, strings.Repeat("A", 20)) {
		t.Error("kept prefix missing")
	}
}

func TestProjectDocsExpandsIncludesBeforeBudget(t *testing.T) {
	root := newProjectRepo(t)
	writeProjectFile(t, root, "AGENTS.md", "HEAD @extra.md")
	writeProjectFile(t, root, "extra.md", "INCLUDED_RULE")
	if docs := LoadProjectDocs(root); !strings.Contains(docs[0].Text, "HEAD INCLUDED_RULE") {
		t.Errorf("docs = %+v", docs)
	}
}
