// 技能调用输入构造函数的小测试。
//
// 来源：extensions/cli/src/utils/skillInvocation.ts
package utils

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildSkillInvocationInput(t *testing.T) {
	want := `Load the skill using the **Skills** tool and then set the **skill_name** parameter to "git-helper".`
	if got := BuildSkillInvocationInput("git-helper"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestExpandSkillContexts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	dir := filepath.Join(root, ".tnt", "skills", "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: demo\ndescription: Demo skill\n---\n\nBody\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)

	if got := ExpandSkillContexts("explain this"); got != "explain this" {
		t.Fatalf("message without skill context changed: %q", got)
	}
	expanded := ExpandSkillContexts("skill:demo fix the bug")
	if !strings.Contains(expanded, `set the **skill_name** parameter to "demo"`) {
		t.Fatalf("skill context not expanded: %q", expanded)
	}
	if !strings.HasSuffix(expanded, " fix the bug") {
		t.Fatalf("trailing text lost: %q", expanded)
	}
	if got := ExpandSkillContexts("skill:missing stay"); got != "skill:missing stay" {
		t.Fatalf("unknown skill should stay as typed: %q", got)
	}
}
