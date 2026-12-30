// 斜杠命令文案跟随当前 locale：切到 zh-CN 后各处理器重新解析文案。
//
// 来源：extensions/cli/src/ui/commands/handlers/localeCoverage.test.ts
package handlers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/plugins"
)

func setupLocaleCoverage(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	pluginsDir := filepath.Join(base, "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", base)
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(base, "global"))
	t.Setenv("TNT_PLUGINS_DIR", pluginsDir)
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleZhCN)
	plugins.InvalidatePluginCache()
	t.Cleanup(func() {
		i18n.SetLocale(previous)
		plugins.InvalidatePluginCache()
	})
	return pluginsDir
}

func TestSlashCommandCopyFollowsActiveLocale(t *testing.T) {
	t.Run("translates the plugin listing and its hints", func(t *testing.T) {
		setupLocaleCoverage(t)
		result := HandlePlugins([]string{"--text"})
		if !strings.Contains(result.Output, "未安装任何插件") || !strings.Contains(result.Output, "/plugins marketplace add") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("translates the marketplace listing", func(t *testing.T) {
		setupLocaleCoverage(t)
		result := HandlePlugins([]string{"marketplace", "list"})
		if result.Output != "尚未注册插件市场。" {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("translates the installed-plugin footer", func(t *testing.T) {
		pluginsDir := setupLocaleCoverage(t)
		pluginRoot := filepath.Join(pluginsDir, "cache", "local-market", "demo", "1.0.0")
		if err := os.MkdirAll(filepath.Join(pluginRoot, ".claude-plugin"), 0o755); err != nil {
			t.Fatal(err)
		}
		manifest, _ := json.Marshal(map[string]any{"name": "demo"})
		if err := os.WriteFile(filepath.Join(pluginRoot, ".claude-plugin", "plugin.json"), manifest, 0o644); err != nil {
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
		result := HandlePlugins([]string{"--text"})
		if !strings.Contains(result.Output, "demo") || !strings.Contains(result.Output, "已注册 1 个插件市场") {
			t.Fatalf("unexpected output: %q", result.Output)
		}
	})

	t.Run("translates the session title prompt", func(t *testing.T) {
		setupLocaleCoverage(t)
		if !strings.Contains(HandleTitle(nil).Output, "请提供标题") {
			t.Fatal("expected translated title prompt")
		}
	})

	t.Run("translates the goal prompt", func(t *testing.T) {
		setupLocaleCoverage(t)
		if !strings.Contains(HandleGoal(nil).Output, "未设置目标") {
			t.Fatal("expected translated goal prompt")
		}
	})

	t.Run("translates the empty skills hint", func(t *testing.T) {
		setupLocaleCoverage(t)
		if !strings.Contains(HandleSkills(nil).Output, "没有找到技能") {
			t.Fatal("expected translated skills hint")
		}
	})

	t.Run("translates the help screen", func(t *testing.T) {
		setupLocaleCoverage(t)
		result := HandleHelp()
		if !strings.Contains(result.Output, "键盘快捷键") || !strings.Contains(result.Output, "切换权限模式") {
			t.Fatalf("unexpected help output: %q", result.Output)
		}
	})

	t.Run("translates the todo listing", func(t *testing.T) {
		setupLocaleCoverage(t)
		if !strings.Contains(HandleTodos().Output, "暂无待办事项") {
			t.Fatal("expected translated todo listing")
		}
	})

	t.Run("translates the clear and exit messages", func(t *testing.T) {
		setupLocaleCoverage(t)
		handlersMap := CreateCommandHandlers()
		clear := handlersMap["clear"](nil, nil)
		if !strings.Contains(clear.Output, "聊天记录已清空") {
			t.Fatalf("unexpected clear output: %q", clear.Output)
		}
		exit := handlersMap["exit"](nil, nil)
		if !strings.Contains(exit.Output, "再见") {
			t.Fatalf("unexpected exit output: %q", exit.Output)
		}
	})
}
