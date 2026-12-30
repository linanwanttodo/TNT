// settings.json 读取、权限策略与上下文设置测试。
//
// 来源：extensions/cli/src/config/settings.test.ts
package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
)

func policyMaps(t *testing.T, policies []coreconfig.ToolPermissionPolicy) []map[string]any {
	t.Helper()
	out := make([]map[string]any, len(policies))
	for i, policy := range policies {
		out[i] = map[string]any(policy)
	}
	return out
}

func TestSettingsJSON(t *testing.T) {
	writeSettings := func(t *testing.T, value any) {
		t.Helper()
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(coreconfig.SettingsPath(""), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	setup := func(t *testing.T) string {
		t.Helper()
		dir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", dir)
		t.Setenv("HOME", t.TempDir())
		t.Setenv("TNT_DISABLE_SETTINGS_MIGRATION", "1")
		return dir
	}

	t.Run("reads the user settings", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{
			"permissions": map[string]any{"allow": []string{"Read"}, "ask": []string{"Write"}, "deny": []string{"Bash"}},
			"env":         map[string]any{"TNT_LOG_LEVEL": "debug"},
			"locale":      "zh-CN",
			"outputStyle": "concise",
			"defaultMode": "plan",
		})
		settings := coreconfig.LoadSettings("")
		permissions, _ := settings["permissions"].(map[string]any)
		if !reflect.DeepEqual(permissions["allow"], []any{"Read"}) ||
			!reflect.DeepEqual(permissions["ask"], []any{"Write"}) ||
			!reflect.DeepEqual(permissions["deny"], []any{"Bash"}) ||
			permissions["defaultMode"] != "plan" {
			t.Fatalf("unexpected permissions: %v", permissions)
		}
		if settings["locale"] != "zh-CN" || settings["language"] != "zh-CN" || settings["defaultMode"] != "plan" {
			t.Fatalf("unexpected locale/defaultMode: %v", settings)
		}
	})

	t.Run("reads the advisor settings and drops invalid modes", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{"advisor": map[string]any{"mode": "model", "model": "strong"}})
		advisor, _ := coreconfig.LoadSettings("")["advisor"].(map[string]any)
		if !reflect.DeepEqual(advisor, map[string]any{"mode": "model", "model": "strong"}) {
			t.Fatalf("unexpected advisor: %v", advisor)
		}
		writeSettings(t, map[string]any{"advisor": map[string]any{"mode": "bogus", "model": "strong"}})
		advisor, _ = coreconfig.LoadSettings("")["advisor"].(map[string]any)
		if !reflect.DeepEqual(advisor, map[string]any{"model": "strong"}) {
			t.Fatalf("invalid mode should be dropped: %v", advisor)
		}
	})

	t.Run("keeps model fields: settings is the unified home now", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{
			"model":       "claude",
			"models":      []any{map[string]any{"name": "x", "provider": "anthropic"}},
			"permissions": map[string]any{"allow": []string{"Read"}},
		})
		settings := coreconfig.LoadSettings("")
		if settings["model"] != "claude" {
			t.Fatalf("model lost: %v", settings["model"])
		}
		if !reflect.DeepEqual(settings["models"], []any{map[string]any{"name": "x", "provider": "anthropic"}}) {
			t.Fatalf("models lost: %v", settings["models"])
		}
		permissions, _ := settings["permissions"].(map[string]any)
		if !reflect.DeepEqual(permissions["allow"], []any{"Read"}) {
			t.Fatalf("permissions lost: %v", permissions)
		}
	})

	t.Run("reads permissions.defaultMode and projects it for old consumers", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{
			"permissions": map[string]any{
				"allow":                 []string{"Read"},
				"defaultMode":           "acceptEdits",
				"additionalDirectories": []string{"/tmp"},
			},
		})
		settings := coreconfig.LoadSettings("")
		permissions, _ := settings["permissions"].(map[string]any)
		if !reflect.DeepEqual(permissions["allow"], []any{"Read"}) ||
			permissions["defaultMode"] != "acceptEdits" ||
			!reflect.DeepEqual(permissions["additionalDirectories"], []any{"/tmp"}) {
			t.Fatalf("unexpected permissions: %v", permissions)
		}
		if settings["defaultMode"] != "acceptEdits" {
			t.Fatalf("defaultMode should project from permissions: %v", settings["defaultMode"])
		}
	})

	t.Run("normalizes locale to language and applies env without overriding", func(t *testing.T) {
		setup(t)
		t.Setenv("TNT_SETTINGS_TEST_ENV", "from-shell")
		writeSettings(t, map[string]any{
			"locale": "zh",
			"env": map[string]any{
				"TNT_SETTINGS_TEST_ENV": "from-settings",
				"TNT_SETTINGS_TEST_NEW": "injected",
			},
		})
		settings := coreconfig.LoadSettings("")
		if settings["language"] != "zh-CN" || settings["locale"] != "zh-CN" {
			t.Fatalf("locale not normalized: %v", settings)
		}
		if got := os.Getenv("TNT_SETTINGS_TEST_ENV"); got != "from-shell" {
			t.Fatalf("existing env overridden: %q", got)
		}
		if got := os.Getenv("TNT_SETTINGS_TEST_NEW"); got != "injected" {
			t.Fatalf("new env not applied: %q", got)
		}
		_ = os.Unsetenv("TNT_SETTINGS_TEST_ENV")
		_ = os.Unsetenv("TNT_SETTINGS_TEST_NEW")
	})

	t.Run("degrades per field instead of dropping the whole file", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{
			"permissions": map[string]any{"allow": []string{"Read"}, "ask": "not-a-list"},
			"outputStyle": "concise",
		})
		settings := coreconfig.LoadSettings("")
		if settings["outputStyle"] != "concise" {
			t.Fatalf("outputStyle lost: %v", settings["outputStyle"])
		}
		permissions, _ := settings["permissions"].(map[string]any)
		if !reflect.DeepEqual(permissions["allow"], []any{"Read"}) {
			t.Fatalf("allow lost: %v", permissions)
		}
	})

	t.Run("maps deny to exclude, most restrictive first", func(t *testing.T) {
		policies := policyMaps(t, coreconfig.SettingsPermissionsToPolicies(map[string]any{
			"allow": []any{"Read"},
			"ask":   []any{"Write"},
			"deny":  []any{"Bash"},
		}))
		want := []map[string]any{
			{"tool": "Bash", "permission": "exclude"},
			{"tool": "Write", "permission": "ask"},
			{"tool": "Read", "permission": "allow"},
		}
		if !reflect.DeepEqual(policies, want) {
			t.Fatalf("want %v, got %v", want, policies)
		}
	})

	t.Run("layers a project settings file over the user file", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{"permissions": map[string]any{"allow": []string{"Read"}}})
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		encoded, _ := json.Marshal(map[string]any{
			"permissions": map[string]any{"deny": []string{"Bash"}},
			"locale":      "zh-CN",
			"defaultMode": "acceptEdits",
		})
		if err := os.WriteFile(filepath.Join(project, ".tnt", "settings.json"), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		coreconfig.TrustProject(project)
		policies := policyMaps(t, coreconfig.LoadPermissionPoliciesFromSettings(project))
		want := []map[string]any{
			{"tool": "Bash", "permission": "exclude"},
			{"tool": "Read", "permission": "allow"},
		}
		if !reflect.DeepEqual(policies, want) {
			t.Fatalf("want %v, got %v", want, policies)
		}
		if coreconfig.LoadSettings(project)["locale"] != "zh-CN" ||
			coreconfig.LoadSettings(project)["defaultMode"] != "acceptEdits" {
			t.Fatalf("project settings not layered")
		}
	})

	t.Run("prefers settings permissions over the legacy YAML", func(t *testing.T) {
		dir := setup(t)
		if err := os.WriteFile(filepath.Join(dir, "permissions.yaml"), []byte("allow:\n  - Bash\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		writeSettings(t, map[string]any{"permissions": map[string]any{"allow": []string{"Read"}}})
		policies := policyMaps(t, coreconfig.LoadPermissionPoliciesFromSettings(""))
		want := []map[string]any{{"tool": "Read", "permission": "allow"}}
		if !reflect.DeepEqual(policies, want) {
			t.Fatalf("want %v, got %v", want, policies)
		}
	})

	t.Run("falls back to permissions.yaml for one version", func(t *testing.T) {
		dir := setup(t)
		if err := os.WriteFile(filepath.Join(dir, "permissions.yaml"), []byte("exclude:\n  - Bash\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		policies := policyMaps(t, coreconfig.LoadPermissionPoliciesFromSettings(""))
		want := []map[string]any{{"tool": "Bash", "permission": "exclude"}}
		if !reflect.DeepEqual(policies, want) {
			t.Fatalf("want %v, got %v", want, policies)
		}
	})

	t.Run("fails closed when a deny entry is dropped as invalid (I8)", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{
			"permissions": map[string]any{"allow": []string{"Read"}, "deny": []any{"Bash", 42}},
		})
		policies := policyMaps(t, coreconfig.LoadPermissionPoliciesFromSettings(""))
		foundBash := false
		for _, policy := range policies {
			if policy["tool"] == "Bash" && policy["permission"] == "exclude" {
				foundBash = true
			}
			if policy["tool"] == "Read" && policy["permission"] == "allow" {
				t.Fatalf("allow should be dropped while failing closed: %v", policies)
			}
		}
		if !foundBash {
			t.Fatalf("surviving deny missing: %v", policies)
		}
		if len(policies) == 0 || policies[len(policies)-1]["tool"] != "*" || policies[len(policies)-1]["permission"] != "ask" {
			t.Fatalf("expected final fail-closed ask-all: %v", policies)
		}
	})

	t.Run("fails closed on malformed settings.json instead of losing deny (I8)", func(t *testing.T) {
		dir := setup(t)
		if err := os.WriteFile(coreconfig.SettingsPath(""), []byte("{ not json"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "permissions.yaml"), []byte("allow:\n  - Bash\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		policies := policyMaps(t, coreconfig.LoadPermissionPoliciesFromSettings(""))
		want := []map[string]any{{"tool": "*", "permission": "ask"}}
		if !reflect.DeepEqual(policies, want) {
			t.Fatalf("want %v, got %v", want, policies)
		}
	})

	t.Run("addSettingsPolicyRule refuses to overwrite malformed settings (I8)", func(t *testing.T) {
		setup(t)
		malformed := `{ "permissions": { "deny": ["Bash"] }, `
		if err := os.WriteFile(coreconfig.SettingsPath(""), []byte(malformed), 0o644); err != nil {
			t.Fatal(err)
		}
		err := coreconfig.AddSettingsPolicyRule("Read")
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "malformed") {
			t.Fatalf("unexpected error: %v", err)
		}
		raw, _ := os.ReadFile(coreconfig.SettingsPath(""))
		if string(raw) != malformed {
			t.Fatalf("malformed settings overwritten: %q", string(raw))
		}
	})

	t.Run("addSettingsPolicyRule refuses a non-array allow list (I8)", func(t *testing.T) {
		setup(t)
		writeSettings(t, map[string]any{
			"permissions": map[string]any{"allow": "Read", "deny": []string{"Bash"}},
		})
		before, _ := os.ReadFile(coreconfig.SettingsPath(""))
		err := coreconfig.AddSettingsPolicyRule("Write")
		if err == nil || !strings.Contains(strings.ToLower(err.Error()), "not an array of strings") {
			t.Fatalf("unexpected error: %v", err)
		}
		after, _ := os.ReadFile(coreconfig.SettingsPath(""))
		if string(after) != string(before) {
			t.Fatalf("settings changed on refusal")
		}
	})
}

func TestContextSettings(t *testing.T) {
	t.Run("defaults to a one-hour cache and the shared thresholds", func(t *testing.T) {
		effective := coreconfig.ResolveContextSettings(coreconfig.TntSettings{}, map[string]string{})
		if effective.CacheRetention != "long" || effective.CacheTTLMs != 3_600_000 || effective.CacheTTLExplicit {
			t.Fatalf("unexpected cache defaults: %+v", effective)
		}
		if effective.CompactRatio != 0.9 || effective.RetainRatio != 0.16 ||
			effective.KeepRecentTokens == nil || *effective.KeepRecentTokens != 32_000 ||
			effective.DefaultContextLength != 200_000 || effective.OllamaContextLength != 8192 ||
			effective.ContextPolicy.CompactRatio != 0.9 {
			t.Fatalf("unexpected context defaults: %+v", effective)
		}
	})

	t.Run("reads cache and context tuning from settings", func(t *testing.T) {
		effective := coreconfig.ResolveContextSettings(coreconfig.TntSettings{
			"context": map[string]any{
				"cacheTtl":             "30m",
				"compactRatio":         0.8,
				"keepRecentTokens":     16_000,
				"reserveTokens":        32_000,
				"defaultContextLength": 500_000,
				"ollamaContextLength":  32_768,
			},
		}, map[string]string{})
		if effective.CacheTTLMs != 1_800_000 || !effective.CacheTTLExplicit ||
			effective.CompactRatio != 0.8 ||
			effective.KeepRecentTokens == nil || *effective.KeepRecentTokens != 16_000 ||
			effective.ReserveTokens == nil || *effective.ReserveTokens != 32_000 ||
			effective.DefaultContextLength != 500_000 || effective.OllamaContextLength != 32_768 {
			t.Fatalf("unexpected settings resolution: %+v", effective)
		}
	})

	t.Run("reads the global context window override and drops invalid values", func(t *testing.T) {
		effective := coreconfig.ResolveContextSettings(coreconfig.TntSettings{
			"context": map[string]any{"contextWindow": 1_000_000},
		}, map[string]string{})
		if effective.ContextWindow == nil || *effective.ContextWindow != 1_000_000 {
			t.Fatalf("unexpected window: %+v", effective)
		}
		effective = coreconfig.ResolveContextSettings(coreconfig.TntSettings{}, map[string]string{})
		if effective.ContextWindow != nil {
			t.Fatalf("expected nil default window: %+v", effective)
		}
		for _, value := range []float64{0, -1, 1.5, 99_999_999} {
			effective = coreconfig.ResolveContextSettings(coreconfig.TntSettings{
				"context": map[string]any{"contextWindow": value},
			}, map[string]string{})
			if effective.ContextWindow != nil {
				t.Fatalf("invalid window %v should be dropped: %+v", value, effective)
			}
		}
	})

	t.Run("lets the environment override settings", func(t *testing.T) {
		effective := coreconfig.ResolveContextSettings(coreconfig.TntSettings{
			"context": map[string]any{"cacheRetention": "short", "cacheTtlMs": 300_000},
		}, map[string]string{"TNT_CACHE_RETENTION": "long", "TNT_CACHE_TTL": "12h"})
		if effective.CacheRetention != "long" || effective.CacheTTLMs != 43_200_000 {
			t.Fatalf("unexpected environment override: %+v", effective)
		}
	})

	t.Run("drops invalid context fields without losing the file", func(t *testing.T) {
		dir := t.TempDir()
		t.Setenv("TNT_GLOBAL_DIR", dir)
		t.Setenv("HOME", t.TempDir())
		t.Setenv("TNT_DISABLE_SETTINGS_MIGRATION", "1")
		encoded, _ := json.Marshal(map[string]any{
			"locale": "zh-CN",
			"context": map[string]any{
				"cacheRetention": "forever",
				"cacheTtlMs":     "soon",
				"compactRatio":   0.85,
				"mystery":        true,
			},
		})
		if err := os.WriteFile(coreconfig.SettingsPath(""), encoded, 0o644); err != nil {
			t.Fatal(err)
		}
		settings := coreconfig.LoadSettings(dir)
		if settings["locale"] != "zh-CN" {
			t.Fatalf("locale lost: %v", settings)
		}
		context, _ := settings["context"].(map[string]any)
		if !reflect.DeepEqual(context, map[string]any{"compactRatio": 0.85}) {
			t.Fatalf("unexpected context: %v", context)
		}
	})

	t.Run("bridges the settings cache request into the environment", func(t *testing.T) {
		environ := map[string]string{}
		coreconfig.ApplyContextSettingsToEnv(coreconfig.TntSettings{
			"context": map[string]any{"cacheRetention": "short", "cacheTtl": "5m"},
		}, environ)
		if environ["TNT_CACHE_RETENTION"] != "short" || environ["TNT_CACHE_TTL_MS"] != "300000" {
			t.Fatalf("unexpected bridge: %v", environ)
		}
		coreconfig.ApplyContextSettingsToEnv(coreconfig.TntSettings{
			"context": map[string]any{"cacheTtlMs": 3_600_000},
		}, environ)
		if _, exists := environ["TNT_CACHE_RETENTION"]; exists {
			t.Fatalf("retention should be removed: %v", environ)
		}
		if environ["TNT_CACHE_TTL_MS"] != "3600000" {
			t.Fatalf("unexpected ttl: %v", environ)
		}
		environ["TNT_CACHE_TTL_MS"] = "999"
		coreconfig.ApplyContextSettingsToEnv(coreconfig.TntSettings{
			"context": map[string]any{"cacheTtlMs": 60_000},
		}, environ)
		if environ["TNT_CACHE_TTL_MS"] != "999" {
			t.Fatalf("user env should win: %v", environ)
		}
	})
}
