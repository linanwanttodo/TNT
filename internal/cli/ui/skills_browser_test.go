// 技能面板测试：列表/过滤/运行/启停/关闭。
//
// 来源：extensions/cli/src/ui/SkillsBrowser.test.tsx
package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type t18SkillsEnv struct {
	browser *SkillsBrowser
	onRun   *string
	cancels *int
}

func t18SetupSkillsBrowser(t *testing.T) t18SkillsEnv {
	t.Helper()
	t18SetLocale(t, "en")
	root := t.TempDir()
	projectDir := filepath.Join(root, "project")
	if err := os.MkdirAll(projectDir, 0o755); err != nil {
		t.Fatal(err)
	}
	previous, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(projectDir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(previous) })
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("TNT_PLUGINS_DIR", filepath.Join(root, "plugins"))
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "claude-plugins"))
	writeSkill := func(relativeDir, frontmatter string) {
		dir := filepath.Join(projectDir, relativeDir)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		content := "---\n" + frontmatter + "\n---\n\nBody\n"
		if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeSkill(filepath.Join(".tnt", "skills", "demo"), "name: demo\ndescription: Demo skill")
	writeSkill(filepath.Join(".tnt", "skills", "manual"), "name: manual\ndescription: Only when asked\ndisable-model-invocation: true")

	runValue := ""
	cancelCalls := 0
	browser := NewSkillsBrowser(SkillsBrowserProps{
		OnCancel: func() { cancelCalls++ },
		OnRun:    func(input string) { runValue = input },
	})
	return t18SkillsEnv{browser: browser, onRun: &runValue, cancels: &cancelCalls}
}

func TestSkillsBrowserListsSkills(t *testing.T) {
	env := t18SetupSkillsBrowser(t)
	frame := env.browser.View()
	for _, want := range []string{"demo", "Demo skill", "workspace", "manual", "[explicit only]"} {
		if !strings.Contains(frame, want) {
			t.Fatalf("frame missing %q: %s", want, frame)
		}
	}
}

func TestSkillsBrowserNavigatesAndRuns(t *testing.T) {
	env := t18SetupSkillsBrowser(t)
	t18Send(env.browser, "\x1b[B")
	t18Send(env.browser, "\r")
	if !strings.Contains(*env.onRun, `"manual"`) {
		t.Fatalf("onRun = %q, want it to reference manual", *env.onRun)
	}
}

func TestSkillsBrowserFilters(t *testing.T) {
	env := t18SetupSkillsBrowser(t)
	t18Send(env.browser, "man")
	frame := env.browser.View()
	if !strings.Contains(frame, "manual") {
		t.Fatalf("filtered frame missing manual: %s", frame)
	}
	if strings.Contains(frame, "Demo skill") {
		t.Fatalf("filtered frame still shows Demo skill: %s", frame)
	}
}

func TestSkillsBrowserTogglesAndRefusesDisabledRun(t *testing.T) {
	env := t18SetupSkillsBrowser(t)
	t18Send(env.browser, " ")
	if !strings.Contains(env.browser.View(), "[disabled]") {
		t.Fatalf("space did not disable the skill: %s", env.browser.View())
	}
	t18Send(env.browser, "\r")
	if *env.onRun != "" {
		t.Fatalf("onRun should not be called for a disabled skill, got %q", *env.onRun)
	}
	if !strings.Contains(env.browser.View(), "is disabled") {
		t.Fatalf("frame missing disabled notice: %s", env.browser.View())
	}
}

func TestSkillsBrowserClosesOnEscape(t *testing.T) {
	env := t18SetupSkillsBrowser(t)
	t18Send(env.browser, "\x1b")
	if *env.cancels != 1 {
		t.Fatalf("onCancel called %d times, want 1", *env.cancels)
	}
}
