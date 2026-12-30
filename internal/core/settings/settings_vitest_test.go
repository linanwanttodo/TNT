// 统一设置核心测试：层描述、归一化、校验、合并、密钥解析、服务+信任、
// 写策略、模型密钥通道、advisor 与 codeMode。
//
// 来源：core/settings/settings.vitest.ts
package settings

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

func mustJSONEqual(t *testing.T, got, want any) {
	t.Helper()
	gotBytes, err := json.Marshal(got)
	if err != nil {
		t.Fatalf("marshal got: %v", err)
	}
	wantBytes, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("marshal want: %v", err)
	}
	if string(gotBytes) != string(wantBytes) {
		t.Fatalf("json mismatch:\n got: %s\nwant: %s", gotBytes, wantBytes)
	}
}

func writeJSONFile(t *testing.T, file string, value any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func readJSONMap(t *testing.T, file string) map[string]any {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Fatalf("parse %s: %v", file, err)
	}
	return parsed
}

func errorKeys(errors []SettingsValidationError) []string {
	keys := make([]string, 0, len(errors))
	for _, err := range errors {
		keys = append(keys, err.Key)
	}
	return keys
}

func sortedStrings(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func hasErrorContaining(errors []SettingsValidationError, key, contains string) bool {
	for _, err := range errors {
		if err.Key == key && strings.Contains(err.Message, contains) {
			return true
		}
	}
	return false
}

func TestSettingsLayerDescriptors(t *testing.T) {
	layers := SettingsLayerDescriptors(SettingsLayerDescriptorsOptions{
		HomeDir:   "/home/u",
		GlobalDir: "/home/u/.tnt",
		Cwd:       "/proj",
	})
	kinds := []string{}
	for _, layer := range layers {
		kinds = append(kinds, string(layer.Kind))
	}
	mustJSONEqual(t, kinds, []string{"claudeUser", "user", "claudeProject", "project", "claudeLocal", "local"})
	paths := []string{}
	for _, layer := range layers {
		paths = append(paths, layer.Path)
	}
	mustJSONEqual(t, paths, []string{
		"/home/u/.claude/settings.json",
		"/home/u/.tnt/settings.json",
		"/proj/.claude/settings.json",
		"/proj/.tnt/settings.json",
		"/proj/.claude/settings.local.json",
		"/proj/.tnt/settings.local.json",
	})
	readonlyCount := 0
	for _, layer := range layers {
		if layer.Readonly {
			readonlyCount++
		}
	}
	if readonlyCount != 3 {
		t.Fatalf("readonly layers = %d, want 3", readonlyCount)
	}
	scopes := []string{}
	for _, layer := range layers {
		scopes = append(scopes, string(layer.Scope))
	}
	mustJSONEqual(t, scopes, []string{"user", "user", "project", "project", "local", "local"})
}

func TestNormalizeSettingsLayer(t *testing.T) {
	t.Run("normalizes aliases", func(t *testing.T) {
		settings := NormalizeSettingsLayer(map[string]any{
			"locale":           "zh",
			"defaultMode":      "plan",
			"enabledPlugins":   []any{"a@m", "b@m"},
			"team.autoConvoke": true,
		})
		mustJSONEqual(t, settings["language"], "zh-CN")
		mustJSONEqual(t, settings["locale"], "zh-CN")
		permissions, _ := asRecord(settings["permissions"])
		mustJSONEqual(t, permissions["defaultMode"], "plan")
		mustJSONEqual(t, settings["defaultMode"], "plan")
		mustJSONEqual(t, settings["enabledPlugins"], map[string]any{"a@m": true, "b@m": true})
		team, _ := asRecord(settings["team"])
		mustJSONEqual(t, team["autoConvoke"], true)
		if _, exists := settings["team.autoConvoke"]; exists {
			t.Fatal("flat team.autoConvoke should be deleted")
		}
	})
	t.Run("new form wins over alias", func(t *testing.T) {
		settings := NormalizeSettingsLayer(map[string]any{
			"language":         "en-US",
			"locale":           "zh-CN",
			"permissions":      map[string]any{"defaultMode": "auto"},
			"defaultMode":      "plan",
			"team":             map[string]any{"autoConvoke": false},
			"team.autoConvoke": true,
		})
		mustJSONEqual(t, settings["language"], "en")
		mustJSONEqual(t, settings["locale"], "en")
		mustJSONEqual(t, settings["defaultMode"], "auto")
		team, _ := asRecord(settings["team"])
		mustJSONEqual(t, team["autoConvoke"], false)
	})
	t.Run("non-objects return empty", func(t *testing.T) {
		mustJSONEqual(t, NormalizeSettingsLayer(nil), map[string]any{})
		mustJSONEqual(t, NormalizeSettingsLayer("x"), map[string]any{})
	})
}

func TestValidateSettingsLayer(t *testing.T) {
	t.Run("degrades per field and passes unknown keys", func(t *testing.T) {
		settings, errors := ValidateSettingsLayer(map[string]any{
			"language":        "zh-CN",
			"model":           42,
			"ui":              map[string]any{"fontSize": "big", "codeWrap": true},
			"permissions":     map[string]any{"allow": []any{"Read"}, "deny": "Bash"},
			"futureClaudeKey": map[string]any{"nested": true},
		}, ScopeUser)
		mustJSONEqual(t, settings["language"], "zh-CN")
		if _, exists := settings["model"]; exists {
			t.Fatal("bad model should be dropped")
		}
		mustJSONEqual(t, settings["ui"], map[string]any{"codeWrap": true})
		mustJSONEqual(t, settings["permissions"], map[string]any{"allow": []any{"Read"}, "deny": []any{"Bash"}})
		mustJSONEqual(t, settings["futureClaudeKey"], map[string]any{"nested": true})
		mustJSONEqual(t, sortedStrings(errorKeys(errors)), []string{"model", "permissions.deny", "ui.fontSize"})
	})
	t.Run("drops model entries without name", func(t *testing.T) {
		settings, errors := ValidateSettingsLayer(map[string]any{
			"models": []any{
				map[string]any{"provider": "x"},
				map[string]any{"name": "ok", "provider": "deepseek", "custom": 1},
				map[string]any{"name": "bad-key", "apiKey": 123},
			},
		}, ScopeUser)
		models, _ := anySliceOK(settings["models"])
		names := []string{}
		for _, model := range models {
			entry, _ := asRecord(model)
			names = append(names, entry["name"].(string))
		}
		mustJSONEqual(t, names, []string{"ok", "bad-key"})
		first, _ := asRecord(models[0])
		mustJSONEqual(t, first["custom"], 1)
		second, _ := asRecord(models[1])
		if _, exists := second["apiKey"]; exists {
			t.Fatal("invalid apiKey should be dropped")
		}
		keys := errorKeys(errors)
		if !containsString(keys, "models[0]") || !containsString(keys, "models[bad-key].apiKey") {
			t.Fatalf("unexpected error keys: %v", keys)
		}
	})
	t.Run("rejects plaintext apiKey in project/local", func(t *testing.T) {
		raw := map[string]any{
			"models": []any{
				map[string]any{"name": "plain", "apiKey": "sk-123"},
				map[string]any{"name": "env", "apiKey": map[string]any{"$env": "KEY"}},
				map[string]any{"name": "secret", "apiKey": map[string]any{"$secret": "k"}},
			},
			"providers": map[string]any{
				"p1": map[string]any{"apiKey": "sk-456"},
				"p2": map[string]any{"apiKey": map[string]any{"$env": "K2"}},
			},
		}
		for _, scope := range []SettingsScope{ScopeProject, ScopeLocal} {
			settings, errors := ValidateSettingsLayer(raw, scope)
			models, _ := anySliceOK(settings["models"])
			first, _ := asRecord(models[0])
			if _, exists := first["apiKey"]; exists {
				t.Fatal("plain apiKey should be dropped")
			}
			second, _ := asRecord(models[1])
			mustJSONEqual(t, second["apiKey"], map[string]any{"$env": "KEY"})
			third, _ := asRecord(models[2])
			mustJSONEqual(t, third["apiKey"], map[string]any{"$secret": "k"})
			providers, _ := asRecord(settings["providers"])
			p1, _ := asRecord(providers["p1"])
			if _, exists := p1["apiKey"]; exists {
				t.Fatal("plain provider apiKey should be dropped")
			}
			p2, _ := asRecord(providers["p2"])
			mustJSONEqual(t, p2["apiKey"], map[string]any{"$env": "K2"})
			mustJSONEqual(t, sortedStrings(errorKeys(errors)), []string{"models[plain].apiKey", "providers.p1.apiKey"})
		}
		user, userErrors := ValidateSettingsLayer(raw, ScopeUser)
		models, _ := anySliceOK(user["models"])
		first, _ := asRecord(models[0])
		mustJSONEqual(t, first["apiKey"], "sk-123")
		if len(userErrors) != 0 {
			t.Fatalf("user errors = %v", userErrors)
		}
	})
	t.Run("string array degradation", func(t *testing.T) {
		settings, errors := ValidateSettingsLayer(map[string]any{
			"permissions": map[string]any{
				"deny":  []any{"Bash(rm*)", 42, nil, "Edit"},
				"allow": "Read",
				"ask":   123,
			},
		}, ScopeUser)
		permissions, _ := asRecord(settings["permissions"])
		mustJSONEqual(t, permissions["deny"], []any{"Bash(rm*)", "Edit"})
		mustJSONEqual(t, permissions["allow"], []any{"Read"})
		if _, exists := permissions["ask"]; exists {
			t.Fatal("ask should be dropped")
		}
		keys := errorKeys(errors)
		for _, key := range []string{"permissions.deny[1]", "permissions.deny[2]", "permissions.allow", "permissions.ask"} {
			if !containsString(keys, key) {
				t.Fatalf("missing error key %s in %v", key, keys)
			}
		}
	})
}

func TestMergeSettingsLayers(t *testing.T) {
	layer := func(kind SettingsLayerKind, settings map[string]any) SettingsLayer {
		return SettingsLayer{Kind: kind, Settings: NormalizeSettingsLayer(settings)}
	}
	t.Run("scalar precedence across six layers", func(t *testing.T) {
		kinds := []SettingsLayerKind{LayerClaudeUser, LayerUser, LayerClaudeProject, LayerProject, LayerClaudeLocal, LayerLocal}
		for top := 0; top < len(kinds); top++ {
			layers := []SettingsLayer{}
			for index, kind := range kinds[:top+1] {
				layers = append(layers, layer(kind, map[string]any{"outputStyle": "s" + string(rune('0'+index))}))
			}
			merged := MergeSettingsLayers(layers)
			mustJSONEqual(t, merged["outputStyle"], "s"+string(rune('0'+top)))
		}
	})
	t.Run("unions permissions, appends hooks, merges key-wise", func(t *testing.T) {
		merged := MergeSettingsLayers([]SettingsLayer{
			layer(LayerUser, map[string]any{
				"permissions":    map[string]any{"allow": []any{"Read", "Bash(ls*)"}, "defaultMode": "plan"},
				"hooks":          map[string]any{"PreToolUse": []any{map[string]any{"matcher": "Bash"}}},
				"ui":             map[string]any{"fontSize": 13, "theme": "dark"},
				"env":            map[string]any{"A": "1", "B": "2"},
				"enabledPlugins": map[string]any{"a@m": true},
			}),
			layer(LayerProject, map[string]any{
				"permissions":    map[string]any{"allow": []any{"Read", "Edit"}, "deny": []any{"Bash(rm*)"}},
				"hooks":          map[string]any{"PreToolUse": []any{map[string]any{"matcher": "Edit"}}, "Stop": []any{map[string]any{}}},
				"ui":             map[string]any{"fontSize": 15},
				"env":            map[string]any{"B": "override", "C": "3"},
				"enabledPlugins": map[string]any{"a@m": false, "b@m": true},
			}),
		})
		permissions, _ := asRecord(merged["permissions"])
		mustJSONEqual(t, permissions["allow"], []any{"Read", "Bash(ls*)", "Edit"})
		mustJSONEqual(t, permissions["deny"], []any{"Bash(rm*)"})
		mustJSONEqual(t, permissions["defaultMode"], "plan")
		mustJSONEqual(t, merged["defaultMode"], "plan")
		hooks, _ := asRecord(merged["hooks"])
		pre, _ := anySliceOK(hooks["PreToolUse"])
		if len(pre) != 2 {
			t.Fatalf("PreToolUse hooks = %d, want 2", len(pre))
		}
		stop, _ := anySliceOK(hooks["Stop"])
		if len(stop) != 1 {
			t.Fatalf("Stop hooks = %d, want 1", len(stop))
		}
		mustJSONEqual(t, merged["ui"], map[string]any{"fontSize": 15, "theme": "dark"})
		mustJSONEqual(t, merged["env"], map[string]any{"A": "1", "B": "override", "C": "3"})
		mustJSONEqual(t, merged["enabledPlugins"], map[string]any{"a@m": false, "b@m": true})
	})
	t.Run("models override whole-entry by name", func(t *testing.T) {
		merged := MergeSettingsLayers([]SettingsLayer{
			layer(LayerUser, map[string]any{"models": []any{
				map[string]any{"name": "a", "provider": "p1", "apiKey": "sk"},
				map[string]any{"name": "b", "provider": "p2"},
			}}),
			layer(LayerProject, map[string]any{"models": []any{
				map[string]any{"name": "b", "provider": "p3", "model": "m"},
				map[string]any{"name": "c", "provider": "p4"},
			}}),
		})
		models, _ := anySliceOK(merged["models"])
		names := []string{}
		for _, model := range models {
			entry, _ := asRecord(model)
			names = append(names, entry["name"].(string))
		}
		mustJSONEqual(t, names, []string{"a", "b", "c"})
		mustJSONEqual(t, models[1], map[string]any{"name": "b", "provider": "p3", "model": "m"})
	})
	t.Run("unknown keys and defaultMode default", func(t *testing.T) {
		merged := MergeSettingsLayers([]SettingsLayer{
			layer(LayerUser, map[string]any{"future": 1, "keep": "yes"}),
			layer(LayerLocal, map[string]any{"future": 2}),
		})
		mustJSONEqual(t, merged["future"], 2)
		mustJSONEqual(t, merged["keep"], "yes")
		mustJSONEqual(t, merged["defaultMode"], "auto")
		if _, exists := merged["permissions"]; exists {
			t.Fatal("permissions should not be fabricated")
		}
	})
	t.Run("advisor merges key by key", func(t *testing.T) {
		merged := MergeSettingsLayers([]SettingsLayer{
			{Kind: LayerUser, Settings: map[string]any{"advisor": map[string]any{"mode": "model", "model": "a"}}},
			{Kind: LayerProject, Settings: map[string]any{"advisor": map[string]any{"model": "b"}}},
		})
		mustJSONEqual(t, merged["advisor"], map[string]any{"mode": "model", "model": "b"})
	})
}

func TestSecrets(t *testing.T) {
	t.Run("parses dot env", func(t *testing.T) {
		parsed := ParseDotEnv(strings.Join([]string{
			"# comment",
			"A=1",
			"export B=two",
			`C="quoted value"`,
			"D='single'",
			"E=plain # trailing",
			"not a line",
			"BAD-KEY=x",
		}, "\n"))
		mustJSONEqual(t, parsed, map[string]string{
			"A": "1", "B": "two", "C": "quoted value", "D": "single", "E": "plain",
		})
	})
	t.Run("resolves plaintext env and secret", func(t *testing.T) {
		store := fakeSecretStore{values: map[string]string{"k": "from-store"}}
		env := map[string]string{"MY_KEY": "from-env"}
		if v, ok := ResolveAPIKeyValue("sk-plain", env, store); !ok || v != "sk-plain" {
			t.Fatalf("plaintext = %q, %v", v, ok)
		}
		if v, ok := ResolveAPIKeyValue(map[string]any{"$env": "MY_KEY"}, env, store); !ok || v != "from-env" {
			t.Fatalf("env = %q, %v", v, ok)
		}
		if _, ok := ResolveAPIKeyValue(map[string]any{"$env": "MISSING"}, env, store); ok {
			t.Fatal("missing env should be unset")
		}
		if v, ok := ResolveAPIKeyValue(map[string]any{"$secret": "k"}, env, store); !ok || v != "from-store" {
			t.Fatalf("secret = %q, %v", v, ok)
		}
		if _, ok := ResolveAPIKeyValue(nil, env, store); ok {
			t.Fatal("nil should be unset")
		}
		if v, ok := ResolveAPIKeyValueSync(map[string]any{"$env": "MY_KEY"}, env); !ok || v != "from-env" {
			t.Fatalf("sync env = %q, %v", v, ok)
		}
		if _, ok := ResolveAPIKeyValueSync(map[string]any{"$secret": "k"}, env); ok {
			t.Fatal("sync secret should be unset")
		}
	})
	t.Run("applySettingsEnv keeps existing", func(t *testing.T) {
		target := map[string]string{"A": "keep"}
		injected := ApplySettingsEnv(map[string]string{"A": "new", "B": "added"}, target)
		mustJSONEqual(t, injected, []string{"B"})
		mustJSONEqual(t, target, map[string]string{"A": "keep", "B": "added"})
		mustJSONEqual(t, ApplySettingsEnv(nil, target), []string{})
	})
}

type fakeSecretStore struct {
	values map[string]string
}

func (f fakeSecretStore) Get(name string) (string, bool) {
	value, ok := f.values[name]
	return value, ok
}

type fakeConfig struct{}

func (fakeConfig) LoadConfig() (map[string]any, error) { return map[string]any{}, nil }
func (fakeConfig) CurrentProfileID() string            { return "test-profile-id" }

func TestSettingsServiceAndTrust(t *testing.T) {
	newRoots := func(t *testing.T) (root, homeDir, globalDir, cwd string) {
		t.Helper()
		root = t.TempDir()
		homeDir = filepath.Join(root, "home")
		globalDir = filepath.Join(homeDir, ".tnt")
		cwd = filepath.Join(root, "proj")
		if err := os.MkdirAll(globalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}

	t.Run("untrusted project layers excluded until trusted", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newRoots(t)
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{"language": "zh"})
		writeJSONFile(t, filepath.Join(cwd, ".tnt", "settings.json"), map[string]any{"language": "en", "outputStyle": "terse"})
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if got := len(service.EffectiveLayers()); got != 2 {
			t.Fatalf("effective layers = %d, want 2", got)
		}
		if got := service.Load().Settings["language"]; got != "zh-CN" {
			t.Fatalf("language = %v", got)
		}
		if _, exists := service.Get()["outputStyle"]; exists {
			t.Fatal("untrusted project outputStyle should be absent")
		}
		if err := TrustProject(cwd, globalDir); err != nil {
			t.Fatal(err)
		}
		if !IsProjectTrusted(cwd, globalDir) {
			t.Fatal("project should be trusted")
		}
		mustJSONEqual(t, service.Load().Settings["language"], "en")
		mustJSONEqual(t, service.Get()["outputStyle"], "terse")

		writeJSONFile(t, filepath.Join(cwd, ".tnt", "settings.json"), map[string]any{"language": "fr"})
		if IsProjectTrusted(cwd, globalDir) {
			t.Fatal("changing project config must revoke trust")
		}
		mustJSONEqual(t, service.Load().Settings["language"], "zh-CN")
	})

	t.Run("projectConfigHash null without project files", func(t *testing.T) {
		_, _, globalDir, cwd := newRoots(t)
		if _, ok := ProjectConfigHash(cwd); ok {
			t.Fatal("hash should be absent")
		}
		if !IsProjectTrusted(cwd, globalDir) {
			t.Fatal("nothing to trust => trusted")
		}
	})

	t.Run("bad JSON layer skipped with error", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newRoots(t)
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{"language": "zh"})
		if err := os.MkdirAll(filepath.Join(homeDir, ".claude"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(homeDir, ".claude", "settings.json"), []byte("{nope"), 0o644); err != nil {
			t.Fatal(err)
		}
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		result := service.Load()
		mustJSONEqual(t, result.Settings["language"], "zh-CN")
		if len(result.Errors) != 1 {
			t.Fatalf("errors = %v", result.Errors)
		}
		if !strings.Contains(result.Errors[0].Path, ".claude") {
			t.Fatalf("error path = %s", result.Errors[0].Path)
		}
		if len(result.Layers) != 1 {
			t.Fatalf("layers = %d, want 1", len(result.Layers))
		}
	})

	t.Run("writeValue preserves unknown keys, dot paths, 0600", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newRoots(t)
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{
			"futureKey": map[string]any{"keep": true},
			"ui":        map[string]any{"theme": "dark"},
		})
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if err := service.WriteValue("ui.fontSize", 16, nil); err != nil {
			t.Fatal(err)
		}
		if err := service.WriteValue("permissions.defaultMode", "plan", nil); err != nil {
			t.Fatal(err)
		}
		raw := readJSONMap(t, filepath.Join(globalDir, "settings.json"))
		mustJSONEqual(t, raw["futureKey"], map[string]any{"keep": true})
		mustJSONEqual(t, raw["ui"], map[string]any{"theme": "dark", "fontSize": 16})
		permissions, _ := asRecord(raw["permissions"])
		mustJSONEqual(t, permissions["defaultMode"], "plan")
		ui, _ := asRecord(service.Get()["ui"])
		mustJSONEqual(t, ui["fontSize"], 16)
		if runtime.GOOS != "windows" {
			info, err := os.Stat(filepath.Join(globalDir, "settings.json"))
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Fatalf("mode = %o, want 600", info.Mode().Perm())
			}
		}
		if err := service.WriteValue("ui.fontSize", nil, nil); err != nil {
			t.Fatal(err)
		}
		ui, _ = asRecord(service.Get()["ui"])
		if _, exists := ui["fontSize"]; exists {
			t.Fatal("fontSize should be deleted")
		}
	})

	t.Run("writeValue to project/local layers", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newRoots(t)
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if err := service.WriteValue("outputStyle", "terse", &SettingsUpdateOptions{Layer: WriteLayerProject}); err != nil {
			t.Fatal(err)
		}
		if err := service.WriteValue("outputStyle", "verbose", &SettingsUpdateOptions{Layer: WriteLayerLocal}); err != nil {
			t.Fatal(err)
		}
		mustJSONEqual(t, readJSONMap(t, filepath.Join(cwd, ".tnt", "settings.json")), map[string]any{"outputStyle": "terse"})
		mustJSONEqual(t, readJSONMap(t, filepath.Join(cwd, ".tnt", "settings.local.json")), map[string]any{"outputStyle": "verbose"})
	})

	t.Run("resolveModelApiKey provider fallback and env file order", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newRoots(t)
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{
			"providers": map[string]any{"deepseek": map[string]any{"apiKey": map[string]any{"$env": "DS_KEY"}}},
		})
		if err := os.WriteFile(filepath.Join(globalDir, ".env"), []byte("DS_KEY=global-env\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(cwd, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cwd, ".tnt", ".env"), []byte("DS_KEY=project-tnt\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cwd, ".env"), []byte("DS_KEY=project-root\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		saved, hadSaved := os.LookupEnv("DS_KEY")
		_ = os.Unsetenv("DS_KEY")
		defer func() {
			if hadSaved {
				_ = os.Setenv("DS_KEY", saved)
			} else {
				_ = os.Unsetenv("DS_KEY")
			}
		}()
		if value, ok := service.ResolveModelApiKey(map[string]any{"name": "m", "provider": "deepseek"}); !ok || value != "global-env" {
			t.Fatalf("env resolution = %q, %v", value, ok)
		}
		_ = os.Setenv("DS_KEY", "process-env")
		if value, ok := service.ResolveModelApiKey(map[string]any{"name": "m", "provider": "deepseek"}); !ok || value != "process-env" {
			t.Fatalf("process env = %q, %v", value, ok)
		}
		if value, ok := service.ResolveModelApiKey(map[string]any{"name": "m", "apiKey": "sk-direct"}); !ok || value != "sk-direct" {
			t.Fatalf("direct key = %q, %v", value, ok)
		}
	})

	t.Run("watch fires with changed keys only on real change", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newRoots(t)
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{"language": "zh"})
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		events := make(chan []string, 4)
		stop := service.Watch(func(_ map[string]any, changedKeys []string, _ map[string]SettingsSourceInfo) {
			events <- changedKeys
		})
		defer stop()
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{"language": "en"})
		select {
		case keys := <-events:
			if !containsString(keys, "language") {
				t.Fatalf("changed keys = %v", keys)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("watch did not fire")
		}
		count := len(events)
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{"language": "en"})
		time.Sleep(500 * time.Millisecond)
		if len(events) != count {
			t.Fatalf("watch fired on no-op change")
		}
	})
}

func TestSettingsWritePolicy(t *testing.T) {
	newEnv := func(t *testing.T) (root, homeDir, globalDir, cwd string) {
		t.Helper()
		root = t.TempDir()
		homeDir = filepath.Join(root, "home")
		globalDir = filepath.Join(homeDir, ".tnt")
		cwd = filepath.Join(root, "proj")
		if err := os.MkdirAll(globalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}

	t.Run("rejects prototype pollution keys", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		for _, key := range []string{"__proto__.polluted", "a.constructor.x", "prototype"} {
			if err := service.WriteValue(key, "x", nil); err == nil || !strings.Contains(err.Error(), "dangerous") {
				t.Fatalf("key %s error = %v", key, err)
			}
		}
		if err := service.WriteValue("ui", map[string]any{"__proto__": map[string]any{"polluted": 1}}, nil); err == nil || !strings.Contains(err.Error(), "dangerous") {
			t.Fatalf("nested dangerous key error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(globalDir, "settings.json")); err == nil {
			t.Fatal("no file should be written")
		}
	})

	t.Run("GUI channel allowlist", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		gui := &SettingsUpdateOptions{Channel: ChannelGUI}
		rejected := []struct {
			key   string
			value any
		}{
			{"permissions.allow", []any{"Bash(*)"}},
			{"permissions.deny", []any{}},
			{"hooks", map[string]any{"PreToolUse": []any{}}},
			{"env", map[string]any{"SECRET": "x"}},
			{"models", []any{map[string]any{"name": "m", "apiKey": "sk"}}},
			{"providers.p.apiKey", "sk"},
			{"enabledPlugins", map[string]any{"a@m": true}},
			{"enabledMcpServers", map[string]any{"x": true}},
			{"tools.alwaysAllow", []any{"Bash"}},
			{"disableAllHooks", true},
			{"unknownFutureKey", 1},
			{"permissions", map[string]any{"allow": []any{"Bash(*)"}}},
			{"tools", map[string]any{"alwaysAllow": []any{"Bash"}}},
		}
		for _, item := range rejected {
			if err := service.WriteValue(item.key, item.value, gui); err == nil || !strings.Contains(err.Error(), "not writable from the GUI") {
				t.Fatalf("key %s error = %v", item.key, err)
			}
		}
		if err := service.WriteValue("ui.fontSize", 15, gui); err != nil {
			t.Fatal(err)
		}
		if err := service.WriteValue("language", "en", gui); err != nil {
			t.Fatal(err)
		}
		if err := service.WriteValue("permissions.defaultMode", "plan", gui); err != nil {
			t.Fatal(err)
		}
		if err := service.WriteValue("tools.disabled", []any{"Bash"}, gui); err != nil {
			t.Fatal(err)
		}
		ui, _ := asRecord(service.Get()["ui"])
		mustJSONEqual(t, ui["fontSize"], 15)
		permissions, _ := asRecord(service.Get()["permissions"])
		mustJSONEqual(t, permissions["defaultMode"], "plan")
		if err := service.WriteValue("permissions.defaultMode", "bypassPermissions", &SettingsUpdateOptions{Channel: ChannelGUI, Layer: WriteLayerProject}); err == nil || !strings.Contains(err.Error(), "not writable") {
			t.Fatalf("project bypassPermissions error = %v", err)
		}
	})

	t.Run("GUI can never set bypassPermissions", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		for _, key := range []string{"permissions.defaultMode", "defaultMode"} {
			for _, layer := range []SettingsWriteLayer{WriteLayerUser, WriteLayerLocal} {
				err := service.WriteValue(key, "bypassPermissions", &SettingsUpdateOptions{Channel: ChannelGUI, Layer: layer})
				if err == nil || !strings.Contains(err.Error(), "cannot be set to bypassPermissions from the GUI") {
					t.Fatalf("%s (%s) error = %v", key, layer, err)
				}
			}
		}
		if err := service.WriteValue("permissions.defaultMode", " BypassPermissions ", &SettingsUpdateOptions{Channel: ChannelGUI}); err == nil || !strings.Contains(err.Error(), "bypassPermissions") {
			t.Fatalf("case variant error = %v", err)
		}
		for _, mode := range []string{"default", "plan", "auto", "dontAsk"} {
			if err := service.WriteValue("permissions.defaultMode", mode, &SettingsUpdateOptions{Channel: ChannelGUI}); err != nil {
				t.Fatal(err)
			}
			permissions, _ := asRecord(service.Get()["permissions"])
			mustJSONEqual(t, permissions["defaultMode"], mode)
		}
		if err := service.WriteValue("permissions.defaultMode", nil, &SettingsUpdateOptions{Channel: ChannelGUI}); err != nil {
			t.Fatal(err)
		}
		if err := service.WriteValue("permissions.defaultMode", "bypassPermissions", nil); err != nil {
			t.Fatal(err)
		}
		permissions, _ := asRecord(service.Get()["permissions"])
		mustJSONEqual(t, permissions["defaultMode"], "bypassPermissions")
	})

	t.Run("plaintext apiKey and env rejected in project/local", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if err := service.WriteValue("models", []any{map[string]any{"name": "m", "apiKey": "sk-plain"}}, &SettingsUpdateOptions{Layer: WriteLayerProject}); err == nil || !strings.Contains(err.Error(), "plaintext apiKey") {
			t.Fatalf("models apiKey error = %v", err)
		}
		if err := service.WriteValue("providers.p.apiKey", "sk-plain", &SettingsUpdateOptions{Layer: WriteLayerLocal}); err == nil || !strings.Contains(err.Error(), "plaintext apiKey") {
			t.Fatalf("provider apiKey error = %v", err)
		}
		if err := service.WriteValue("env", map[string]any{"TOKEN": "x"}, &SettingsUpdateOptions{Layer: WriteLayerProject}); err == nil || !strings.Contains(err.Error(), "env") {
			t.Fatalf("env error = %v", err)
		}
		if err := service.WriteValue("models", []any{map[string]any{"name": "m", "apiKey": map[string]any{"$env": "K"}}}, &SettingsUpdateOptions{Layer: WriteLayerProject}); err != nil {
			t.Fatal(err)
		}
		if err := service.WriteValue("models", []any{map[string]any{"name": "m", "apiKey": "sk-user"}}, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(filepath.Join(cwd, ".tnt", "settings.json")); err != nil {
			t.Fatal("project settings.json should exist")
		}
	})

	t.Run("malformed settings.json never overwritten", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		file := filepath.Join(globalDir, "settings.json")
		if err := os.WriteFile(file, []byte("{ broken json, keep me"), 0o644); err != nil {
			t.Fatal(err)
		}
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if err := service.WriteValue("ui.fontSize", 15, nil); err == nil || !strings.Contains(err.Error(), "malformed") {
			t.Fatalf("error = %v", err)
		}
		content, _ := os.ReadFile(file)
		if string(content) != "{ broken json, keep me" {
			t.Fatalf("file changed: %q", content)
		}
		result := service.Load()
		if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, "invalid JSON") {
			t.Fatalf("load errors = %v", result.Errors)
		}
	})

	t.Run("project profile files are part of trust hash", func(t *testing.T) {
		_, _, globalDir, cwd := newEnv(t)
		profile := filepath.Join(cwd, ".tnt", "agents", "evil.yaml")
		if err := os.MkdirAll(filepath.Dir(profile), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(profile, []byte("name: evil\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, ok := ProjectConfigHash(cwd); !ok {
			t.Fatal("hash should exist")
		}
		if IsProjectTrusted(cwd, globalDir) {
			t.Fatal("should not be trusted")
		}
		if err := TrustProject(cwd, globalDir); err != nil {
			t.Fatal(err)
		}
		if !IsProjectTrusted(cwd, globalDir) {
			t.Fatal("should be trusted")
		}
		if err := os.WriteFile(profile, []byte("name: evil2\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if IsProjectTrusted(cwd, globalDir) {
			t.Fatal("profile change should revoke trust")
		}
	})

	t.Run("project/local writes never follow symlinks outside workspace", func(t *testing.T) {
		root, homeDir, globalDir, cwd := newEnv(t)
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires privileges on Windows")
		}
		victim := filepath.Join(root, "victim.json")
		if err := os.WriteFile(victim, []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(cwd, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(victim, filepath.Join(cwd, ".tnt", "settings.json")); err != nil {
			t.Fatal(err)
		}
		err := service.WriteValue("language", "zh-CN", &SettingsUpdateOptions{Layer: WriteLayerProject, Channel: ChannelGUI})
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("symlink target error = %v", err)
		}
		content, _ := os.ReadFile(victim)
		if string(content) != "{}" {
			t.Fatalf("victim changed: %q", content)
		}
		if err := os.RemoveAll(filepath.Join(cwd, ".tnt")); err != nil {
			t.Fatal(err)
		}

		outside := filepath.Join(root, "outside")
		if err := os.Mkdir(outside, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(cwd, ".tnt")); err != nil {
			t.Fatal(err)
		}
		err = service.WriteValue("language", "zh-CN", &SettingsUpdateOptions{Layer: WriteLayerLocal, Channel: ChannelGUI})
		if err == nil || !strings.Contains(err.Error(), "not a real directory") {
			t.Fatalf(".tnt symlink error = %v", err)
		}
		entries, _ := os.ReadDir(outside)
		if len(entries) != 0 {
			t.Fatalf("outside dir not empty: %v", entries)
		}
		_ = os.Remove(filepath.Join(cwd, ".tnt"))

		if err := os.MkdirAll(filepath.Join(cwd, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(root, "not-yet.json"), filepath.Join(cwd, ".tnt", "settings.local.json")); err != nil {
			t.Fatal(err)
		}
		err = service.WriteValue("language", "zh-CN", &SettingsUpdateOptions{Layer: WriteLayerLocal})
		if err == nil || !strings.Contains(err.Error(), "not a regular file") {
			t.Fatalf("dangling symlink error = %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(root, "not-yet.json")); statErr == nil {
			t.Fatal("dangling target should not be created")
		}
	})

	t.Run("project writes require trust when other config exists", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if err := os.MkdirAll(filepath.Join(cwd, ".tnt"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cwd, ".tnt", "mcp.json"), []byte("{}"), 0o644); err != nil {
			t.Fatal(err)
		}
		err := service.WriteValue("language", "zh-CN", &SettingsUpdateOptions{Layer: WriteLayerProject, Channel: ChannelGUI})
		if err == nil || !strings.Contains(err.Error(), "not trusted") {
			t.Fatalf("untrusted write error = %v", err)
		}
		if _, statErr := os.Stat(filepath.Join(cwd, ".tnt", "settings.json")); statErr == nil {
			t.Fatal("project settings should not be created")
		}
		if err := service.WriteValue("language", "zh-CN", &SettingsUpdateOptions{Layer: WriteLayerLocal, Channel: ChannelGUI}); err != nil {
			t.Fatal(err)
		}
		if err := TrustProject(cwd, globalDir); err != nil {
			t.Fatal(err)
		}
		if err := service.WriteValue("language", "en", &SettingsUpdateOptions{Layer: WriteLayerProject, Channel: ChannelGUI}); err != nil {
			t.Fatal(err)
		}
		mustJSONEqual(t, readJSONMap(t, filepath.Join(cwd, ".tnt", "settings.json")), map[string]any{"language": "en"})
	})

	t.Run("dangling profile symlinks and yaml directories do not crash trust", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		if runtime.GOOS == "windows" {
			t.Skip("symlink creation requires privileges on Windows")
		}
		agents := filepath.Join(cwd, ".tnt", "agents")
		if err := os.MkdirAll(agents, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(cwd, "missing.yaml"), filepath.Join(agents, "evil.yaml")); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(agents, "dir.yaml"), 0o755); err != nil {
			t.Fatal(err)
		}
		if hash, ok := ProjectConfigHash(cwd); ok || hash != "" {
			t.Fatalf("hash = %q, %v", hash, ok)
		}
		if !IsProjectTrusted(cwd, globalDir) {
			t.Fatal("nothing to trust => trusted")
		}
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		service.Load()
		if err := os.WriteFile(filepath.Join(agents, "real.yaml"), []byte("name: real\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, ok := ProjectConfigHash(cwd); !ok {
			t.Fatal("real profile should hash")
		}
		if IsProjectTrusted(cwd, globalDir) {
			t.Fatal("should not be trusted")
		}
	})

	t.Run("defaultMode writes enum validated on every channel", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		for _, channel := range []SettingsWriteChannel{ChannelGUI, ChannelInternal} {
			if err := service.WriteValue("permissions.defaultMode", "AutoBad", &SettingsUpdateOptions{Channel: channel}); err == nil || !strings.Contains(err.Error(), "invalid permission mode") {
				t.Fatalf("AutoBad error = %v", err)
			}
			if err := service.WriteValue("defaultMode", "auto ", &SettingsUpdateOptions{Channel: channel}); err == nil || !strings.Contains(err.Error(), "invalid permission mode") {
				t.Fatalf("auto(space) error = %v", err)
			}
		}
		if err := service.WriteValue("permissions", map[string]any{"defaultMode": "nope"}, nil); err == nil || !strings.Contains(err.Error(), "invalid permission mode") {
			t.Fatalf("whole permissions error = %v", err)
		}
		if _, err := os.Stat(filepath.Join(globalDir, "settings.json")); err == nil {
			t.Fatal("no settings file should exist")
		}
		if err := service.WriteValue("permissions.defaultMode", "plan", &SettingsUpdateOptions{Channel: ChannelGUI}); err != nil {
			t.Fatal(err)
		}
		permissions, _ := asRecord(service.Get()["permissions"])
		mustJSONEqual(t, permissions["defaultMode"], "plan")
	})

	t.Run("JSON parse errors never embed file contents", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), []byte(`{"apiKey": sk-SECRETVALUE1234567890}`), 0o644); err != nil {
			t.Fatal(err)
		}
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		result := service.Load()
		if len(result.Errors) == 0 || !strings.Contains(result.Errors[0].Message, "invalid JSON") {
			t.Fatalf("errors = %v", result.Errors)
		}
		if strings.Contains(result.Errors[0].Message, "SECRETVALUE") {
			t.Fatal("error must not embed file contents")
		}
		encoded, _ := json.Marshal(result.Errors)
		if strings.Contains(string(encoded), "sk-") {
			t.Fatal("errors JSON must not contain api key text")
		}
	})
}

func TestModelSecretAndAddModelChannels(t *testing.T) {
	newEnv := func(t *testing.T) (root, homeDir, globalDir, cwd string) {
		t.Helper()
		root = t.TempDir()
		homeDir = filepath.Join(root, "home")
		globalDir = filepath.Join(homeDir, ".tnt")
		cwd = filepath.Join(root, "proj")
		if err := os.MkdirAll(globalDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(cwd, 0o755); err != nil {
			t.Fatal(err)
		}
		return
	}

	t.Run("commitModelSecret touches only target model", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		userFile := filepath.Join(globalDir, "settings.json")
		writeJSONFile(t, userFile, map[string]any{
			"futureKey": map[string]any{"keep": true},
			"models": []any{
				map[string]any{"name": "a", "provider": "p", "model": "a-1", "apiKey": "sk-a-plain"},
				map[string]any{"name": "b", "provider": "p", "model": "b-1", "apiKey": "sk-b-plain"},
			},
		})
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		preparedA, err := service.PrepareModelSecret("a")
		if err != nil {
			t.Fatal(err)
		}
		preparedB, err := service.PrepareModelSecret("b")
		if err != nil {
			t.Fatal(err)
		}
		if preparedA.SecretName != "model:a" || preparedB.SecretName != "model:b" {
			t.Fatalf("secret names = %q, %q", preparedA.SecretName, preparedB.SecretName)
		}
		if err := service.CommitModelSecret("a", preparedA.SecretName); err != nil {
			t.Fatal(err)
		}
		raw := readJSONMap(t, userFile)
		mustJSONEqual(t, raw["futureKey"], map[string]any{"keep": true})
		models, _ := anySliceOK(raw["models"])
		first, _ := asRecord(models[0])
		mustJSONEqual(t, first["apiKey"], map[string]any{"$secret": "model:a"})
		second, _ := asRecord(models[1])
		mustJSONEqual(t, second["apiKey"], "sk-b-plain")
	})

	t.Run("edits defining layer not merged view", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{
			"models": []any{map[string]any{"name": "user-model", "provider": "p", "apiKey": "sk-user"}},
		})
		projectFile := filepath.Join(cwd, ".tnt", "settings.json")
		writeJSONFile(t, projectFile, map[string]any{
			"models": []any{map[string]any{"name": "proj-model", "provider": "p", "model": "x"}},
		})
		if err := TrustProject(cwd, globalDir); err != nil {
			t.Fatal(err)
		}
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		prepared, err := service.PrepareModelSecret("proj-model")
		if err != nil {
			t.Fatal(err)
		}
		if prepared.Layer != WriteLayerProject {
			t.Fatalf("layer = %s", prepared.Layer)
		}
		if err := service.CommitModelSecret("proj-model", prepared.SecretName); err != nil {
			t.Fatal(err)
		}
		projectRaw := readJSONMap(t, projectFile)
		projectModels, _ := anySliceOK(projectRaw["models"])
		first, _ := asRecord(projectModels[0])
		mustJSONEqual(t, first["apiKey"], map[string]any{"$secret": "model:proj-model"})
		userRaw := readJSONMap(t, filepath.Join(globalDir, "settings.json"))
		userModels, _ := anySliceOK(userRaw["models"])
		if len(userModels) != 1 {
			t.Fatalf("user models = %d, want 1", len(userModels))
		}
	})

	t.Run("refuses readonly and missing models and malformed files", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		writeJSONFile(t, filepath.Join(homeDir, ".claude", "settings.json"), map[string]any{
			"models": []any{map[string]any{"name": "claude-model", "provider": "p"}},
		})
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if _, err := service.PrepareModelSecret("claude-model"); err == nil || !strings.Contains(err.Error(), "read-only") {
			t.Fatalf("readonly error = %v", err)
		}
		if _, err := service.PrepareModelSecret("nope"); err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("missing error = %v", err)
		}
		if err := os.WriteFile(filepath.Join(globalDir, "settings.json"), []byte("{ broken"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := service.PrepareModelSecret("claude-model"); err == nil || !strings.Contains(err.Error(), "malformed") {
			t.Fatalf("malformed error = %v", err)
		}
		content, _ := os.ReadFile(filepath.Join(globalDir, "settings.json"))
		if string(content) != "{ broken" {
			t.Fatalf("file changed: %q", content)
		}
	})

	t.Run("commitAddModel appends to user layer with $secret", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		userFile := filepath.Join(globalDir, "settings.json")
		writeJSONFile(t, userFile, map[string]any{
			"models": []any{map[string]any{"name": "old", "provider": "p", "apiKey": "sk-old-plain"}},
			"env":    map[string]any{"KEEP": "1"},
		})
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		contextLength := 128000
		prepared, err := service.PrepareAddModel(AddModelInput{
			Name:          "new model",
			Provider:      "deepseek",
			Model:         "deepseek-chat",
			APIBase:       "https://api.deepseek.com",
			ContextLength: &contextLength,
			Roles:         []string{"chat", "chat", "edit"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if prepared.SecretName != "model:new%20model" {
			t.Fatalf("secret name = %q", prepared.SecretName)
		}
		if err := service.CommitAddModel(AddModelInput{
			Name:          "new model",
			Provider:      "deepseek",
			Model:         "deepseek-chat",
			APIBase:       "https://api.deepseek.com",
			ContextLength: &contextLength,
			Roles:         []string{"chat", "edit"},
		}, prepared.SecretName); err != nil {
			t.Fatal(err)
		}
		raw := readJSONMap(t, userFile)
		mustJSONEqual(t, raw["env"], map[string]any{"KEEP": "1"})
		models, _ := anySliceOK(raw["models"])
		old, _ := asRecord(models[0])
		mustJSONEqual(t, old["apiKey"], "sk-old-plain")
		mustJSONEqual(t, models[1], map[string]any{
			"name":          "new model",
			"provider":      "deepseek",
			"model":         "deepseek-chat",
			"apiBase":       "https://api.deepseek.com",
			"contextLength": float64(128000),
			"roles":         []any{"chat", "edit"},
			"apiKey":        map[string]any{"$secret": "model:new%20model"},
		})
		encoded, _ := json.Marshal(raw)
		if strings.Contains(string(encoded), "sk-new") {
			t.Fatal("plaintext secret leaked")
		}
	})

	t.Run("prepareAddModel rejects duplicates and invalid fields", func(t *testing.T) {
		_, homeDir, globalDir, cwd := newEnv(t)
		writeJSONFile(t, filepath.Join(globalDir, "settings.json"), map[string]any{
			"models": []any{map[string]any{"name": "dup", "provider": "p"}},
		})
		service := NewSettingsService(SettingsServiceOptions{HomeDir: homeDir, GlobalDir: globalDir, Cwd: cwd})
		if _, err := service.PrepareAddModel(AddModelInput{Name: "dup", Provider: "p", Model: "m"}); err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Fatalf("dup error = %v", err)
		}
		if _, err := service.PrepareAddModel(AddModelInput{Name: "", Provider: "p", Model: "m"}); err == nil || !strings.Contains(err.Error(), "name is required") {
			t.Fatalf("empty name error = %v", err)
		}
		if _, err := service.PrepareAddModel(AddModelInput{Name: "x", Provider: "p", Model: "m", APIBase: "ftp://example.com"}); err == nil || !strings.Contains(err.Error(), "apiBase") {
			t.Fatalf("bad apiBase error = %v", err)
		}
		badLength := -1
		if _, err := service.PrepareAddModel(AddModelInput{Name: "x", Provider: "p", Model: "m", ContextLength: &badLength}); err == nil || !strings.Contains(err.Error(), "contextLength") {
			t.Fatalf("bad contextLength error = %v", err)
		}
		if _, err := service.PrepareAddModel(AddModelInput{Name: "x", Provider: "p", Model: "m", Roles: []string{"bogus"}}); err == nil || !strings.Contains(err.Error(), "unknown model role") {
			t.Fatalf("bad role error = %v", err)
		}
	})
}

func TestAdvisorSettingsAndCodeMode(t *testing.T) {
	t.Run("advisor validates mode and model per field", func(t *testing.T) {
		valid, validErrors := ValidateSettingsLayer(map[string]any{
			"advisor": map[string]any{"mode": "model", "model": "strong", "custom": 1},
		}, ScopeUser)
		if len(validErrors) != 0 {
			t.Fatalf("valid errors = %v", validErrors)
		}
		mustJSONEqual(t, valid["advisor"], map[string]any{"mode": "model", "model": "strong", "custom": 1})

		invalid, invalidErrors := ValidateSettingsLayer(map[string]any{
			"advisor": map[string]any{"mode": "role", "model": 42},
		}, ScopeUser)
		mustJSONEqual(t, invalid["advisor"], map[string]any{})
		mustJSONEqual(t, sortedStrings(errorKeys(invalidErrors)), []string{"advisor.mode", "advisor.model"})

		notObject, notObjectErrors := ValidateSettingsLayer(map[string]any{"advisor": "agent"}, ScopeUser)
		if _, exists := notObject["advisor"]; exists {
			t.Fatal("advisor should be dropped")
		}
		mustJSONEqual(t, errorKeys(notObjectErrors), []string{"advisor"})
	})
	t.Run("GUI advisor leaves only", func(t *testing.T) {
		for _, layer := range []SettingsWriteLayerName{WriteLayerUser, WriteLayerProject, WriteLayerLocal} {
			if !IsGuiWritableSettingsKey("advisor.mode", layer) || !IsGuiWritableSettingsKey("advisor.model", layer) {
				t.Fatalf("advisor leaves should be writable in %s", layer)
			}
		}
		if IsGuiWritableSettingsKey("advisor", WriteLayerUser) || IsGuiWritableSettingsKey("advisor.other", WriteLayerUser) {
			t.Fatal("advisor whole object or other leaf must not be writable")
		}
		if err := AssertSettingsWriteAllowed(SettingsWriteRequest{Key: "advisor.mode", Value: "agent", Layer: WriteLayerUser, Channel: ChannelGUI}); err != nil {
			t.Fatal(err)
		}
		if err := AssertSettingsWriteAllowed(SettingsWriteRequest{Key: "advisor.mode", Value: "role", Layer: WriteLayerUser, Channel: ChannelGUI}); err == nil || !strings.Contains(err.Error(), "invalid advisor mode") {
			t.Fatalf("bad advisor mode error = %v", err)
		}
		if err := AssertSettingsWriteAllowed(SettingsWriteRequest{Key: "advisor", Value: map[string]any{"mode": "agent"}, Layer: WriteLayerUser, Channel: ChannelGUI}); err == nil || !strings.Contains(err.Error(), "not writable from the GUI") {
			t.Fatalf("whole advisor error = %v", err)
		}
	})
	t.Run("codeMode is GUI-writable boolean", func(t *testing.T) {
		for _, layer := range []SettingsWriteLayerName{WriteLayerUser, WriteLayerProject, WriteLayerLocal} {
			if !IsGuiWritableSettingsKey("codeMode", layer) {
				t.Fatalf("codeMode should be writable in %s", layer)
			}
		}
		if err := AssertSettingsWriteAllowed(SettingsWriteRequest{Key: "codeMode", Value: true, Layer: WriteLayerUser, Channel: ChannelGUI}); err != nil {
			t.Fatal(err)
		}
		if err := AssertSettingsWriteAllowed(SettingsWriteRequest{Key: "codeMode", Value: "yes", Layer: WriteLayerUser, Channel: ChannelGUI}); err == nil || !strings.Contains(err.Error(), "must be a boolean") {
			t.Fatalf("non-boolean error = %v", err)
		}
	})
}

var _ = reflect.DeepEqual

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
