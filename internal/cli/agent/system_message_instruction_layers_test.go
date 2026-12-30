// 指令层测试：提交文件、本地文件、@include、嵌套项目文档、.tntrules 与受管规则层顺序。
//
// 来源：extensions/cli/src/agent/systemMessage.instructionLayers.test.ts
package agent_test

import (
	"path/filepath"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
)

func TestInstructionLayers(t *testing.T) {
	setup := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", filepath.Join(dir, ".global"))
		t.Setenv("HOME", filepath.Join(dir, ".home"))
		t.Setenv("TNT_DISABLE_RTK", "1")
		t.Chdir(dir)
		return dir
	}

	t.Run("reads the committed file, the local file and the rule files", func(t *testing.T) {
		dir := setup(t)
		writeFileForTest(t, filepath.Join(dir, "AGENTS.md"), "PROJECT_RULE @docs/testing.md")
		writeFileForTest(t, filepath.Join(dir, "docs", "testing.md"), "INCLUDED_TESTING_RULE")
		writeFileForTest(t, filepath.Join(dir, "AGENTS.local.md"), "LOCAL_RULE")
		writeFileForTest(t, filepath.Join(dir, ".tnt", "rules", "style.md"),
			"---\nalwaysApply: true\n---\nMARKDOWN_RULE @style-extra.md\n")
		writeFileForTest(t, filepath.Join(dir, ".tnt", "rules", "style-extra.md"), "INCLUDED_STYLE_RULE")

		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, []string{}, nil, false, "")
		for _, want := range []string{
			prompt.RulesPreamble,
			"PROJECT_RULE INCLUDED_TESTING_RULE",
			"Rules from AGENTS.md",
			"LOCAL_RULE",
			"not committed",
			"MARKDOWN_RULE INCLUDED_STYLE_RULE",
		} {
			if !strings.Contains(message, want) {
				t.Errorf("message missing %q", want)
			}
		}
		preambleAt := strings.Index(message, prompt.RulesPreamble)
		projectAt := strings.Index(message, "PROJECT_RULE")
		localAt := strings.Index(message, "LOCAL_RULE")
		if preambleAt < 0 || projectAt <= preambleAt || localAt <= projectAt {
			t.Fatalf("layer order wrong: preamble=%d project=%d local=%d", preambleAt, projectAt, localAt)
		}
	})

	t.Run("reads nested project documents from the root down to the working directory", func(t *testing.T) {
		dir := setup(t)
		writeFileForTest(t, filepath.Join(dir, ".git", "HEAD"), "ref: refs/heads/main\n")
		writeFileForTest(t, filepath.Join(dir, "AGENTS.md"), "ROOT_RULE")
		writeFileForTest(t, filepath.Join(dir, "sub", "AGENTS.md"), "SUBDIR_RULE")
		t.Chdir(filepath.Join(dir, "sub"))

		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, []string{}, nil, false, "")
		for _, want := range []string{"Rules from AGENTS.md", "Rules from sub/AGENTS.md", "--- project-doc ---"} {
			if !strings.Contains(message, want) {
				t.Errorf("message missing %q", want)
			}
		}
		if strings.Index(message, "ROOT_RULE") >= strings.Index(message, "SUBDIR_RULE") {
			t.Error("root rule should come before subdirectory rule")
		}
	})

	t.Run("loads the workspace .tntrules dotfile once", func(t *testing.T) {
		dir := setup(t)
		writeFileForTest(t, filepath.Join(dir, ".tntrules"), "TNT_RULES_DOTFILE")

		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, []string{}, nil, false, "")
		block := message[strings.Index(message, `<context name="userRules">`):]
		for _, want := range []string{"Rules from .tntrules:", "TNT_RULES_DOTFILE"} {
			if !strings.Contains(block, want) {
				t.Errorf("block missing %q", want)
			}
		}
		if count := strings.Count(block, "TNT_RULES_DOTFILE"); count != 1 {
			t.Errorf("expected one .tntrules body, got %d", count)
		}
	})

	t.Run("starts the rules block with what the block is for", func(t *testing.T) {
		dir := setup(t)
		writeFileForTest(t, filepath.Join(dir, "AGENTS.md"), "ONLY_RULE")

		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, []string{}, nil, false, "")
		block := message[strings.Index(message, `<context name="userRules">`):]
		if !strings.HasPrefix(block, `<context name="userRules">`) {
			t.Fatal("block should start with userRules open tag")
		}
		if strings.Index(block, prompt.RulesPreamble) >= strings.Index(block, "ONLY_RULE") {
			t.Error("preamble should come before rules")
		}
	})

	t.Run("invents no layer when the project has no instruction file", func(t *testing.T) {
		setup(t)
		message := coreagent.ConstructSystemMessage(permissions.PermissionModeDefault, []string{}, nil, false, "")
		for _, unwanted := range []string{"Rules from", "[Includes:"} {
			if strings.Contains(message, unwanted) {
				t.Errorf("message should not contain %q", unwanted)
			}
		}
	})

	t.Run("reads the managed tier before the project's, in listed order", func(t *testing.T) {
		dir := setup(t)
		managed := filepath.Join(dir, "managed-rules")
		writeFileForTest(t, filepath.Join(managed, "z-last.md"), "ZED_MANAGED_RULE")
		writeFileForTest(t, filepath.Join(managed, "a-first.md"), "ABC_MANAGED_RULE")
		writeFileForTest(t, filepath.Join(managed, "nested", "deep.md"), "NESTED_MANAGED_RULE")
		writeFileForTest(t, filepath.Join(dir, ".tnt", "rules", "project.md"), "PROJECT_RULE_LAYER")
		t.Setenv("TNT_MANAGED_RULES_DIR", managed)

		rules := coreagent.LoadMarkdownRulesWithMetadata()
		bodies := make([]string, len(rules))
		for i, rule := range rules {
			bodies[i] = strings.TrimSpace(rule.Rule)
		}
		at := func(body string) int {
			for i, candidate := range bodies {
				if candidate == body {
					return i
				}
			}
			return -1
		}
		if at("ABC_MANAGED_RULE") < 0 || at("NESTED_MANAGED_RULE") < 0 {
			t.Fatalf("managed rules missing: %v", bodies)
		}
		if at("ABC_MANAGED_RULE") >= at("ZED_MANAGED_RULE") {
			t.Errorf("a-first should come before z-last: %v", bodies)
		}
		if at("ZED_MANAGED_RULE") >= at("PROJECT_RULE_LAYER") {
			t.Errorf("managed rules should come before project rules: %v", bodies)
		}
	})
}
