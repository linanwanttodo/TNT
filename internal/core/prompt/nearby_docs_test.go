// 读文件后向上发现指令文件：附近 AGENTS.md 注入、已加载跳过、同名兜底、symlink 去重。
package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNearbyInstructionsDiscoversAgentsAboveReadFile(t *testing.T) {
	ForgetLoadedInstructions()
	t.Cleanup(ForgetLoadedInstructions)
	root := newProjectRepo(t)
	writeProjectFile(t, root, "AGENTS.md", "ROOT_RULE")
	writeProjectFile(t, root, "pkg/AGENTS.md", "PKG_RULE")
	read := writeProjectFile(t, root, "pkg/src/main.go", "package main")

	note := NearbyInstructions(read)
	if !strings.Contains(note, "ROOT_RULE") || !strings.Contains(note, "PKG_RULE") {
		t.Fatalf("note = %q", note)
	}
	if strings.Index(note, "ROOT_RULE") > strings.Index(note, "PKG_RULE") {
		t.Errorf("root rule should come first: %q", note)
	}
	if again := NearbyInstructions(read); again != "" {
		t.Errorf("second read should not reinject: %q", again)
	}
}

func TestNearbyInstructionsSkipsDocsAlreadyInPrompt(t *testing.T) {
	ForgetLoadedInstructions()
	t.Cleanup(ForgetLoadedInstructions)
	root := newProjectRepo(t)
	writeProjectFile(t, root, "AGENTS.md", "ROOT_RULE")
	writeProjectFile(t, root, "other/AGENTS.md", "OTHER_RULE")
	read := writeProjectFile(t, root, "other/main.go", "package main")

	LoadProjectDocs(root)

	note := NearbyInstructions(read)
	if strings.Contains(note, "ROOT_RULE") {
		t.Errorf("already loaded root rule injected again: %q", note)
	}
	if !strings.Contains(note, "OTHER_RULE") {
		t.Errorf("new nearby rule missing: %q", note)
	}
}

func TestNearbyInstructionsFallsBackToClaudeMd(t *testing.T) {
	ForgetLoadedInstructions()
	t.Cleanup(ForgetLoadedInstructions)
	root := newProjectRepo(t)
	writeProjectFile(t, root, "sub/src/CLAUDE.md", "CLAUDE_RULE")
	read := writeProjectFile(t, root, "sub/src/main.go", "package main")

	note := NearbyInstructions(read)
	if !strings.Contains(note, "CLAUDE_RULE") {
		t.Errorf("fallback name not loaded: %q", note)
	}
}

func TestNearbyInstructionsPrefersAgentsOverFallback(t *testing.T) {
	ForgetLoadedInstructions()
	t.Cleanup(ForgetLoadedInstructions)
	root := newProjectRepo(t)
	writeProjectFile(t, root, "sub/AGENTS.md", "AGENTS_RULE")
	writeProjectFile(t, root, "sub/CLAUDE.md", "CLAUDE_RULE")
	read := writeProjectFile(t, root, "sub/main.go", "package main")

	note := NearbyInstructions(read)
	if !strings.Contains(note, "AGENTS_RULE") || strings.Contains(note, "CLAUDE_RULE") {
		t.Errorf("note = %q", note)
	}
}

func TestNearbyInstructionsDeduplicatesSymlinks(t *testing.T) {
	ForgetLoadedInstructions()
	t.Cleanup(ForgetLoadedInstructions)
	root := newProjectRepo(t)
	target := writeProjectFile(t, root, "shared/rules.md", "SHARED_RULE")
	for _, dir := range []string{"a", "a/b"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(root, dir, "AGENTS.md")); err != nil {
			t.Skipf("symlink unsupported: %v", err)
		}
	}
	read := writeProjectFile(t, root, "a/b/main.go", "package main")

	note := NearbyInstructions(read)
	if got := strings.Count(note, "SHARED_RULE"); got != 1 {
		t.Errorf("shared rule loaded %d times: %q", got, note)
	}

	ForgetLoadedInstructions()
	if docs := LoadProjectDocs(filepath.Join(root, "a", "b")); len(docs) != 1 {
		t.Errorf("project docs loaded symlinked rule %d times: %+v", len(docs), docs)
	}
}

func TestNearbyInstructionsSkipsReadFileItself(t *testing.T) {
	ForgetLoadedInstructions()
	t.Cleanup(ForgetLoadedInstructions)
	root := newProjectRepo(t)
	read := writeProjectFile(t, root, "AGENTS.md", "SELF_RULE")

	if note := NearbyInstructions(read); note != "" {
		t.Errorf("reading the rules file itself should not reinject it: %q", note)
	}
}
