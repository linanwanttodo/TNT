// 管理类命令测试（/config、/permissions、/memory、/hooks、/agents、/context）：
// 全部对临时 fixture 目录树运行，不碰操作者的 home。
//
// 来源：extensions/cli/src/ui/commands/handlers/management.test.ts
package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/context"
	"github.com/linanwanttodo/TNT/internal/core/hooks"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/indexing"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

type managementFixture struct {
	root      string
	cwd       string
	home      string
	globalDir string
}

func setupManagementFixture(t *testing.T) managementFixture {
	t.Helper()
	root := t.TempDir()
	fixture := managementFixture{
		root:      root,
		cwd:       filepath.Join(root, "project"),
		home:      filepath.Join(root, "home"),
		globalDir: filepath.Join(root, "global"),
	}
	for _, dir := range []string{fixture.cwd, fixture.home, fixture.globalDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("TNT_GLOBAL_DIR", fixture.globalDir)
	t.Setenv("TNT_PLUGINS_DIR", filepath.Join(root, "plugins"))
	// 与 TS 测试隔离一致：不读取机器上真实的 ~/.claude/plugins 迁移源。
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(root, "no-claude-plugins"))
	plugins.InvalidatePluginCache()
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() {
		plugins.InvalidatePluginCache()
		i18n.SetLocale(previousLocale)
	})
	// 命令会打开全局索引 sqlite；先关句柄，否则 Windows 上临时目录清理删不掉。
	t.Cleanup(func() { _ = indexing.SqliteDb.Close() })
	return fixture
}

func (fixture managementFixture) deps() ManagementDeps {
	return ManagementDeps{Cwd: fixture.cwd, HomeDir: fixture.home}
}

func writeJSONFixture(t *testing.T, file string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, encoded, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSONFixture(t *testing.T, file string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("read %s: %v", file, err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("decode %s: %v", file, err)
	}
	return decoded
}

func TestManagementConfigCommand(t *testing.T) {
	t.Run("sets, gets and unsets a known key in the user layer", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		set := HandleManagementConfig([]string{"set", "defaultMode", "plan"}, fixture.deps())
		if !strings.Contains(set.Output, `Set defaultMode = "plan"`) {
			t.Fatalf("unexpected set output: %q", set.Output)
		}
		settingsFile := filepath.Join(fixture.globalDir, "settings.json")
		if readJSONFixture(t, settingsFile)["defaultMode"] != "plan" {
			t.Fatalf("defaultMode not written")
		}
		got := HandleManagementConfig([]string{"get", "defaultMode"}, fixture.deps())
		if !strings.Contains(got.Output, `defaultMode = "plan"`) || !strings.Contains(got.Output, "settings.json") {
			t.Fatalf("unexpected get output: %q", got.Output)
		}
		unset := HandleManagementConfig([]string{"unset", "defaultMode"}, fixture.deps())
		if !strings.Contains(unset.Output, "Removed defaultMode") {
			t.Fatalf("unexpected unset output: %q", unset.Output)
		}
		if !strings.Contains(HandleManagementConfig([]string{"get", "defaultMode"}, fixture.deps()).Output, "unset") {
			t.Fatalf("expected unset marker")
		}
	})

	t.Run("refuses unknown keys and invalid values, listing what is known", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		unknown := HandleManagementConfig([]string{"set", "nope", "1"}, fixture.deps())
		if !strings.Contains(unknown.Output, `Unknown settings key "nope"`) ||
			!strings.Contains(unknown.Output, "defaultMode") {
			t.Fatalf("unexpected unknown output: %q", unknown.Output)
		}
		if _, err := os.Stat(filepath.Join(fixture.globalDir, "settings.json")); err == nil {
			t.Fatal("settings.json should not be created")
		}
		invalid := HandleManagementConfig([]string{"set", "defaultMode", "yolo"}, fixture.deps())
		if !strings.Contains(invalid.Output, "expects one of") {
			t.Fatalf("unexpected invalid output: %q", invalid.Output)
		}
		badBool := HandleManagementConfig([]string{"set", "disableAllHooks", "yes"}, fixture.deps())
		if !strings.Contains(badBool.Output, "expects true or false") {
			t.Fatalf("unexpected bad bool output: %q", badBool.Output)
		}
	})

	t.Run("writes the project layer on request and parses booleans/lists", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		set := HandleManagementConfig([]string{"set", "--project", "userBrief", "false"}, fixture.deps())
		if !strings.Contains(set.Output, "project layer") {
			t.Fatalf("unexpected set output: %q", set.Output)
		}
		projectSettings := readJSONFixture(t, filepath.Join(fixture.cwd, ".tnt", "settings.json"))
		if projectSettings["userBrief"] != false {
			t.Fatalf("expected userBrief false, got %v", projectSettings["userBrief"])
		}
		HandleManagementConfig([]string{"set", "enabledPlugins", "a, b"}, fixture.deps())
		userSettings := readJSONFixture(t, filepath.Join(fixture.globalDir, "settings.json"))
		list, _ := userSettings["enabledPlugins"].([]any)
		if len(list) != 2 || list[0] != "a" || list[1] != "b" {
			t.Fatalf("unexpected enabledPlugins: %v", userSettings["enabledPlugins"])
		}
	})
}

func TestManagementPermissions(t *testing.T) {
	t.Run("lists rules with their layer and adds/removes user rules", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		writeJSONFixture(t, filepath.Join(fixture.globalDir, "settings.json"), map[string]any{
			"permissions": map[string]any{"allow": []string{"Read"}, "deny": []string{"Bash(rm*)"}},
		})
		listed := HandlePermissions([]string{"list"}, fixture.deps())
		for _, want := range []string{"allow: Read", "deny: Bash(rm*)", "Mode:"} {
			if !strings.Contains(listed.Output, want) {
				t.Fatalf("output missing %q: %q", want, listed.Output)
			}
		}
		added := HandlePermissions([]string{"add", "allow", "Bash(ls*)"}, fixture.deps())
		if !strings.Contains(added.Output, "Added allow rule Bash(ls*)") {
			t.Fatalf("unexpected add output: %q", added.Output)
		}
		settings := readJSONFixture(t, filepath.Join(fixture.globalDir, "settings.json"))
		allow := settings["permissions"].(map[string]any)["allow"].([]any)
		if len(allow) != 2 || allow[0] != "Read" || allow[1] != "Bash(ls*)" {
			t.Fatalf("unexpected allow list: %v", allow)
		}
		removed := HandlePermissions([]string{"remove", "allow", "Bash(ls*)"}, fixture.deps())
		if !strings.Contains(removed.Output, "Removed allow rule") {
			t.Fatalf("unexpected remove output: %q", removed.Output)
		}
		settings = readJSONFixture(t, filepath.Join(fixture.globalDir, "settings.json"))
		allow = settings["permissions"].(map[string]any)["allow"].([]any)
		if len(allow) != 1 || allow[0] != "Read" {
			t.Fatalf("unexpected allow list after remove: %v", allow)
		}
		missing := HandlePermissions([]string{"remove", "allow", "Bash(ls*)"}, fixture.deps())
		if !strings.Contains(missing.Output, "No allow rule in user settings") {
			t.Fatalf("unexpected missing output: %q", missing.Output)
		}
	})

	t.Run("shows and switches the session mode, refusing unknown modes", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		shown := HandlePermissions([]string{"mode"}, fixture.deps())
		if !strings.Contains(shown.Output, "Mode:") {
			t.Fatalf("unexpected mode output: %q", shown.Output)
		}
		bad := HandlePermissions([]string{"mode", "yolo"}, fixture.deps())
		if !strings.Contains(bad.Output, "Unknown mode yolo") {
			t.Fatalf("unexpected bad mode output: %q", bad.Output)
		}
		switched := HandlePermissions([]string{"mode", "plan"}, fixture.deps())
		if !strings.Contains(switched.Output, "switched to plan") {
			t.Fatalf("unexpected switch output: %q", switched.Output)
		}
		if !strings.Contains(HandlePermissions([]string{"mode"}, fixture.deps()).Output, "Mode: plan") {
			t.Fatal("mode not switched")
		}
		HandlePermissions([]string{"mode", "default"}, fixture.deps())
	})
}

func TestManagementMemory(t *testing.T) {
	t.Run("lists memory and instruction files and shows their contents", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		if err := os.WriteFile(filepath.Join(fixture.globalDir, "TNT.md"), []byte("# Global lessons\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fixture.cwd, "AGENTS.md"), []byte("# Project rules\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(fixture.cwd, ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		listed := HandleMemory([]string{"list"}, fixture.deps())
		for _, want := range []string{
			"Memory injection: enabled",
			filepath.Join(fixture.globalDir, "TNT.md"),
			"AGENTS.md",
			"# Project rules",
		} {
			if !strings.Contains(listed.Output, want) {
				t.Fatalf("output missing %q: %q", want, listed.Output)
			}
		}
		shown := HandleMemory([]string{"show", "1"}, fixture.deps())
		if !strings.Contains(shown.Output, "# Global lessons") || !strings.Contains(shown.Output, "Edit it at that path") {
			t.Fatalf("unexpected show output: %q", shown.Output)
		}
	})

	t.Run("adds one memory file per note and lists it with its age", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		added := HandleMemory([]string{
			"add", "Integration", "tests", "need", "the", "forks", "pool", "--tags", "ci",
		}, fixture.deps())
		file := filepath.Join(fixture.cwd, ".tnt", "memory", "integration-tests-need-the-forks-pool.md")
		if !strings.Contains(added.Output, file) {
			t.Fatalf("output missing file path: %q", added.Output)
		}
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("read memory file: %v", err)
		}
		if !strings.Contains(string(content), "type: project") || !strings.Contains(string(content), "tags: [ci]") {
			t.Fatalf("unexpected memory content: %s", content)
		}
		listed := HandleMemory([]string{"list"}, fixture.deps())
		if !strings.Contains(listed.Output, "Stored memories: 1 active") {
			t.Fatalf("unexpected list output: %q", listed.Output)
		}
		if !strings.Contains(listed.Output, "integration-tests-need-the-forks-pool | project | today | Integration tests need the forks pool") {
			t.Fatalf("unexpected active row: %q", listed.Output)
		}
		again := HandleMemory([]string{"add", "Integration", "tests", "need", "the", "forks", "pool"}, fixture.deps())
		if !strings.Contains(again.Output, "exists") {
			t.Fatalf("unexpected duplicate output: %q", again.Output)
		}
	})

	t.Run("keeps a team memory under the team directory and rejects a traversal", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		added := HandleMemory([]string{"add", "Reviews land within a day", "--team", "platform"}, fixture.deps())
		wantPath := filepath.Join(fixture.globalDir, "teams", "platform", "memory", "reviews-land-within-a-day.md")
		if !strings.Contains(added.Output, wantPath) {
			t.Fatalf("output missing team path: %q", added.Output)
		}
		rejected := HandleMemory([]string{"add", "Sneaky note", "--team", "../escape"}, fixture.deps())
		if !strings.Contains(rejected.Output, "not a usable team name") {
			t.Fatalf("unexpected traversal output: %q", rejected.Output)
		}
	})

	t.Run("prunes an expired memory into the archive, dry run first", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		dir := filepath.Join(fixture.globalDir, "memory")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		stale := filepath.Join(dir, "stale.md")
		if err := os.WriteFile(stale, []byte("---\ndescription: stale note\ntype: project\nexpires: 2020-01-01\n---\nbody\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		dry := HandleMemory([]string{"prune", "--dry-run"}, fixture.deps())
		if !strings.Contains(dry.Output, "would archive") {
			t.Fatalf("unexpected dry run output: %q", dry.Output)
		}
		if _, err := os.Stat(stale); err != nil {
			t.Fatal("dry run should keep the file")
		}
		pruned := HandleMemory([]string{"prune"}, fixture.deps())
		if !strings.Contains(pruned.Output, "archived") {
			t.Fatalf("unexpected prune output: %q", pruned.Output)
		}
		if _, err := os.Stat(stale); err == nil {
			t.Fatal("stale memory should be archived")
		}
		if _, err := os.Stat(filepath.Join(dir, "archive", "stale.md")); err != nil {
			t.Fatal("archived memory missing")
		}
	})

	t.Run("switches recall off without switching memory off", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		if !strings.Contains(HandleMemory([]string{"recall", "off"}, fixture.deps()).Output, "recall off") {
			t.Fatal("expected recall off")
		}
		listed := HandleMemory([]string{"list"}, fixture.deps()).Output
		if !strings.Contains(listed, "Recall: off") || !strings.Contains(listed, "Memory injection: enabled") {
			t.Fatalf("unexpected list output: %q", listed)
		}
		if !strings.Contains(HandleMemory([]string{"recall", "on"}, fixture.deps()).Output, "recall on") {
			t.Fatal("expected recall on")
		}
		if !strings.Contains(HandleMemory([]string{"max", "3"}, fixture.deps()).Output, "At most 3 memories") {
			t.Fatal("expected max 3")
		}
		if !strings.Contains(HandleMemory([]string{"max", "99"}, fixture.deps()).Output, "Use a number from 0 to 10") {
			t.Fatal("expected range error")
		}
	})

	t.Run("toggles memory injection through the real state file", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		if !strings.Contains(HandleMemory([]string{"disable"}, fixture.deps()).Output, "disabled") {
			t.Fatal("expected disabled")
		}
		if !strings.Contains(HandleMemory([]string{"list"}, fixture.deps()).Output, "Memory injection: disabled") {
			t.Fatal("expected disabled state")
		}
		if !strings.Contains(HandleMemory([]string{"enable"}, fixture.deps()).Output, "enabled") {
			t.Fatal("expected enabled")
		}
	})

	t.Run("toggles background consolidation and the small-model pass", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		if !strings.Contains(HandleMemory([]string{"list"}, fixture.deps()).Output, "Auto-consolidate: on") {
			t.Fatal("expected auto on by default")
		}
		if !strings.Contains(HandleMemory([]string{"auto", "off"}, fixture.deps()).Output, "Background consolidation disabled") {
			t.Fatal("expected auto off output")
		}
		if !strings.Contains(HandleMemory([]string{"list"}, fixture.deps()).Output, "Auto-consolidate: off") {
			t.Fatal("expected auto off state")
		}
		if !strings.Contains(HandleMemory([]string{"auto", "on"}, fixture.deps()).Output, "Background consolidation enabled") {
			t.Fatal("expected auto on output")
		}
		if !strings.Contains(HandleMemory([]string{"model", "on"}, fixture.deps()).Output, "summarize-role") {
			t.Fatal("expected model on output")
		}
		if !strings.Contains(HandleMemory([]string{"list"}, fixture.deps()).Output, "Small-model distillation: on") {
			t.Fatal("expected model on state")
		}
		if !strings.Contains(HandleMemory([]string{"model", "off"}, fixture.deps()).Output, "Small-model distillation disabled") {
			t.Fatal("expected model off output")
		}
	})

	t.Run("disables, re-enables, removes and reports an unknown memory", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		HandleMemory([]string{"add", "Use", "pnpm", "in", "this", "repo"}, fixture.deps())
		slug := "use-pnpm-in-this-repo"
		if !strings.Contains(HandleMemory([]string{"disable", slug}, fixture.deps()).Output, "Disabled "+slug) {
			t.Fatal("expected disabled output")
		}
		if strings.Contains(HandleMemory([]string{"list"}, fixture.deps()).Output, "  "+slug+" |") {
			t.Fatal("disabled memory should not be listed")
		}
		if !strings.Contains(HandleMemory([]string{"enable", slug}, fixture.deps()).Output, "Enabled "+slug) {
			t.Fatal("expected enabled output")
		}
		if !strings.Contains(HandleMemory([]string{"list"}, fixture.deps()).Output, slug+" | project | today") {
			t.Fatal("expected re-enabled memory listed")
		}
		if !strings.Contains(HandleMemory([]string{"remove", slug}, fixture.deps()).Output, "Archived") {
			t.Fatal("expected archived output")
		}
		if _, err := os.Stat(filepath.Join(fixture.cwd, ".tnt", "memory", "archive", slug+".md")); err != nil {
			t.Fatal("archived memory file missing")
		}
		if !strings.Contains(HandleMemory([]string{"remove", slug}, fixture.deps()).Output, "No active memory named") {
			t.Fatal("expected unknown memory output")
		}
	})

	t.Run("reports when there is no consolidation run to undo", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		if !strings.Contains(HandleMemory([]string{"undo"}, fixture.deps()).Output, "No consolidation run to undo") {
			t.Fatal("expected undo none")
		}
	})
}

func TestManagementHooks(t *testing.T) {
	t.Run("lists hooks and disables one the loader then skips", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		writeJSONFixture(t, filepath.Join(fixture.globalDir, "settings.json"), map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{map[string]any{
					"matcher": "Bash",
					"hooks":   []any{map[string]any{"type": "command", "command": "echo check"}},
				}},
				"SessionStart": []any{map[string]any{
					"hooks": []any{map[string]any{"type": "command", "command": "echo hello"}},
				}},
			},
		})
		coreconfig.TrustProject(fixture.cwd)

		listed := HandleHooks([]string{"list"}, fixture.deps())
		if !strings.Contains(listed.Output, "PreToolUse [Bash] command: echo check") ||
			!strings.Contains(listed.Output, "SessionStart") {
			t.Fatalf("unexpected list output: %q", listed.Output)
		}
		disabled := HandleHooks([]string{"disable", "1"}, fixture.deps())
		if !strings.Contains(disabled.Output, "Disabled hook 1") {
			t.Fatalf("unexpected disable output: %q", disabled.Output)
		}
		loaded := hooks.LoadHooksConfig(fixture.cwd, fixture.home)
		if len(loaded.Hooks["PreToolUse"]) != 0 {
			t.Fatalf("disabled hook should be skipped, got %v", loaded.Hooks["PreToolUse"])
		}
		if len(loaded.Hooks["SessionStart"]) != 1 {
			t.Fatalf("SessionStart should stay, got %v", loaded.Hooks["SessionStart"])
		}
		if !strings.Contains(HandleHooks([]string{"list"}, fixture.deps()).Output, "[disabled]") {
			t.Fatal("expected disabled marker")
		}
		enabled := HandleHooks([]string{"enable", "1"}, fixture.deps())
		if !strings.Contains(enabled.Output, "Enabled hook 1") {
			t.Fatalf("unexpected enable output: %q", enabled.Output)
		}
		if len(hooks.LoadHooksConfig(fixture.cwd, fixture.home).Hooks["PreToolUse"]) != 1 {
			t.Fatal("enabled hook should be restored")
		}
	})
}

func TestManagementAgentsAndContext(t *testing.T) {
	t.Run("lists built-in and markdown agents", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		agentDir := filepath.Join(fixture.cwd, ".claude", "agents")
		if err := os.MkdirAll(agentDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(agentDir, "reviewer.md"),
			[]byte("---\nname: reviewer\ndescription: Reviews diffs\n---\nYou review.\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		listed := HandleAgents(nil, fixture.deps())
		for _, want := range []string{"explore [built-in]", "reviewer", "Reviews diffs"} {
			if !strings.Contains(listed.Output, want) {
				t.Fatalf("output missing %q: %q", want, listed.Output)
			}
		}
	})

	t.Run("reports a context estimate for the current session", func(t *testing.T) {
		setupManagementFixture(t)
		result := HandleContext(nil)
		for _, want := range []string{"History estimate", "System prompt:", "Tool definitions:", "conversation:"} {
			if !strings.Contains(result.Output, want) {
				t.Fatalf("output missing %q: %q", want, result.Output)
			}
		}
		if !result.LocalOnly {
			t.Fatal("expected localOnly")
		}
	})

	t.Run("renders the shared request breakdown with remaining and cache", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		current := session.GetCurrentSession()
		sessionID := current.SessionID
		recordContextUsageFixture(t, sessionID)
		t.Cleanup(context.ClearContextUsage)
		result := HandleContext(nil, fixture.deps())
		for _, want := range []string{
			"Context window: 200k",
			"System prompt: 1k tokens",
			"Tool definitions: 5k tokens",
			"conversation: 4k tokens",
			"Remaining: 190k tokens (95.0%)",
			"Cache: read 8k tokens, write 500",
			"Provider-measured",
		} {
			if !strings.Contains(result.Output, want) {
				t.Fatalf("output missing %q: %q", want, result.Output)
			}
		}
	})

	t.Run("sets the context window with /context <tokens>", func(t *testing.T) {
		fixture := setupManagementFixture(t)
		set := HandleContext([]string{"400000"}, fixture.deps())
		if !strings.Contains(set.Output, "Set context.contextWindow = 400000") ||
			!strings.Contains(set.Output, "user layer") {
			t.Fatalf("unexpected set output: %q", set.Output)
		}
		settings := readJSONFixture(t, filepath.Join(fixture.globalDir, "settings.json"))
		contextSection, _ := settings["context"].(map[string]any)
		if contextSection["contextWindow"] != float64(400000) {
			t.Fatalf("unexpected contextWindow: %v", contextSection["contextWindow"])
		}
		viaSet := HandleContext([]string{"set", "300000"}, fixture.deps())
		if !strings.Contains(viaSet.Output, "Set context.contextWindow = 300000") {
			t.Fatalf("unexpected set output: %q", viaSet.Output)
		}
		bad := HandleContext([]string{"500"}, fixture.deps())
		if !strings.Contains(bad.Output, "must be an integer between") {
			t.Fatalf("unexpected bad output: %q", bad.Output)
		}
		nonNumeric := HandleContext([]string{"big"}, fixture.deps())
		if !strings.Contains(nonNumeric.Output, "must be an integer between") {
			t.Fatalf("unexpected non-numeric output: %q", nonNumeric.Output)
		}
		suffixed := HandleContext([]string{"128k"}, fixture.deps())
		if !strings.Contains(suffixed.Output, "Set context.contextWindow = 128000") {
			t.Fatalf("unexpected suffixed output: %q", suffixed.Output)
		}
		mega := HandleContext([]string{"1M"}, fixture.deps())
		if !strings.Contains(mega.Output, "Set context.contextWindow = 1000000") {
			t.Fatalf("unexpected 1M output: %q", mega.Output)
		}
	})
}

func recordContextUsageFixture(t *testing.T, sessionID string) {
	t.Helper()
	contextWindow := 200000
	systemPrompt := 1000
	tools := 5000
	conversation := 4000
	messageCount := 2
	measured := 10500
	cacheRead := 8000
	cacheWrite := 500
	key := sessionID
	context.RecordContextUsage(&key, context.ContextUsageInput{
		ContextWindow:        &contextWindow,
		SystemPrompt:         &systemPrompt,
		Tools:                &tools,
		Conversation:         &conversation,
		MessageCount:         &messageCount,
		MeasuredPromptTokens: &measured,
		CacheReadTokens:      &cacheRead,
		CacheWriteTokens:     &cacheWrite,
	})
}
