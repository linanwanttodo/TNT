// 测试插件贡献名称扫描与 token 估算（真实文件、字符数 / 4）。
//
// 来源：core/plugins/pluginComponents.vitest.ts
package plugins

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func pluginComponentsTestPlugin(root string, manifest PluginManifest) LoadedPlugin {
	manifest.Name = "hello"
	return LoadedPlugin{
		ID:       "hello@alpha",
		Name:     "hello",
		Path:     root,
		Manifest: manifest,
	}
}

func writeComponentsFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func TestPluginComponents(t *testing.T) {
	t.Run("names skills, agents, commands, MCP servers and hook events", func(t *testing.T) {
		root := t.TempDir()
		writeComponentsFile(t, filepath.Join(root, "commands", "greet.md"), "# greet")
		writeComponentsFile(t, filepath.Join(root, "agents", "review.md"), "# review")
		writeComponentsFile(t, filepath.Join(root, "skills", "triage", "SKILL.md"), "---\nname: triage\n---\n")
		writeComponentsFile(t, filepath.Join(root, "hooks", "hooks.json"), `{
			"hooks": {
				"PreToolUse": [{"hooks": [{"type": "command", "command": "true"}]}],
				"Stop": []
			}
		}`)

		plugin := pluginComponentsTestPlugin(root, PluginManifest{
			McpServers: map[string]any{"calc": map[string]any{"command": "node"}},
		})
		components := ComponentsFor(plugin)
		want := PluginComponents{
			Commands:   []string{"greet"},
			Agents:     []string{"review"},
			Skills:     []string{"triage"},
			McpServers: []string{"calc"},
			Hooks:      []string{"PreToolUse"},
		}
		if !reflect.DeepEqual(components, want) {
			t.Fatalf("components = %#v, want %#v", components, want)
		}
		if !HasComponents(components) {
			t.Fatalf("expected components")
		}
	})

	t.Run("reads inline manifest hooks and reports empty trees honestly", func(t *testing.T) {
		root := t.TempDir()
		plugin := pluginComponentsTestPlugin(root, PluginManifest{
			Hooks: map[string]any{
				"SessionStart": []any{map[string]any{"hooks": []any{map[string]any{"type": "command", "command": "true"}}}},
			},
		})
		if hooks := ComponentsFor(plugin).Hooks; !reflect.DeepEqual(hooks, []string{"SessionStart"}) {
			t.Fatalf("hooks = %#v", hooks)
		}
		if HasComponents(ComponentsFor(pluginComponentsTestPlugin(root, PluginManifest{}))) {
			t.Fatalf("expected no components")
		}
	})

	t.Run("estimates tokens from real contribution files, chars / 4", func(t *testing.T) {
		root := t.TempDir()
		body := "---\nname: triage\n---\n" + strings.Repeat("x", 400)
		writeComponentsFile(t, filepath.Join(root, "skills", "triage", "SKILL.md"), body)
		writeComponentsFile(t, filepath.Join(root, "commands", "greet.md"), strings.Repeat("y", 40))

		estimate := EstimatePluginTokens(pluginComponentsTestPlugin(root, PluginManifest{}))
		if estimate == nil {
			t.Fatalf("expected estimate")
		}
		wantChars := len(body) + 40
		if estimate.Chars != wantChars {
			t.Fatalf("chars = %d, want %d", estimate.Chars, wantChars)
		}
		if estimate.Tokens != (wantChars+3)/4 {
			t.Fatalf("tokens = %d, want %d", estimate.Tokens, (wantChars+3)/4)
		}
	})

	t.Run("returns no estimate when nothing measurable is on disk", func(t *testing.T) {
		root := t.TempDir()
		if estimate := EstimatePluginTokens(pluginComponentsTestPlugin(root, PluginManifest{})); estimate != nil {
			t.Fatalf("expected nil estimate, got %#v", estimate)
		}
	})
}
