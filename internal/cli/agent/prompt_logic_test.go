// 提示词逻辑不变量：规则实际加载顺序与前言声明一致、冲突优先级排序、
// 记忆条款与两层加载文件及升级规则一致。
//
// 来源：extensions/cli/src/agent/promptLogic.test.ts
package agent_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreagent "github.com/linanwanttodo/TNT/internal/core/agent"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/prompt"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

func writeFileForTest(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestPromptLogicInvariants(t *testing.T) {
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	writeFileForTest(t, filepath.Join(home, ".codex", "AGENTS.md"), "GLOBAL-RULE-BODY")
	writeFileForTest(t, filepath.Join(tmp, ".tntrules"), "TNT-RULES-BODY")
	writeFileForTest(t, filepath.Join(tmp, "AGENTS.local.md"), "AGENTS-LOCAL-BODY")
	writeFileForTest(t, filepath.Join(tmp, "AGENTS.md"), "PROJECT-DOC-BODY")
	writeFileForTest(t, filepath.Join(tmp, ".tnt", "rules", "m.md"),
		"---\nalwaysApply: true\n---\nMARKDOWN-RULE-BODY\n")

	t.Setenv("HOME", home)
	// Windows 上 os.UserHomeDir 读取 USERPROFILE。
	t.Setenv("USERPROFILE", home)
	t.Setenv("TNT_GLOBAL_DIR", home)
	t.Chdir(tmp)
	utils.SetMemoryEnabled(false)
	t.Cleanup(func() { utils.SetMemoryEnabled(true) })
	coreagent.SetConfigYamlRulesProvider(func() ([]string, error) {
		return []string{"CONFIG-YAML-BODY"}, nil
	})
	t.Cleanup(func() { coreagent.SetConfigYamlRulesProvider(nil) })

	t.Run("states the userRules precedence in the actual load order", func(t *testing.T) {
		sections := coreagent.BuildSystemMessageSections(permissions.PermissionModeDefault, []string{"--flag"}, nil, false, "")
		bodies := []string{}
		for _, section := range sections {
			if strings.HasPrefix(section.Name, "userRules:") {
				bodies = append(bodies, section.Text)
			}
		}

		position := func(needle string) int {
			for index, body := range bodies {
				if strings.Contains(body, needle) {
					return index
				}
			}
			return -1
		}
		actualOrder := []int{}
		for _, needle := range []string{
			"GLOBAL-RULE-BODY",
			"PROJECT-DOC-BODY",
			"TNT-RULES-BODY",
			"AGENTS-LOCAL-BODY",
			"--flag",
			"CONFIG-YAML-BODY",
			"MARKDOWN-RULE-BODY",
		} {
			actualOrder = append(actualOrder, position(needle))
		}
		for _, index := range actualOrder {
			if index < 0 {
				t.Fatalf("missing expected body layer: %v\nbodies=%v", actualOrder, bodies)
			}
		}
		for i := 1; i < len(actualOrder); i++ {
			if actualOrder[i-1] > actualOrder[i] {
				t.Fatalf("layers out of order: %v\nbodies=%v", actualOrder, bodies)
			}
		}

		stated := []int{}
		for _, token := range []string{
			"global instruction files",
			"project instruction files",
			".tntrules",
			"AGENTS.local.md",
			"--rule",
			"config.yaml rules",
			".tnt/rules/",
		} {
			stated = append(stated, strings.Index(prompt.RulesPreamble, token))
		}
		for _, index := range stated {
			if index < 0 {
				t.Fatalf("preamble missing token: %v", stated)
			}
		}
		for i := 1; i < len(stated); i++ {
			if stated[i-1] > stated[i] {
				t.Fatalf("preamble tokens out of order: %v", stated)
			}
		}
	})

	t.Run("ranks harness rules and the user's latest instruction above rule files", func(t *testing.T) {
		parts := strings.Split(llm.TNTAgentSystemPrompt, "# When rules conflict")
		if len(parts) < 2 {
			t.Fatal("base prompt missing conflict section")
		}
		clauseParts := strings.Split(parts[1], "# Honesty and uncertainty")
		clause := clauseParts[0]
		harness := strings.Index(clause, "system prompt")
		latest := strings.Index(clause, "latest direct instruction")
		files := strings.Index(clause, "rule files")
		if harness < 0 || latest <= harness || files <= latest {
			t.Fatalf("clause order wrong: harness=%d latest=%d files=%d", harness, latest, files)
		}
	})

	t.Run("makes memory writes consistent with both loaded memory layers and escalation", func(t *testing.T) {
		if !strings.Contains(llm.TNTMemoryClause, "~/.tnt/TNT.md") {
			t.Error("memory clause missing global TNT.md")
		}
		if !strings.Contains(llm.TNTMemoryClause, ".tnt/TNT.md") {
			t.Error("memory clause missing project TNT.md")
		}
		flat := strings.Join(strings.Fields(llm.TNTMemoryClause), " ")
		if !strings.Contains(flat, "equivalent line") {
			t.Error("memory clause missing dedupe check")
		}
		if !strings.Contains(flat, "does not need separate approval") {
			t.Error("memory clause missing approval exception")
		}
	})
}
