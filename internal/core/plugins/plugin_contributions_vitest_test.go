// 测试宿主插件贡献桥接：注册/读取/失败容错、插件命令转斜杠命令与 frontmatter 剥离。
//
// 来源：core/plugins/pluginContributions.vitest.ts
package plugins

import "testing"

func TestPluginContributionsBridge(t *testing.T) {
	t.Cleanup(func() { SetPluginContributionsProvider(nil) })

	t.Run("returns what the host registered", func(t *testing.T) {
		SetPluginContributionsProvider(func() *PluginContributions {
			return &PluginContributions{
				Commands:   []PluginCommandContribution{},
				Skills:     []PluginSkillContribution{},
				MCPServers: map[string]any{"demo": map[string]any{"command": "demo"}},
			}
		})
		contributions := GetPluginContributions()
		if contributions == nil {
			t.Fatalf("expected contributions")
		}
		if _, ok := contributions.MCPServers["demo"]; !ok {
			t.Fatalf("expected demo server, got %#v", contributions.MCPServers)
		}
	})

	t.Run("survives a failing host provider", func(t *testing.T) {
		SetPluginContributionsProvider(func() *PluginContributions {
			panic("broken plugin tree")
		})
		if contributions := GetPluginContributions(); contributions != nil {
			t.Fatalf("expected nil, got %#v", contributions)
		}
	})

	t.Run("turns a plugin command into a non-legacy slash command", func(t *testing.T) {
		command := PluginCommandToSlashCommand(PluginCommandContribution{
			Name:        "feature-dev:feature-dev",
			Description: "Feature workflow",
			Content:     "---\ndescription: x\n---\n\nRun $ARGUMENTS",
		})
		if command.Source != "plugin-command" {
			t.Fatalf("source = %q", command.Source)
		}
		if command.Prompt != "Run $ARGUMENTS" {
			t.Fatalf("prompt = %q", command.Prompt)
		}
	})

	t.Run("strips frontmatter but keeps the body", func(t *testing.T) {
		if got := StripFrontmatter("---\na: b\n---\nBody"); got != "Body" {
			t.Fatalf("strip = %q", got)
		}
		if got := StripFrontmatter("Body"); got != "Body" {
			t.Fatalf("strip = %q", got)
		}
	})
}
