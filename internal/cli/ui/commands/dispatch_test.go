// 斜杠命令分发测试：/help、/language、/title、助手 prompt/rule、技能调用形式、
// 插件命令、/subagents 与 /back。
//
// 来源：extensions/cli/src/ui/commands/dispatch.test.ts
package commands

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/session"
	sdk "github.com/linanwanttodo/TNT/internal/packages/sdk"
)

func setupDispatchTest(t *testing.T) {
	t.Helper()
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previousLocale) })
}

func dispatchMockAssistant() sdk.AssistantConfig {
	return sdk.AssistantConfig{"name": "test-assistant", "version": "1.0.0"}
}

func TestDispatchHelp(t *testing.T) {
	setupDispatchTest(t)
	result := HandleSlashCommands("/help", dispatchMockAssistant())
	if result == nil {
		t.Fatal("expected result")
	}
	for _, want := range []string{
		"Keyboard Shortcuts:", "Up/Down", "Tab", "Enter", "Shift+Enter",
		"Ctrl+P", "Ctrl+F", "Ctrl+C", "Ctrl+D", "Ctrl+L", "Shift+Tab", "Esc",
		"Special Characters:", "@", "/",
	} {
		if !strings.Contains(result.Output, want) {
			t.Fatalf("output missing %q", want)
		}
	}
}

func TestDispatchLanguageSwitch(t *testing.T) {
	setupDispatchTest(t)
	original := i18n.GetLocale()
	t.Cleanup(func() { i18n.SetLocale(original) })
	result := HandleSlashCommands("/language zh-CN", dispatchMockAssistant())
	if i18n.GetLocale() != i18n.LocaleZhCN {
		t.Fatalf("expected zh-CN, got %s", i18n.GetLocale())
	}
	if result == nil || !strings.Contains(result.Output, "语言已切换为 zh-CN") {
		t.Fatalf("unexpected output: %+v", result)
	}
}

func TestDispatchTitleAndRename(t *testing.T) {
	setupDispatchTest(t)
	session.GetSessionManager().SetSession(core.Session{SessionID: "title-session"})

	result := HandleSlashCommands("/title My New Session Title", dispatchMockAssistant())
	if result == nil || !strings.Contains(result.Output, `Session title updated to: "My New Session Title"`) {
		t.Fatalf("unexpected output: %+v", result)
	}
	if got := session.GetCurrentSession().Title; got != "My New Session Title" {
		t.Fatalf("title = %q", got)
	}

	empty := HandleSlashCommands("/title   ", dispatchMockAssistant())
	if empty == nil || !strings.Contains(empty.Output, "Please provide a title. Usage: /title <your title>") {
		t.Fatalf("unexpected empty title output: %+v", empty)
	}

	renamed := HandleSlashCommands("/rename My Renamed Session", dispatchMockAssistant())
	if renamed == nil || !strings.Contains(renamed.Output, `Session title updated to: "My Renamed Session"`) {
		t.Fatalf("unexpected rename output: %+v", renamed)
	}
}

func TestDispatchAssistantPromptsAndRules(t *testing.T) {
	setupDispatchTest(t)
	assistant := dispatchMockAssistant()
	assistant["prompts"] = []any{map[string]any{
		"name":        "explain",
		"description": "Explain the code",
		"prompt":      "Please explain the following code:",
	}}
	promptResult := HandleSlashCommands("/explain some code", assistant)
	if promptResult == nil || promptResult.NewInput != "Please explain the following code:some code" {
		t.Fatalf("unexpected prompt result: %+v", promptResult)
	}

	ruleAssistant := dispatchMockAssistant()
	ruleAssistant["rules"] = []any{map[string]any{
		"name":      "review",
		"rule":      "Perform a code review on the following:",
		"invokable": true,
	}}
	ruleResult := HandleSlashCommands("/review some code", ruleAssistant)
	if ruleResult == nil || ruleResult.NewInput != "Perform a code review on the following: some code" {
		t.Fatalf("unexpected rule result: %+v", ruleResult)
	}

	nonInvokable := dispatchMockAssistant()
	nonInvokable["rules"] = []any{map[string]any{
		"name":      "regular",
		"rule":      "This is a regular rule",
		"invokable": false,
	}}
	if result := HandleSlashCommands("/regular", nonInvokable); result != nil {
		t.Fatalf("non-invokable rule should return nil, got %+v", result)
	}

	mixed := dispatchMockAssistant()
	mixed["rules"] = []any{
		"string rule",
		map[string]any{
			"name":      "analyze",
			"rule":      "Analyze the following code for patterns:",
			"invokable": true,
		},
	}
	mixedResult := HandleSlashCommands("/analyze my code", mixed)
	if mixedResult == nil || mixedResult.NewInput != "Analyze the following code for patterns: my code" {
		t.Fatalf("unexpected mixed rule result: %+v", mixedResult)
	}
}

func TestDispatchSkillInvocationForms(t *testing.T) {
	setupDispatchTest(t)
	workdir := t.TempDir()
	skillDir := filepath.Join(workdir, ".tnt", "skills", "demo")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"),
		[]byte("---\nname: demo\ndescription: Demo skill\n---\nDemo body\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	originalCwd, _ := os.Getwd()
	if err := os.Chdir(workdir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(originalCwd) })
	t.Setenv("HOME", workdir)

	for _, input := range []string{"/skills:demo", "/skills：demo", "/skill-demo", "/demo"} {
		result := HandleSlashCommands(input, dispatchMockAssistant())
		if result == nil || !strings.Contains(result.NewInput, `"demo"`) {
			t.Fatalf("%s: unexpected result %+v", input, result)
		}
	}
}

func TestDispatchPluginCommands(t *testing.T) {
	setupDispatchTest(t)
	pluginsDir := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	root := filepath.Join(pluginsDir, "cache", "local-market", "sample", "1.0.0")
	if err := os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "commands"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest, _ := json.Marshal(map[string]any{"name": "sample"})
	if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "commands", "review.md"), []byte("Review body"), 0o644); err != nil {
		t.Fatal(err)
	}
	marketplaces, _ := json.Marshal(map[string]any{
		"local-market": map[string]any{
			"source":          map[string]any{"source": "directory", "path": pluginsDir},
			"installLocation": filepath.Join(pluginsDir, "marketplace.json"),
		},
	})
	if err := os.WriteFile(filepath.Join(pluginsDir, "known_marketplaces.json"), marketplaces, 0o644); err != nil {
		t.Fatal(err)
	}
	plugins.InvalidatePluginCache()

	withArgs := HandleSlashCommands("/sample:review src/app.ts", dispatchMockAssistant())
	if withArgs == nil || withArgs.NewInput != "Review body\n\nsrc/app.ts" {
		t.Fatalf("unexpected plugin result: %+v", withArgs)
	}
	withoutArgs := HandleSlashCommands("/sample:review", dispatchMockAssistant())
	if withoutArgs == nil || withoutArgs.NewInput != "Review body" {
		t.Fatalf("unexpected plugin result: %+v", withoutArgs)
	}
}

func TestDispatchSubagentsAndBack(t *testing.T) {
	setupDispatchTest(t)
	session.GetSessionManager().SetSession(core.Session{SessionID: "parent"})

	empty := HandleSlashCommands("/subagents", dispatchMockAssistant())
	if empty == nil || !strings.Contains(empty.Output, "No subagent sessions for this conversation yet.") {
		t.Fatalf("unexpected empty output: %+v", empty)
	}

	session.SaveSubagentSession(session.SaveSubagentSessionOptions{
		ParentSessionID: "parent",
		SubagentType:    "Explore",
		History: []core.ChatHistoryItem{{
			Message: core.ChatMessage{Role: "user", Content: "Find the parser\nmore"},
		}},
	})
	session.SaveSubagentSession(session.SaveSubagentSessionOptions{
		ParentSessionID: "parent",
		SubagentType:    "Plan",
		History: []core.ChatHistoryItem{{
			Message: core.ChatMessage{Role: "user", Content: "Plan the work"},
		}},
	})

	listed := HandleSlashCommands("/subagents", dispatchMockAssistant())
	if listed == nil || !strings.Contains(listed.Output, "Subagent sessions (2)") ||
		!strings.Contains(listed.Output, "Explore") || !strings.Contains(listed.Output, "Plan") {
		t.Fatalf("unexpected listed output: %+v", listed)
	}
	if !listed.OpenSubagentsSelector {
		t.Fatal("expected subagents picker")
	}

	i18n.SetLocale(i18n.LocaleZhCN)
	localized := HandleSlashCommands("/subagents", dispatchMockAssistant())
	if localized == nil || !strings.Contains(localized.Output, "子代理会话") {
		t.Fatalf("unexpected localized output: %+v", localized)
	}
	i18n.SetLocale(i18n.LocaleEn)

	session.GetSessionManager().SetSession(core.Session{
		SessionID:       "parent:one",
		ParentSessionID: "parent",
	})
	back := HandleSlashCommands("/back", dispatchMockAssistant())
	if back == nil || back.LoadSessionID != "parent" {
		t.Fatalf("unexpected back result: %+v", back)
	}
	parentAlias := HandleSlashCommands("/parent", dispatchMockAssistant())
	if parentAlias == nil || parentAlias.LoadSessionID != "parent" {
		t.Fatalf("unexpected parent result: %+v", parentAlias)
	}

	session.GetSessionManager().SetSession(core.Session{SessionID: "parent"})
	rootBack := HandleSlashCommands("/back", dispatchMockAssistant())
	if rootBack == nil || rootBack.LoadSessionID != "" ||
		!strings.Contains(rootBack.Output, "not a delegated session") {
		t.Fatalf("unexpected root back result: %+v", rootBack)
	}
}
