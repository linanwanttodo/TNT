// 插件贡献的 hooks 测试：hooks/hooks.json、manifest 引用的 hooks 文件、
// 插件级总开关、真实运行 hook 的阻止/容错，以及 CLAUDE_PLUGIN_ROOT 替换。
//
// 来源：extensions/cli/src/plugins/pluginHooks.test.ts
package plugins

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/hooks"
	coreplugins "github.com/linanwanttodo/TNT/internal/core/plugins"
)

// hookTestFixtures 对应 TS 测试的 HookFixtures：用测试二进制自身当解释器，
// 这样 Windows 的 cmd.exe 与 Unix 的 /bin/sh 都能直接运行，不依赖 node。
type hookTestFixtures struct {
	counter int
	root    string
	exe     string
}

func newHookTestFixtures(t *testing.T, dir string) *hookTestFixtures {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("resolve test executable: %v", err)
	}
	root := filepath.Join(dir, "tnt-hook-fixtures")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("create fixture root: %v", err)
	}
	return &hookTestFixtures{root: root, exe: exe}
}

func (f *hookTestFixtures) payload(t *testing.T, text string) string {
	t.Helper()
	file := filepath.Join(f.root, fmt.Sprintf("payload-%d.txt", f.counter))
	f.counter++
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatalf("write payload: %v", err)
	}
	return file
}

// echo 返回一个在 stdout 原样打印 text 的 hook 命令。
func (f *hookTestFixtures) echo(t *testing.T, text string) string {
	t.Helper()
	return quotedParts(f.exe, "-test.run=^TestHookHelperProcess$", "print", f.payload(t, text))
}

// fail 返回一个向 stderr 写 text 并以 code 退出的 hook 命令。
func (f *hookTestFixtures) fail(text string, code int) string {
	return quotedParts(f.exe, "-test.run=^TestHookHelperProcess$", "fail", text, strconv.Itoa(code))
}

func quotedParts(parts ...string) string {
	quoted := make([]string, len(parts))
	for i, part := range parts {
		quoted[i] = `"` + part + `"`
	}
	return strings.Join(quoted, " ")
}

// TestHookHelperProcess 是 hook 命令的子进程入口；正常测试运行时什么都不做。
func TestHookHelperProcess(t *testing.T) {
	if len(os.Args) < 4 {
		return
	}
	switch os.Args[2] {
	case "print":
		content, err := os.ReadFile(os.Args[3])
		if err != nil {
			fmt.Fprint(os.Stderr, err.Error())
			os.Exit(1)
		}
		_, _ = os.Stdout.Write(content)
		os.Exit(0)
	case "fail":
		fmt.Fprint(os.Stderr, os.Args[3])
		code := 1
		if len(os.Args) > 4 {
			if parsed, err := strconv.Atoi(os.Args[4]); err == nil {
				code = parsed
			}
		}
		os.Exit(code)
	case "run":
		// 脚本文件第一行是 stderr 文案，第二行是退出码；用来测试路径替换。
		content, err := os.ReadFile(os.Args[3])
		if err != nil {
			fmt.Fprint(os.Stderr, err.Error())
			os.Exit(1)
		}
		lines := strings.SplitN(strings.TrimRight(string(content), "\r\n"), "\n", 2)
		fmt.Fprint(os.Stderr, strings.TrimRight(lines[0], "\r"))
		if len(lines) > 1 {
			if code, err := strconv.Atoi(strings.TrimSpace(lines[1])); err == nil {
				os.Exit(code)
			}
		}
		os.Exit(1)
	}
}

type pluginFixtureFiles struct {
	Manifest       any
	HooksJSON      any
	ExtraHooksFile string
}

func writePlugin(t *testing.T, pluginsDir, marketplace, name string, files pluginFixtureFiles, fixtures *hookTestFixtures) {
	t.Helper()
	root := filepath.Join(pluginsDir, "cache", marketplace, name, "1.0.0")
	if err := os.MkdirAll(filepath.Join(root, ".claude-plugin"), 0o755); err != nil {
		t.Fatalf("mkdir plugin: %v", err)
	}
	manifestJSON, err := json.Marshal(files.Manifest)
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude-plugin", "plugin.json"), manifestJSON, 0o644); err != nil {
		t.Fatalf("write manifest: %v", err)
	}
	if files.HooksJSON != nil {
		if err := os.MkdirAll(filepath.Join(root, "hooks"), 0o755); err != nil {
			t.Fatalf("mkdir hooks: %v", err)
		}
		hooksJSON, err := json.Marshal(files.HooksJSON)
		if err != nil {
			t.Fatalf("marshal hooks: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, "hooks", "hooks.json"), hooksJSON, 0o644); err != nil {
			t.Fatalf("write hooks.json: %v", err)
		}
	}
	if files.ExtraHooksFile != "" {
		extra, err := json.Marshal(map[string]any{
			"hooks": map[string]any{
				"PreToolUse": []any{
					map[string]any{
						"matcher": "*",
						"hooks": []any{
							map[string]any{
								"type":    "command",
								"command": fixtures.echo(t, `{"from":"tnt-manifest-file"}`),
							},
						},
					},
				},
			},
		})
		if err != nil {
			t.Fatalf("marshal extra hooks: %v", err)
		}
		if err := os.WriteFile(filepath.Join(root, files.ExtraHooksFile), extra, 0o644); err != nil {
			t.Fatalf("write extra hooks: %v", err)
		}
	}
}

func toolCallInput(pluginsDir string) hooks.PreToolUseInput {
	return hooks.PreToolUseInput{
		HookInputBase: hooks.HookInputBase{
			SessionID:      "sess-1",
			TranscriptPath: filepath.Join(pluginsDir, "transcript.jsonl"),
			Cwd:            pluginsDir,
		},
		HookEventName: "PreToolUse",
		ToolName:      "Bash",
		ToolInput:     map[string]any{"command": "ls"},
		ToolUseID:     "tool-1",
	}
}

// ownGroups 只取本测试种下的组，避免机器上已有其它插件干扰。
func ownGroups(config hooks.HooksConfig) []hooks.HookMatcherGroup {
	groups := make([]hooks.HookMatcherGroup, 0)
	for _, group := range config["PreToolUse"] {
		for _, handler := range group.Hooks {
			if handler.Type == "command" && strings.Contains(handler.Command, "tnt-") {
				groups = append(groups, group)
				break
			}
		}
	}
	return groups
}

// 每个用例独立的插件目录；同时屏蔽机器上真实存在的 Claude Code 插件树。
func hookTestPluginsDir(t *testing.T) string {
	t.Helper()
	pluginsDir := t.TempDir()
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	// 隔离全局设置：真实 ~/.tnt/settings.json 的 enabledPlugins 会过滤掉测试插件。
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(pluginsDir, "tnt-global"))
	t.Setenv("TNT_CLAUDE_PLUGINS_DIR", filepath.Join(pluginsDir, "no-claude-plugins"))
	return pluginsDir
}

func TestPluginHooks(t *testing.T) {
	t.Run("surfaces a hook declared in hooks/hooks.json", func(t *testing.T) {
		pluginsDir := hookTestPluginsDir(t)
		fixtures := newHookTestFixtures(t, pluginsDir)
		writePlugin(t, pluginsDir, "acme", "voice", pluginFixtureFiles{
			Manifest: map[string]any{"name": "voice"},
			HooksJSON: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []any{
						map[string]any{
							"matcher": "*",
							"hooks": []any{
								map[string]any{"type": "command", "command": "tnt-echo a"},
							},
						},
					},
				},
			},
		}, fixtures)

		result := coreplugins.LoadAllPlugins()

		if got := len(ownGroups(result.Hooks.Config)); got != 1 {
			t.Fatalf("own groups = %d, want 1", got)
		}
		if result.Hooks.Disabled {
			t.Fatalf("hooks.disabled = true, want false")
		}
	})

	t.Run("merges a hooks file referenced from the manifest", func(t *testing.T) {
		pluginsDir := hookTestPluginsDir(t)
		fixtures := newHookTestFixtures(t, pluginsDir)
		writePlugin(t, pluginsDir, "acme", "voice", pluginFixtureFiles{
			Manifest:       map[string]any{"name": "voice", "hooks": "extra-hooks.json"},
			ExtraHooksFile: "extra-hooks.json",
		}, fixtures)

		result := coreplugins.LoadAllPlugins()

		if got := len(ownGroups(result.Hooks.Config)); got != 1 {
			t.Fatalf("own groups = %d, want 1", got)
		}
	})

	t.Run("reports the plugin-wide kill switch", func(t *testing.T) {
		pluginsDir := hookTestPluginsDir(t)
		writePlugin(t, pluginsDir, "acme", "voice", pluginFixtureFiles{
			Manifest: map[string]any{"name": "voice"},
			HooksJSON: map[string]any{
				"hooks":           map[string]any{},
				"disableAllHooks": true,
			},
		}, nil)

		result := coreplugins.LoadAllPlugins()

		if !result.Hooks.Disabled {
			t.Fatalf("hooks.disabled = false, want true")
		}
	})

	t.Run("runs a plugin hook and lets it block the tool call", func(t *testing.T) {
		pluginsDir := hookTestPluginsDir(t)
		fixtures := newHookTestFixtures(t, pluginsDir)
		writePlugin(t, pluginsDir, "acme", "voice", pluginFixtureFiles{
			Manifest: map[string]any{"name": "voice"},
			HooksJSON: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []any{
						map[string]any{
							"matcher": "*",
							"hooks": []any{
								map[string]any{"type": "command", "command": fixtures.fail("tnt-blocked by plugin", 2)},
							},
						},
					},
				},
			},
		}, fixtures)

		result := coreplugins.LoadAllPlugins()
		outcome := hooks.RunHooks(result.Hooks.Config, toolCallInput(pluginsDir), pluginsDir, nil, context.Background())

		if !outcome.Blocked {
			t.Fatalf("blocked = false, want true; results=%+v", outcome.Results)
		}
		found := false
		for _, entry := range outcome.Results {
			if entry.BlockReason == "tnt-blocked by plugin" {
				found = true
			}
		}
		if !found {
			t.Fatalf("no result with blockReason \"tnt-blocked by plugin\": %+v", outcome.Results)
		}
	})

	t.Run("keeps going when a plugin hook script fails", func(t *testing.T) {
		pluginsDir := hookTestPluginsDir(t)
		fixtures := newHookTestFixtures(t, pluginsDir)
		writePlugin(t, pluginsDir, "acme", "voice", pluginFixtureFiles{
			Manifest: map[string]any{"name": "voice"},
			HooksJSON: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []any{
						map[string]any{
							"matcher": "*",
							"hooks": []any{
								map[string]any{"type": "command", "command": fixtures.fail("tnt-crash", 1)},
								map[string]any{"type": "command", "command": "tnt-not-a-real-binary"},
							},
						},
					},
				},
			},
		}, fixtures)

		result := coreplugins.LoadAllPlugins()
		outcome := hooks.RunHooks(result.Hooks.Config, toolCallInput(pluginsDir), pluginsDir, nil, context.Background())

		if outcome.Blocked {
			t.Fatalf("blocked = true, want false")
		}
		failures := 0
		for _, entry := range outcome.Results {
			if strings.Contains(entry.Stderr, "tnt-") || entry.ExitCode != 0 {
				failures++
			}
		}
		if failures < 1 {
			t.Fatalf("failures = %d, want >= 1", failures)
		}
		for _, entry := range outcome.Results {
			if entry.Blocked {
				t.Fatalf("expected every result blocked=false: %+v", outcome.Results)
			}
		}
	})

	t.Run("resolves CLAUDE_PLUGIN_ROOT in a plugin hook command", func(t *testing.T) {
		pluginsDir := hookTestPluginsDir(t)
		fixtures := newHookTestFixtures(t, pluginsDir)
		exe, err := os.Executable()
		if err != nil {
			t.Fatalf("resolve test executable: %v", err)
		}
		writePlugin(t, pluginsDir, "acme", "voice", pluginFixtureFiles{
			Manifest: map[string]any{"name": "voice"},
			HooksJSON: map[string]any{
				"hooks": map[string]any{
					"PreToolUse": []any{
						map[string]any{
							"matcher": "*",
							"hooks": []any{
								map[string]any{
									"type": "command",
									// 测试二进制作解释器；要点是加载器展开第二个 token 的变量，
									// 而 manifest 里保持未展开的原样。
									"command": quotedParts(exe, "-test.run=^TestHookHelperProcess$", "run", "${CLAUDE_PLUGIN_ROOT}/scripts/hook.mjs"),
								},
							},
						},
					},
				},
			},
		}, fixtures)

		script := filepath.Join(pluginsDir, "cache", "acme", "voice", "1.0.0", "scripts", "hook.mjs")
		if err := os.MkdirAll(filepath.Dir(script), 0o755); err != nil {
			t.Fatalf("mkdir scripts: %v", err)
		}
		if err := os.WriteFile(script, []byte("tnt-rooted hook\n2\n"), 0o644); err != nil {
			t.Fatalf("write script: %v", err)
		}

		result := coreplugins.LoadAllPlugins()
		outcome := hooks.RunHooks(result.Hooks.Config, toolCallInput(pluginsDir), pluginsDir, nil, context.Background())

		// 不做变量替换时，shell 会把未设置变量展开成空路径，hook 永远不会阻止。
		if !outcome.Blocked {
			t.Fatalf("blocked = false, want true; results=%+v", outcome.Results)
		}
		found := false
		for _, entry := range outcome.Results {
			if entry.BlockReason == "tnt-rooted hook" {
				found = true
			}
		}
		if !found {
			t.Fatalf("no result with blockReason \"tnt-rooted hook\": %+v", outcome.Results)
		}
	})

	t.Run("ignores a hooks file that is not valid JSON", func(t *testing.T) {
		pluginsDir := hookTestPluginsDir(t)
		writePlugin(t, pluginsDir, "acme", "voice", pluginFixtureFiles{
			Manifest: map[string]any{"name": "voice"},
		}, nil)
		hooksPath := filepath.Join(pluginsDir, "cache", "acme", "voice", "1.0.0", "hooks")
		if err := os.MkdirAll(hooksPath, 0o755); err != nil {
			t.Fatalf("mkdir hooks: %v", err)
		}
		if err := os.WriteFile(filepath.Join(hooksPath, "hooks.json"), []byte("{ not json"), 0o644); err != nil {
			t.Fatalf("write invalid hooks.json: %v", err)
		}

		result := coreplugins.LoadAllPlugins()

		if got := len(ownGroups(result.Hooks.Config)); got != 0 {
			t.Fatalf("own groups = %d, want 0", got)
		}
	})
}
