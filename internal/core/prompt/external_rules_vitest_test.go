// 用户级外部规则读取的单元测试（翻译自 core/prompt/externalRules.vitest.ts）。
package prompt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeExternal(t *testing.T, home, rel, content string) {
	t.Helper()
	file := filepath.Join(home, rel)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadGlobalExternalRules(t *testing.T) {
	home := t.TempDir()
	writeExternal(t, home, ".codex/RTK.md", "Prefer `rtk <command>` for shell output.")
	writeExternal(t, home, ".codex/AGENTS.md", "Global rules.\n\n@RTK.md\n")

	rules := LoadGlobalExternalRules(home)
	if len(rules) != 1 {
		t.Fatalf("rules = %d", len(rules))
	}
	if !strings.Contains(rules[0].Text, "Global rules.") || !strings.Contains(rules[0].Text, "Prefer `rtk <command>`") {
		t.Errorf("text = %q", rules[0].Text)
	}
	texts := make([]string, 0, len(rules))
	for _, rule := range rules {
		texts = append(texts, rule.Text)
	}
	if !HasRtkGuidance(texts) {
		t.Error("expected RTK guidance")
	}
}

func TestLoadGlobalExternalRulesStandaloneRTK(t *testing.T) {
	home := t.TempDir()
	writeExternal(t, home, ".claude/RTK.md", "Use `rtk git status` instead of raw git.")
	rules := LoadGlobalExternalRules(home)
	if len(rules) != 1 || !strings.Contains(rules[0].ID, "RTK.md") {
		t.Errorf("rules = %+v", rules)
	}
}

func TestLoadGlobalExternalRulesDedupe(t *testing.T) {
	home := t.TempDir()
	writeExternal(t, home, ".codex/AGENTS.md", "Same guidance.")
	writeExternal(t, home, ".claude/CLAUDE.md", "Same guidance.")
	writeExternal(t, home, ".gemini/GEMINI.md", "Different guidance.")
	rules := LoadGlobalExternalRules(home)
	if len(rules) != 2 {
		t.Errorf("rules = %d", len(rules))
	}
}

func TestLoadGlobalExternalRulesEmpty(t *testing.T) {
	home := t.TempDir()
	if rules := LoadGlobalExternalRules(home); len(rules) != 0 {
		t.Errorf("rules = %+v", rules)
	}
}
