// `tnt skills` 与全局输出选项的测试。
package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/output"
	"github.com/linanwanttodo/TNT/internal/version"
)

func TestRenderCLISkill(t *testing.T) {
	doc := RenderCLISkill()
	if !strings.Contains(doc, "name: tnt-cli") {
		t.Error("skill frontmatter missing name")
	}
	if !strings.Contains(doc, version.Version) {
		t.Errorf("skill doc missing version %q", version.Version)
	}
	for _, spec := range commandSpecs {
		if !strings.Contains(doc, "`"+spec.Signature+"`") {
			t.Errorf("skill doc missing signature %q", spec.Signature)
		}
		if !strings.Contains(doc, spec.Summary) {
			t.Errorf("skill doc missing summary for %q", spec.Name)
		}
		for _, example := range spec.Examples {
			if !strings.Contains(doc, "`"+example+"`") {
				t.Errorf("skill doc missing example %q", example)
			}
		}
	}
	if !strings.Contains(doc, "-q") || !strings.Contains(doc, "--json") {
		t.Error("skill doc missing shared output options")
	}
}

func TestRunSkillsCLI(t *testing.T) {
	t.Run("preview prints the generated doc without writing files", func(t *testing.T) {
		dir := t.TempDir()
		previous, _ := os.Getwd()
		if err := os.Chdir(dir); err != nil {
			t.Fatalf("chdir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chdir(previous) })

		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		if code := RunSkillsCLI([]string{"preview"}, stdout, stderr); code != 0 {
			t.Fatalf("code = %d, stderr = %s", code, stderr.String())
		}
		if !strings.Contains(stdout.String(), "tnt schedule") {
			t.Errorf("preview = %q", stdout.String())
		}
		if _, err := os.Stat(filepath.Join(dir, ".agents")); err == nil {
			t.Error("preview must not write skill files")
		}
	})

	t.Run("add writes the skill into .agents", func(t *testing.T) {
		dir := t.TempDir()
		previous, _ := os.Getwd()
		if err := os.Chdir(dir); err != nil {
			t.Fatalf("chdir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chdir(previous) })

		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		if code := RunSkillsCLI([]string{"add"}, stdout, stderr); code != 0 {
			t.Fatalf("code = %d, stderr = %s", code, stderr.String())
		}
		path := filepath.Join(dir, ".agents", "skills", "tnt-cli", "SKILL.md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read skill: %v", err)
		}
		if string(data) != RenderCLISkill() {
			t.Error("written skill does not match generated doc")
		}
		if !strings.Contains(stderr.String(), "Hint:") {
			t.Errorf("stderr = %q, want a next-step hint", stderr.String())
		}
	})

	t.Run("unknown action returns usage exit code with hint", func(t *testing.T) {
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		if code := RunSkillsCLI([]string{"bogus"}, stdout, stderr); code != 2 {
			t.Errorf("code = %d, want 2", code)
		}
		if !strings.Contains(stderr.String(), "unknown skills action") {
			t.Errorf("stderr = %q", stderr.String())
		}
	})
}

func TestConsumeLeadingOutputFlags(t *testing.T) {
	cases := []struct {
		name       string
		args       []string
		wantRest   []string
		wantFormat output.Format
	}{
		{"default keeps args", []string{"ls", "--json"}, []string{"ls", "--json"}, output.Human},
		{"format before subcommand", []string{"--format", "json", "ls"}, []string{"ls"}, output.JSON},
		{"inline format", []string{"--format=quiet", "goals", "list"}, []string{"goals", "list"}, output.Quiet},
		{"json shorthand", []string{"--json", "ls"}, []string{"ls"}, output.JSON},
		{"quiet shorthand", []string{"-q", "ls"}, []string{"ls"}, output.Quiet},
		{"root invocation untouched", []string{"--format", "json", "-p", "hi"}, []string{"--format", "json", "-p", "hi"}, output.Human},
		{"non-subcommand after format left alone", []string{"--format", "json", "Test prompt"}, []string{"--format", "json", "Test prompt"}, output.Human},
		{"unknown format value left alone", []string{"--format", "xml", "ls"}, []string{"--format", "xml", "ls"}, output.Human},
	}
	for _, tc := range cases {
		rest, format := consumeLeadingOutputFlags(tc.args)
		if format != tc.wantFormat {
			t.Errorf("%s: format = %v, want %v", tc.name, format, tc.wantFormat)
		}
		if strings.Join(rest, " ") != strings.Join(tc.wantRest, " ") {
			t.Errorf("%s: rest = %v, want %v", tc.name, rest, tc.wantRest)
		}
	}
}

func TestRunGlobalFormatReachesSubcommand(t *testing.T) {
	t.Cleanup(func() { output.SetGlobal(output.Human) })

	t.Run("--format json before the subcommand", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		if code := Run([]string{"--format", "json", "goals", "list"}, stdout, stderr); code != 0 {
			t.Fatalf("code = %d, stderr = %s", code, stderr.String())
		}
		if strings.TrimSpace(stdout.String()) != "[]" {
			t.Errorf("stdout = %q, want empty JSON list", stdout.String())
		}
	})

	t.Run("--format quiet before the subcommand", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		if code := Run([]string{"--format", "quiet", "goals", "list"}, stdout, stderr); code != 0 {
			t.Fatalf("code = %d, stderr = %s", code, stderr.String())
		}
		if stdout.Len() != 0 {
			t.Errorf("stdout = %q, want nothing for an empty list", stdout.String())
		}
	})

	t.Run("unknown command carries a hint", func(t *testing.T) {
		stdout, stderr := &bytes.Buffer{}, &bytes.Buffer{}
		if code := Run([]string{"definitely-not-a-command"}, stdout, stderr); code != 1 {
			t.Errorf("code = %d, want 1", code)
		}
		if !strings.Contains(stderr.String(), "Hint:") {
			t.Errorf("stderr = %q, want a Hint line", stderr.String())
		}
	})
}
