// /skills 处理器测试（翻译自 skills.test.ts）。
package handlers

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var skillsAnsiPattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripSkillsAnsi(value string) string {
	return skillsAnsiPattern.ReplaceAllString(value, "")
}

func setupSkillsTest(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(root, "global"))
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("USERPROFILE", filepath.Join(root, "home"))
	skillDir := filepath.Join(root, ".tnt", "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"),
		[]byte("---\nname: demo\ndescription: Demo skill\n---\nDo the demo.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	return root
}

func writeSkillFile(t *testing.T, root, relativeDir, frontmatter string) {
	t.Helper()
	dir := filepath.Join(root, relativeDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"),
		[]byte("---\n"+frontmatter+"\n---\n\nBody\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSkillsManagementVerbs(t *testing.T) {
	t.Run("lists skills with a skill: hint instead of opening a panel", func(t *testing.T) {
		setupSkillsTest(t)
		listed := HandleSkills(nil)
		if listed.OpenSkillsBrowser {
			t.Fatal("openSkillsBrowser = true, want false")
		}
		if !strings.Contains(listed.Output, "demo") {
			t.Fatalf("output = %q", listed.Output)
		}
		if !strings.Contains(stripSkillsAnsi(listed.Output), "Type skill:") {
			t.Fatalf("output missing skill: hint: %q", listed.Output)
		}
	})

	t.Run("lists, disables and re-enables a skill through the loader state", func(t *testing.T) {
		setupSkillsTest(t)
		if out := stripSkillsAnsi(HandleSkills([]string{"list"}).Output); !strings.Contains(out, "demo [enabled]") {
			t.Fatalf("output = %q", out)
		}
		if out := HandleSkills([]string{"disable", "demo"}).Output; !strings.Contains(out, "Disabled skill demo") {
			t.Fatalf("output = %q", out)
		}
		if out := stripSkillsAnsi(HandleSkills([]string{"list"}).Output); !strings.Contains(out, "demo [disabled]") {
			t.Fatalf("output = %q", out)
		}
		refused := HandleSkills([]string{"demo"})
		if refused.NewInput != "" {
			t.Fatalf("newInput = %q, want empty", refused.NewInput)
		}
		if refused.Output == "" {
			t.Fatal("output = empty, want refusal message")
		}
		if out := HandleSkills([]string{"enable", "demo"}).Output; !strings.Contains(out, "Enabled skill demo") {
			t.Fatalf("output = %q", out)
		}
		run := HandleSkills([]string{"demo"})
		if !strings.Contains(run.NewInput, `"demo"`) {
			t.Fatalf("newInput = %q", run.NewInput)
		}
	})

	t.Run("errors on an unknown skill instead of pretending", func(t *testing.T) {
		setupSkillsTest(t)
		result := HandleSkills([]string{"disable", "ghost"})
		if !strings.Contains(result.Output, "No skill named ghost") {
			t.Fatalf("output = %q", result.Output)
		}
	})
}

func TestSkillsExplicitOnly(t *testing.T) {
	t.Run("marks the skill and still runs it by name", func(t *testing.T) {
		root := setupSkillsTest(t)
		writeSkillFile(t, root, filepath.Join(".tnt", "skills", "manual"),
			"name: manual\ndescription: Only when asked\ndisable-model-invocation: true")
		listed := HandleSkills(nil)
		if !strings.Contains(stripSkillsAnsi(listed.Output), "manual [explicit only]") {
			t.Fatalf("output = %q", listed.Output)
		}
		run := HandleSkills([]string{"manual"})
		if !strings.Contains(run.NewInput, `"manual"`) {
			t.Fatalf("newInput = %q", run.NewInput)
		}
	})

	t.Run("lists the shadowed copy and the path that wins", func(t *testing.T) {
		root := setupSkillsTest(t)
		writeSkillFile(t, root, filepath.Join(".tnt", "skills", "deploy"), "name: deploy\ndescription: Deploy it")
		writeSkillFile(t, root, filepath.Join(".claude", "skills", "deploy"), "name: deploy\ndescription: Old copy")

		listed := HandleSkills(nil)
		if !strings.Contains(stripSkillsAnsi(listed.Output), "Skill scan warnings:") {
			t.Fatalf("output = %q", listed.Output)
		}
		loser := `Skill "deploy" at ` + filepath.Join(".claude", "skills", "deploy", "SKILL.md") + ` is not loaded`
		if !strings.Contains(stripSkillsAnsi(listed.Output), loser) {
			t.Fatalf("output = %q, want %q", listed.Output, loser)
		}
		winner := filepath.Join(".tnt", "skills", "deploy", "SKILL.md")
		if !strings.Contains(stripSkillsAnsi(listed.Output), winner) {
			t.Fatalf("output = %q, want %q", listed.Output, winner)
		}
	})

	t.Run("reports a skill folder linked in from outside the tree", func(t *testing.T) {
		root := setupSkillsTest(t)
		sharedDir := filepath.Join(root, "vendor", "shared")
		skillDir := filepath.Join(sharedDir, "linked")
		if err := os.MkdirAll(skillDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"),
			[]byte("---\nname: linked\ndescription: Linked skill\n---\n\nBody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		skillsDir := filepath.Join(root, ".tnt", "skills")
		if err := os.MkdirAll(skillsDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(skillDir, filepath.Join(skillsDir, "linked")); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}

		listed := HandleSkills(nil)
		if !strings.Contains(stripSkillsAnsi(listed.Output), "Skill scan warnings:") {
			t.Fatalf("output = %q", listed.Output)
		}
		if !strings.Contains(stripSkillsAnsi(listed.Output), "outside the skills directory") {
			t.Fatalf("output = %q", listed.Output)
		}
		real, err := filepath.EvalSymlinks(skillDir)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(stripSkillsAnsi(listed.Output), real) {
			t.Fatalf("output = %q, want %q", listed.Output, real)
		}
	})
}

func TestSkillsLoadsAgentsSkillsFromHome(t *testing.T) {
	root := setupSkillsTest(t)
	writeSkillFile(t, filepath.Join(root, "home"), filepath.Join(".agents", "skills", "foo"),
		"name: foo\ndescription: Agents dir skill")
	out := stripSkillsAnsi(HandleSkills(nil).Output)
	if !strings.Contains(out, "foo") || !strings.Contains(out, "Agents dir skill") {
		t.Fatalf("output = %q", out)
	}
	run := HandleSkills([]string{"foo"})
	if !strings.Contains(run.NewInput, `"foo"`) {
		t.Fatalf("newInput = %q", run.NewInput)
	}
}
