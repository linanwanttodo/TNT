// hooks 系统测试：配置加载、matcher 匹配、命令执行、退出码语义、
// JSON 输出解析、结果聚合与去重。
//
// 来源：extensions/cli/src/hooks/hooks.test.ts
package hooks

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	corehooks "github.com/linanwanttodo/TNT/internal/core/hooks"
)

// ---------------------------------------------------------------------------
// hookConfig tests
// ---------------------------------------------------------------------------

func strPtr(value string) *string { return &value }

func TestGetMatchingHookGroups(t *testing.T) {
	baseHooks := []corehooks.HookHandler{{Type: "command", Command: "echo hello"}}
	baseGroup := corehooks.HookMatcherGroup{Hooks: baseHooks}

	tests := []struct {
		name         string
		config       corehooks.HooksConfig
		eventName    string
		matcherValue *string
		want         int
	}{
		{
			name: "matches when no matcher is set",
			config: corehooks.HooksConfig{
				"PreToolUse": {baseGroup},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Bash"),
			want:         1,
		},
		{
			name: "matches when matcher is empty string",
			config: corehooks.HooksConfig{
				"PreToolUse": {{Matcher: "", Hooks: baseHooks}},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Bash"),
			want:         1,
		},
		{
			name: "matches when matcher is '*'",
			config: corehooks.HooksConfig{
				"PreToolUse": {{Matcher: "*", Hooks: baseHooks}},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Bash"),
			want:         1,
		},
		{
			name: "matches with regex matcher for Bash",
			config: corehooks.HooksConfig{
				"PreToolUse": {{Matcher: "^Bash$", Hooks: baseHooks}},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Bash"),
			want:         1,
		},
		{
			name: "does not match regex matcher for other tool",
			config: corehooks.HooksConfig{
				"PreToolUse": {{Matcher: "^Bash$", Hooks: baseHooks}},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Read"),
			want:         0,
		},
		{
			name: "matches partial regex",
			config: corehooks.HooksConfig{
				"PreToolUse": {{Matcher: "File", Hooks: baseHooks}},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("ReadFile"),
			want:         1,
		},
		{
			name: "does not match partial regex on another tool",
			config: corehooks.HooksConfig{
				"PreToolUse": {{Matcher: "File", Hooks: baseHooks}},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Bash"),
			want:         0,
		},
		{
			name:         "returns empty for missing event",
			config:       corehooks.HooksConfig{},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Bash"),
			want:         0,
		},
		{
			name: "matches all groups for a no-matcher event",
			config: corehooks.HooksConfig{
				"UserPromptSubmit": {
					{Matcher: "something", Hooks: baseHooks},
					baseGroup,
				},
			},
			eventName:    "UserPromptSubmit",
			matcherValue: nil,
			want:         2,
		},
		{
			name: "handles invalid regex gracefully",
			config: corehooks.HooksConfig{
				"PreToolUse": {{Matcher: "[invalid", Hooks: baseHooks}},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Bash"),
			want:         0,
		},
		{
			name: "filters multiple groups correctly",
			config: corehooks.HooksConfig{
				"PreToolUse": {
					{Matcher: "^Bash$", Hooks: []corehooks.HookHandler{{Type: "command", Command: "echo a"}}},
					{Matcher: "^Read$", Hooks: []corehooks.HookHandler{{Type: "command", Command: "echo b"}}},
					{Hooks: []corehooks.HookHandler{{Type: "command", Command: "echo c"}}},
				},
			},
			eventName:    "PreToolUse",
			matcherValue: strPtr("Bash"),
			want:         2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := corehooks.GetMatchingHookGroups(tt.config, tt.eventName, tt.matcherValue)
			if len(result) != tt.want {
				t.Fatalf("matched groups = %d, want %d", len(result), tt.want)
			}
		})
	}
}

type isolatedHooksEnv struct {
	fakeHome   string
	projectDir string
}

func setupIsolatedHooksEnv(t *testing.T) *isolatedHooksEnv {
	t.Helper()
	tmpDir := t.TempDir()
	env := &isolatedHooksEnv{
		fakeHome:   filepath.Join(tmpDir, "home"),
		projectDir: filepath.Join(tmpDir, "project"),
	}
	for _, dir := range []string{env.fakeHome, env.projectDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	// 覆盖 TNT_GLOBAL_DIR，避免真实 ~/.tnt/settings.json 漏进测试。
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(env.fakeHome, ".tnt"))
	return env
}

func writeHookSettings(t *testing.T, projectDir, layerDir string, settings map[string]any) {
	t.Helper()
	settingsDir := filepath.Join(projectDir, layerDir)
	if err := os.MkdirAll(settingsDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatalf("marshal settings: %v", err)
	}
	if err := os.WriteFile(filepath.Join(settingsDir, "settings.json"), data, 0o644); err != nil {
		t.Fatalf("write settings: %v", err)
	}
}

func (env *isolatedHooksEnv) load(t *testing.T) corehooks.LoadedHooksConfig {
	t.Helper()
	coreconfig.TrustProject(env.projectDir)
	return corehooks.LoadHooksConfig(env.projectDir, env.fakeHome)
}

func TestLoadHooksConfig(t *testing.T) {
	t.Run("returns empty config when no settings files exist", func(t *testing.T) {
		env := setupIsolatedHooksEnv(t)
		result := env.load(t)
		if len(result.Hooks) != 0 {
			t.Fatalf("hooks = %+v, want empty", result.Hooks)
		}
		if result.Disabled {
			t.Fatal("disabled = true, want false")
		}
	})

	t.Run("loads hooks from .tnt/settings.json", func(t *testing.T) {
		env := setupIsolatedHooksEnv(t)
		writeHookSettings(t, env.projectDir, ".tnt", map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{
					map[string]any{
						"matcher": "Bash",
						"hooks":   []any{map[string]any{"type": "command", "command": "echo test"}},
					},
				},
			},
		})
		result := env.load(t)
		groups := result.Hooks["PreToolUse"]
		if len(groups) != 1 {
			t.Fatalf("PreToolUse groups = %d, want 1", len(groups))
		}
		if groups[0].Matcher != "Bash" {
			t.Errorf("matcher = %q, want Bash", groups[0].Matcher)
		}
	})

	t.Run("loads hooks from .claude/settings.json for cross-compatibility", func(t *testing.T) {
		env := setupIsolatedHooksEnv(t)
		writeHookSettings(t, env.projectDir, ".claude", map[string]any{
			"hooks": map[string]any{
				"PostToolUse": []any{
					map[string]any{
						"hooks": []any{map[string]any{"type": "command", "command": "echo claude"}},
					},
				},
			},
		})
		result := env.load(t)
		if len(result.Hooks["PostToolUse"]) != 1 {
			t.Fatalf("PostToolUse groups = %d, want 1", len(result.Hooks["PostToolUse"]))
		}
	})

	t.Run("merges hooks from multiple settings files", func(t *testing.T) {
		env := setupIsolatedHooksEnv(t)
		writeHookSettings(t, env.projectDir, ".claude", map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{
					map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "echo claude"}}},
				},
			},
		})
		writeHookSettings(t, env.projectDir, ".tnt", map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{
					map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "echo continue"}}},
				},
			},
		})
		result := env.load(t)
		if len(result.Hooks["PreToolUse"]) != 2 {
			t.Fatalf("PreToolUse groups = %d, want 2", len(result.Hooks["PreToolUse"]))
		}
	})

	t.Run("respects disableAllHooks", func(t *testing.T) {
		env := setupIsolatedHooksEnv(t)
		writeHookSettings(t, env.projectDir, ".tnt", map[string]any{
			"disableAllHooks": true,
			"hooks": map[string]any{
				"PreToolUse": []any{
					map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "echo test"}}},
				},
			},
		})
		result := env.load(t)
		if !result.Disabled {
			t.Fatal("disabled = false, want true")
		}
		// hook 仍会被加载，只是不会执行。
		if len(result.Hooks["PreToolUse"]) != 1 {
			t.Fatalf("PreToolUse groups = %d, want 1", len(result.Hooks["PreToolUse"]))
		}
	})

	t.Run("handles malformed settings files gracefully", func(t *testing.T) {
		env := setupIsolatedHooksEnv(t)
		settingsDir := filepath.Join(env.projectDir, ".tnt")
		if err := os.MkdirAll(settingsDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(settingsDir, "settings.json"), []byte("not valid json"), 0o644); err != nil {
			t.Fatalf("write settings: %v", err)
		}
		result := env.load(t)
		if len(result.Hooks) != 0 {
			t.Fatalf("hooks = %+v, want empty", result.Hooks)
		}
	})
}

// ---------------------------------------------------------------------------
// hookRunner tests
// ---------------------------------------------------------------------------

func hooksTestToolInput(workDir, toolName string) corehooks.PreToolUseInput {
	return corehooks.PreToolUseInput{
		HookInputBase: corehooks.HookInputBase{
			SessionID:      "test-session",
			TranscriptPath: "",
			Cwd:            workDir,
		},
		HookEventName: "PreToolUse",
		ToolName:      toolName,
		ToolInput:     map[string]any{"command": "ls"},
		ToolUseID:     "test-id",
	}
}

func hooksTestConfig(event string, commands ...string) corehooks.HooksConfig {
	handlers := make([]corehooks.HookHandler, 0, len(commands))
	for _, command := range commands {
		handlers = append(handlers, corehooks.HookHandler{Type: "command", Command: command})
	}
	return corehooks.HooksConfig{event: {{Hooks: handlers}}}
}

func TestRunHooksCommandExecution(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)

	t.Run("executes a simple command hook and returns stdout", func(t *testing.T) {
		result := corehooks.RunHooks(
			hooksTestConfig("PreToolUse", fixtures.echo("hello from hook")),
			hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background(),
		)
		if result.Blocked {
			t.Error("expected not blocked")
		}
		if len(result.Results) != 1 {
			t.Fatalf("results = %d, want 1", len(result.Results))
		}
		if !strings.Contains(result.Results[0].Stdout, "hello from hook") {
			t.Errorf("stdout = %q, want hello from hook", result.Results[0].Stdout)
		}
		if result.Results[0].ExitCode != 0 {
			t.Errorf("exitCode = %d, want 0", result.Results[0].ExitCode)
		}
	})

	t.Run("blocks when command exits with code 2", func(t *testing.T) {
		input := hooksTestToolInput(workDir, "Bash")
		input.ToolInput = map[string]any{"command": "rm -rf /"}
		result := corehooks.RunHooks(
			hooksTestConfig("PreToolUse", fixtures.fail("blocked reason", 2)),
			input, workDir, nil, context.Background(),
		)
		if !result.Blocked {
			t.Fatal("expected blocked")
		}
		if !strings.Contains(result.BlockReason, "blocked reason") {
			t.Errorf("blockReason = %q, want blocked reason", result.BlockReason)
		}
	})

	t.Run("does not block on non-zero exit codes other than 2", func(t *testing.T) {
		input := hooksTestToolInput(workDir, "Bash")
		input.ToolInput = map[string]any{}
		result := corehooks.RunHooks(
			hooksTestConfig("PreToolUse", fixtures.fail("", 1)),
			input, workDir, nil, context.Background(),
		)
		if result.Blocked {
			t.Error("expected not blocked")
		}
		if result.Results[0].ExitCode != 1 {
			t.Errorf("exitCode = %d, want 1", result.Results[0].ExitCode)
		}
	})

	t.Run("passes JSON input on stdin", func(t *testing.T) {
		result := corehooks.RunHooks(
			hooksTestConfig("PreToolUse", fixtures.stdoutMode("echo-stdin")),
			hooksTestToolInput(workDir, "MyTool"), workDir, nil, context.Background(),
		)
		if !strings.Contains(result.Results[0].Stdout, "MyTool") {
			t.Errorf("stdout = %q, want MyTool", result.Results[0].Stdout)
		}
	})

	t.Run("parses JSON output from hook stdout", func(t *testing.T) {
		jsonOutput, _ := json.Marshal(map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":            "PreToolUse",
				"permissionDecision":       "deny",
				"permissionDecisionReason": "dangerous operation",
			},
		})
		result := corehooks.RunHooks(
			hooksTestConfig("PreToolUse", fixtures.echo(string(jsonOutput))),
			hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background(),
		)
		if !result.Blocked {
			t.Fatal("expected blocked")
		}
		if result.PermissionDecision != "deny" {
			t.Errorf("permissionDecision = %q, want deny", result.PermissionDecision)
		}
		if result.PermissionDecisionReason != "dangerous operation" {
			t.Errorf("permissionDecisionReason = %q", result.PermissionDecisionReason)
		}
	})

	t.Run("allows via PreToolUse hookSpecificOutput", func(t *testing.T) {
		jsonOutput, _ := json.Marshal(map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":      "PreToolUse",
				"permissionDecision": "allow",
			},
		})
		result := corehooks.RunHooks(
			hooksTestConfig("PreToolUse", fixtures.echo(string(jsonOutput))),
			hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background(),
		)
		if result.Blocked {
			t.Error("expected not blocked")
		}
		if result.PermissionDecision != "allow" {
			t.Errorf("permissionDecision = %q, want allow", result.PermissionDecision)
		}
	})

	t.Run("blocks when JSON output has decision block", func(t *testing.T) {
		jsonOutput, _ := json.Marshal(map[string]any{
			"decision": "block",
			"reason":   "Blocked by policy",
		})
		input := corehooks.UserPromptSubmitInput{
			HookInputBase: corehooks.HookInputBase{
				SessionID:      "test-session",
				TranscriptPath: "",
				Cwd:            workDir,
			},
			HookEventName: "UserPromptSubmit",
			Prompt:        "delete everything",
		}
		result := corehooks.RunHooks(
			hooksTestConfig("UserPromptSubmit", fixtures.echo(string(jsonOutput))),
			input, workDir, nil, context.Background(),
		)
		if !result.Blocked {
			t.Fatal("expected blocked")
		}
		if result.BlockReason != "Blocked by policy" {
			t.Errorf("blockReason = %q, want Blocked by policy", result.BlockReason)
		}
	})
}

func TestRunHooksMatcherFiltering(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)

	t.Run("only runs hooks that match the tool name", func(t *testing.T) {
		config := corehooks.HooksConfig{
			"PreToolUse": {
				{Matcher: "^Bash$", Hooks: []corehooks.HookHandler{{Type: "command", Command: fixtures.echo("matched")}}},
				{Matcher: "^Read$", Hooks: []corehooks.HookHandler{{Type: "command", Command: fixtures.echo("not-matched")}}},
			},
		}
		result := corehooks.RunHooks(config, hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background())
		if len(result.Results) != 1 {
			t.Fatalf("results = %d, want 1", len(result.Results))
		}
		if !strings.Contains(result.Results[0].Stdout, "matched") {
			t.Errorf("stdout = %q, want matched", result.Results[0].Stdout)
		}
	})

	t.Run("runs all hooks for events without matchers", func(t *testing.T) {
		config := corehooks.HooksConfig{
			"Stop": {
				{Matcher: "ignored_for_stop", Hooks: []corehooks.HookHandler{{Type: "command", Command: fixtures.echo("stop1")}}},
				{Hooks: []corehooks.HookHandler{{Type: "command", Command: fixtures.echo("stop2")}}},
			},
		}
		input := corehooks.StopInput{
			HookInputBase: corehooks.HookInputBase{
				SessionID:      "test-session",
				TranscriptPath: "",
				Cwd:            workDir,
			},
			HookEventName:  "Stop",
			StopHookActive: true,
		}
		result := corehooks.RunHooks(config, input, workDir, nil, context.Background())
		if len(result.Results) != 2 {
			t.Fatalf("results = %d, want 2", len(result.Results))
		}
	})
}

func TestRunHooksDeduplication(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)

	t.Run("deduplicates identical command hooks", func(t *testing.T) {
		command := fixtures.echo("dedup")
		config := corehooks.HooksConfig{
			"PreToolUse": {
				{Hooks: []corehooks.HookHandler{{Type: "command", Command: command}}},
				{Hooks: []corehooks.HookHandler{{Type: "command", Command: command}}},
			},
		}
		result := corehooks.RunHooks(config, hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background())
		if len(result.Results) != 1 {
			t.Fatalf("results = %d, want 1", len(result.Results))
		}
	})

	t.Run("does not deduplicate different commands", func(t *testing.T) {
		config := corehooks.HooksConfig{
			"PreToolUse": {
				{Hooks: []corehooks.HookHandler{
					{Type: "command", Command: fixtures.echo("first")},
					{Type: "command", Command: fixtures.echo("second")},
				}},
			},
		}
		result := corehooks.RunHooks(config, hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background())
		if len(result.Results) != 2 {
			t.Fatalf("results = %d, want 2", len(result.Results))
		}
	})
}

func TestRunHooksAdditionalContext(t *testing.T) {
	workDir := t.TempDir()
	fixtures := newHookFixture(t)

	t.Run("collects stdout as additionalContext for UserPromptSubmit on exit 0", func(t *testing.T) {
		input := corehooks.UserPromptSubmitInput{
			HookInputBase: corehooks.HookInputBase{
				SessionID:      "test-session",
				TranscriptPath: "",
				Cwd:            workDir,
			},
			HookEventName: "UserPromptSubmit",
			Prompt:        "hello",
		}
		result := corehooks.RunHooks(
			hooksTestConfig("UserPromptSubmit", fixtures.echo("extra context")),
			input, workDir, nil, context.Background(),
		)
		if result.Blocked {
			t.Error("expected not blocked")
		}
		if !strings.Contains(result.AdditionalContext, "extra context") {
			t.Errorf("additionalContext = %q", result.AdditionalContext)
		}
	})

	t.Run("collects stdout as additionalContext for SessionStart on exit 0", func(t *testing.T) {
		input := corehooks.SessionStartInput{
			HookInputBase: corehooks.HookInputBase{
				SessionID:      "test-session",
				TranscriptPath: "",
				Cwd:            workDir,
			},
			HookEventName: "SessionStart",
			Source:        corehooks.SessionStartSourceStartup,
		}
		result := corehooks.RunHooks(
			hooksTestConfig("SessionStart", fixtures.echo("session info")),
			input, workDir, nil, context.Background(),
		)
		if !strings.Contains(result.AdditionalContext, "session info") {
			t.Errorf("additionalContext = %q", result.AdditionalContext)
		}
	})

	t.Run("collects additionalContext from hookSpecificOutput", func(t *testing.T) {
		jsonOutput, _ := json.Marshal(map[string]any{
			"hookSpecificOutput": map[string]any{
				"hookEventName":     "PostToolUse",
				"additionalContext": "Tool completed successfully with changes",
			},
		})
		input := corehooks.PostToolUseInput{
			HookInputBase: corehooks.HookInputBase{
				SessionID:      "test-session",
				TranscriptPath: "",
				Cwd:            workDir,
			},
			HookEventName: "PostToolUse",
			ToolName:      "Bash",
			ToolInput:     map[string]any{},
			ToolResponse:  "ok",
			ToolUseID:     "test-id",
		}
		result := corehooks.RunHooks(
			hooksTestConfig("PostToolUse", fixtures.echo(string(jsonOutput))),
			input, workDir, nil, context.Background(),
		)
		if !strings.Contains(result.AdditionalContext, "Tool completed successfully with changes") {
			t.Errorf("additionalContext = %q", result.AdditionalContext)
		}
	})
}

func TestRunHooksAsyncHooks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("async fixture uses helper binary modes verified on unix")
	}
	workDir := t.TempDir()
	fixtures := newHookFixture(t)
	config := corehooks.HooksConfig{
		"PreToolUse": {{
			Hooks: []corehooks.HookHandler{
				{Type: "command", Command: fixtures.stdoutMode("sleep"), Async: true},
				{Type: "command", Command: fixtures.echo("sync-hook")},
			},
		}},
	}

	start := time.Now()
	result := corehooks.RunHooks(config, hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background())
	elapsed := time.Since(start)

	if elapsed >= 5*time.Second {
		t.Fatalf("elapsed = %v, want < 5s", elapsed)
	}
	if len(result.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(result.Results))
	}
	if !strings.Contains(result.Results[0].Stdout, "sync-hook") {
		t.Errorf("stdout = %q, want sync-hook", result.Results[0].Stdout)
	}
}

func TestRunHooksPromptHandlerWithoutModel(t *testing.T) {
	workDir := t.TempDir()
	corehooks.SetHookLLMPort(nil)
	config := corehooks.HooksConfig{
		"PreToolUse": {{
			Hooks: []corehooks.HookHandler{{Type: "prompt", Prompt: "Is this safe?"}},
		}},
	}
	result := corehooks.RunHooks(config, hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background())
	if result.Blocked {
		t.Error("expected not blocked")
	}
	if len(result.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(result.Results))
	}
	if result.Results[0].ExitCode != 1 {
		t.Errorf("exitCode = %d, want 1", result.Results[0].ExitCode)
	}
	if !strings.Contains(result.Results[0].Stderr, "No model available") {
		t.Errorf("stderr = %q, want No model available", result.Results[0].Stderr)
	}
}

func TestRunHooksNoMatchingHooks(t *testing.T) {
	workDir := t.TempDir()

	t.Run("returns empty result when no hooks configured for event", func(t *testing.T) {
		result := corehooks.RunHooks(corehooks.HooksConfig{}, hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background())
		if result.Blocked {
			t.Error("expected not blocked")
		}
		if len(result.Results) != 0 {
			t.Fatalf("results = %d, want 0", len(result.Results))
		}
	})

	t.Run("returns empty result when matcher does not match", func(t *testing.T) {
		fixtures := newHookFixture(t)
		config := corehooks.HooksConfig{
			"PreToolUse": {{
				Matcher: "^NonExistentTool$",
				Hooks:   []corehooks.HookHandler{{Type: "command", Command: fixtures.echo("should-not-run")}},
			}},
		}
		result := corehooks.RunHooks(config, hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background())
		if result.Blocked {
			t.Error("expected not blocked")
		}
		if len(result.Results) != 0 {
			t.Fatalf("results = %d, want 0", len(result.Results))
		}
	})
}

func TestRunHooksEnvironmentVariables(t *testing.T) {
	fixtures := newHookFixture(t)
	testCwd := t.TempDir()
	config := hooksTestConfig("PreToolUse", fixtures.stdoutMode("project-env"))
	result := corehooks.RunHooks(config, hooksTestToolInput(testCwd, "Bash"), testCwd, nil, context.Background())
	if len(result.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(result.Results))
	}
	if !strings.Contains(result.Results[0].Stdout, testCwd) {
		t.Errorf("stdout = %q, want cwd", result.Results[0].Stdout)
	}
	if result.Results[0].Stdout != testCwd+"|"+testCwd {
		t.Errorf("stdout = %q, want %q", result.Results[0].Stdout, testCwd+"|"+testCwd)
	}
}

func TestRunHooksCommandNotFound(t *testing.T) {
	workDir := t.TempDir()
	config := corehooks.HooksConfig{
		"PreToolUse": {{
			Hooks: []corehooks.HookHandler{{Type: "command", Command: "this_command_does_not_exist_12345"}},
		}},
	}
	result := corehooks.RunHooks(config, hooksTestToolInput(workDir, "Bash"), workDir, nil, context.Background())
	if result.Blocked {
		t.Error("expected not blocked")
	}
	if len(result.Results) != 1 {
		t.Fatalf("results = %d, want 1", len(result.Results))
	}
	if result.Results[0].ExitCode == 0 {
		t.Error("exitCode = 0, want non-zero")
	}
}
