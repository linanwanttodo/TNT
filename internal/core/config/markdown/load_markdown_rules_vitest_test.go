// markdown 规则加载（agent 文件、@include 展开与安全边界）测试。
//
// 来源：core/config/markdown/loadMarkdownRules.vitest.ts
package markdown

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/config"
)

// ruleMockIDE 只实现规则加载用到的 IDE 方法。
type ruleMockIDE struct {
	core.IDE
	files map[string]string
}

func (m *ruleMockIDE) GetWorkspaceDirs(ctx context.Context) ([]string, error) {
	return []string{"file:///workspace"}, nil
}

func (m *ruleMockIDE) FileExists(ctx context.Context, uri string) (bool, error) {
	_, ok := m.files[uri]
	return ok, nil
}

func (m *ruleMockIDE) ReadFile(ctx context.Context, uri string) (string, error) {
	return m.files[uri], nil
}

func newRuleTestIDE(files map[string]string) *ruleMockIDE {
	return &ruleMockIDE{files: files}
}

// isolateRuleTest 屏蔽 .tnt 扫描与 RTK 探测，让测试只看 fixture 里的文件。
func isolateRuleTest(t *testing.T) {
	previousDotTnt := getAllDotTntDefinitionFilesHook
	previousRtk := resolveRtkPathHook
	getAllDotTntDefinitionFilesHook = func(ctx context.Context, ide core.IDE, options config.LoadAssistantFilesOptions, subDirName string) ([]config.DefinitionFile, error) {
		return nil, nil
	}
	resolveRtkPathHook = func() (string, bool) { return "", false }
	t.Setenv("TNT_DISABLE_RTK", "1")
	t.Cleanup(func() {
		getAllDotTntDefinitionFilesHook = previousDotTnt
		resolveRtkPathHook = previousRtk
	})
}

func findRuleBySuffix(rules []core.RuleWithSource, suffix string) *core.RuleWithSource {
	for i := range rules {
		if strings.HasSuffix(rules[i].SourceFile, suffix) {
			return &rules[i]
		}
	}
	return nil
}

func TestFallsThroughToClaudeMdWhenAgentsMdAbsent(t *testing.T) {
	isolateRuleTest(t)
	ide := newRuleTestIDE(map[string]string{
		"file:///workspace/CLAUDE.md": "Project conventions here.",
	})
	rules, _, err := LoadMarkdownRules(context.Background(), ide)
	if err != nil {
		t.Fatalf("LoadMarkdownRules: %v", err)
	}
	agent := findRuleBySuffix(rules, "CLAUDE.md")
	if agent == nil {
		t.Fatalf("expected CLAUDE.md rule, got %+v", rules)
	}
	if !strings.Contains(agent.Rule, "Project conventions here.") {
		t.Fatalf("rule missing content: %s", agent.Rule)
	}
	// 仓库规则应被标记为约定，而不是用户指令。
	if !strings.Contains(agent.Rule, "repository conventions") {
		t.Fatalf("rule missing repository conventions label: %s", agent.Rule)
	}
}

func TestExpandsWorkspaceInclude(t *testing.T) {
	isolateRuleTest(t)
	ide := newRuleTestIDE(map[string]string{
		"file:///workspace/AGENTS.md": "Main rules.\n\n@RTK.md\n",
		"file:///workspace/RTK.md":    "Prefer `rtk <command>`.",
	})
	rules, _, err := LoadMarkdownRules(context.Background(), ide)
	if err != nil {
		t.Fatalf("LoadMarkdownRules: %v", err)
	}
	agent := findRuleBySuffix(rules, "AGENTS.md")
	if agent == nil {
		t.Fatalf("expected AGENTS.md rule, got %+v", rules)
	}
	if !strings.Contains(agent.Rule, "Prefer `rtk <command>`.") {
		t.Fatalf("include not expanded: %s", agent.Rule)
	}
}

func TestCopiesIncludedTextLookingLikeReplacementPattern(t *testing.T) {
	isolateRuleTest(t)
	ide := newRuleTestIDE(map[string]string{
		"file:///workspace/AGENTS.md": "Main rules.\n\n@RTK.md\n",
		"file:///workspace/RTK.md":    "Use $& and $1 and $' literally.",
	})
	rules, _, err := LoadMarkdownRules(context.Background(), ide)
	if err != nil {
		t.Fatalf("LoadMarkdownRules: %v", err)
	}
	agent := findRuleBySuffix(rules, "AGENTS.md")
	if agent == nil {
		t.Fatalf("expected AGENTS.md rule, got %+v", rules)
	}
	if !strings.Contains(agent.Rule, "Use $& and $1 and $' literally.") {
		t.Fatalf("replacement-pattern-like text was mangled: %s", agent.Rule)
	}
}

func TestRefusesIncludesEscapingAllowedRoots(t *testing.T) {
	isolateRuleTest(t)
	ide := newRuleTestIDE(map[string]string{
		"file:///workspace/AGENTS.md": "Rules.\n\n@../secret.md\n",
		"file:///secret.md":           "should never be read into the prompt",
	})
	expanded, err := ExpandRuleIncludes(
		context.Background(),
		ide,
		"Rules.\n\n@../secret.md\n",
		"file:///workspace/AGENTS.md",
		[]string{"file:///workspace"},
	)
	if err != nil {
		t.Fatalf("ExpandRuleIncludes: %v", err)
	}
	if strings.Contains(expanded, "should never be read") {
		t.Fatalf("include escaped allowed roots: %s", expanded)
	}
	if !strings.Contains(expanded, "was not included") {
		t.Fatalf("refused include not noted: %s", expanded)
	}
}

func TestStopsCircularIncludes(t *testing.T) {
	isolateRuleTest(t)
	ide := newRuleTestIDE(map[string]string{
		"file:///workspace/a.md": "A\n\n@b.md\n",
		"file:///workspace/b.md": "B\n\n@a.md\n",
	})
	expanded, err := ExpandRuleIncludes(
		context.Background(),
		ide,
		"A\n\n@b.md\n",
		"file:///workspace/a.md",
		[]string{"file:///workspace"},
	)
	if err != nil {
		t.Fatalf("ExpandRuleIncludes: %v", err)
	}
	if !strings.Contains(expanded, "circular") {
		t.Fatalf("circular include not stopped: %s", expanded)
	}
}
