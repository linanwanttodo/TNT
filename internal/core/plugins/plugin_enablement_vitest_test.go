// 测试插件启用判定：默认全开/默认关闭、显式列表、对象映射、用户全局隔离。
//
// 来源：core/plugins/pluginEnablement.vitest.ts
package plugins

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/settings"
)

func enablementBare(names ...string) []InstalledPluginEntry {
	out := make([]InstalledPluginEntry, len(names))
	for i, name := range names {
		out[i] = InstalledPluginEntry{Name: name}
	}
	return out
}

func enablementDefault(name string, enabled bool) InstalledPluginEntry {
	value := enabled
	return InstalledPluginEntry{Name: name, DefaultEnabled: &value}
}

func writeEnablementUserSettings(t *testing.T, home string, value any) {
	t.Helper()
	file := settings.GetUserSettingsPath(home)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatalf("write: %v", err)
	}
}

func pluginEnablementTestEnv(t *testing.T) (home, project string) {
	t.Helper()
	home = t.TempDir()
	project = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("TNT_GLOBAL_DIR", filepath.Join(home, ".tnt"))
	return home, project
}

func TestPluginEnablement(t *testing.T) {
	assertEnablement := func(t *testing.T, got PluginEnablement, enabled, disabled, unknown []string) {
		t.Helper()
		want := PluginEnablement{Enabled: enabled, Disabled: disabled, Unknown: unknown}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("enablement = %#v, want %#v", got, want)
		}
	}

	t.Run("enables everything installed when no list is written", func(t *testing.T) {
		assertEnablement(t, ResolvePluginEnablement(enablementBare("a", "b"), nil),
			[]string{"a", "b"}, []string{}, []string{})
	})

	t.Run("leaves a plugin idle by default when its manifest disables it", func(t *testing.T) {
		installed := []InstalledPluginEntry{
			enablementDefault("on", true),
			enablementDefault("off", false),
			{Name: "unset"},
		}
		assertEnablement(t, ResolvePluginEnablement(installed, nil),
			[]string{"on", "unset"}, []string{"off"}, []string{})
	})

	t.Run("lets an explicit list entry enable a plugin disabled by default", func(t *testing.T) {
		installed := []InstalledPluginEntry{
			enablementDefault("off", false),
			enablementDefault("also-off", false),
		}
		assertEnablement(t, ResolvePluginEnablement(installed, []string{"off"}),
			[]string{"off"}, []string{"also-off"}, []string{})
	})

	t.Run("matches a scoped entry against a plugin disabled by default", func(t *testing.T) {
		installed := []InstalledPluginEntry{enablementDefault("alpha", false)}
		assertEnablement(t, ResolvePluginEnablement(installed, []string{"alpha@market"}),
			[]string{"alpha"}, []string{}, []string{})
	})

	t.Run("enables only what the list names, and calls the rest installed-but-idle", func(t *testing.T) {
		// Discovery order, so the loaded set does not depend on how the list was written.
		assertEnablement(t, ResolvePluginEnablement(enablementBare("a", "b", "c"), []string{"c", "a"}),
			[]string{"a", "c"}, []string{"b"}, []string{})
	})

	t.Run("names a list entry that is not installed, instead of ignoring it", func(t *testing.T) {
		assertEnablement(t, ResolvePluginEnablement(enablementBare("a"), []string{"a", "typo"}),
			[]string{"a"}, []string{}, []string{"typo"})
	})

	t.Run("loads nothing when the list is empty, which is a decision of its own", func(t *testing.T) {
		assertEnablement(t, ResolvePluginEnablement(enablementBare("a"), []string{}),
			[]string{}, []string{"a"}, []string{})
	})

	t.Run("reads the list from the user settings", func(t *testing.T) {
		home, project := pluginEnablementTestEnv(t)
		writeEnablementUserSettings(t, home, map[string]any{EnabledPluginsKey: []string{"late", " other "}})
		got := ConfiguredEnabledPlugins(project, home)
		if !reflect.DeepEqual(got, []string{"late", "other"}) {
			t.Fatalf("configured = %#v", got)
		}
	})

	t.Run("reads a Claude Code object map, enabling only the true entries", func(t *testing.T) {
		home, project := pluginEnablementTestEnv(t)
		writeEnablementUserSettings(t, home, map[string]any{
			EnabledPluginsKey: map[string]any{
				"alpha@market": true,
				"beta@market":  false,
			},
		})
		got := ConfiguredEnabledPlugins(project, home)
		if !reflect.DeepEqual(got, []string{"alpha@market"}) {
			t.Fatalf("configured = %#v", got)
		}
	})

	t.Run("matches a scoped settings key against the bare installed name", func(t *testing.T) {
		assertEnablement(t, ResolvePluginEnablement(enablementBare("alpha", "beta"), []string{"alpha@market"}),
			[]string{"alpha"}, []string{"beta"}, []string{})
	})

	t.Run("ignores project settings; enablement is user-global", func(t *testing.T) {
		home, project := pluginEnablementTestEnv(t)
		projectSettings := filepath.Join(project, ".tnt", "settings.json")
		if err := os.MkdirAll(filepath.Dir(projectSettings), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(projectSettings, []byte(`{"enabledPlugins":["evil"]}`), 0o644); err != nil {
			t.Fatalf("write: %v", err)
		}
		if got := ConfiguredEnabledPlugins(project, home); got != nil {
			t.Fatalf("expected nil, got %#v", got)
		}
		writeEnablementUserSettings(t, home, map[string]any{EnabledPluginsKey: []string{"alpha"}})
		if got := ConfiguredEnabledPlugins(project, home); !reflect.DeepEqual(got, []string{"alpha"}) {
			t.Fatalf("configured = %#v", got)
		}
	})

	t.Run("treats a missing or malformed value as no list at all", func(t *testing.T) {
		home, project := pluginEnablementTestEnv(t)
		writeEnablementUserSettings(t, home, map[string]any{"somethingElse": true})
		if got := ConfiguredEnabledPlugins(project, home); got != nil {
			t.Fatalf("expected nil, got %#v", got)
		}
		writeEnablementUserSettings(t, home, map[string]any{EnabledPluginsKey: "not-a-list"})
		if got := ConfiguredEnabledPlugins(project, home); got != nil {
			t.Fatalf("expected nil, got %#v", got)
		}
		writeEnablementUserSettings(t, home, map[string]any{EnabledPluginsKey: []string{}})
		got := ConfiguredEnabledPlugins(project, home)
		if got == nil || len(got) != 0 {
			t.Fatalf("expected empty non-nil list, got %#v", got)
		}
	})
}
