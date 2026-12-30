// 测试插件变量深度替换：Windows 路径与键名替换、不影响其余结构。
//
// 来源：core/plugins/manifestSubstitution.vitest.ts
package plugins

import (
	"encoding/json"
	"reflect"
	"testing"
)

func manifestSubTestPluginAt(path string) LoadedPlugin {
	return LoadedPlugin{
		ID:       "acme/demo",
		Name:     "demo",
		Path:     path,
		Manifest: PluginManifest{Name: "demo"},
	}
}

func TestSubstitutingPluginRootInNestedConfig(t *testing.T) {
	t.Run("keeps a Windows root intact through arrays and objects", func(t *testing.T) {
		plugin := manifestSubTestPluginAt(`C:\Users\runner\plugins\acme\demo`)
		input := map[string]any{
			"command": "node",
			"args":    []any{"${CLAUDE_PLUGIN_ROOT}/server.js", "--stdio"},
			"env":     map[string]any{"ROOT": "${CLAUDE_PLUGIN_ROOT}"},
		}
		substituted, ok := SubstitutePluginVariablesDeep(input, plugin).(map[string]any)
		if !ok {
			t.Fatalf("expected map result")
		}
		args := substituted["args"].([]any)
		wantArgs := []any{`C:\Users\runner\plugins\acme\demo/server.js`, "--stdio"}
		if !reflect.DeepEqual(args, wantArgs) {
			t.Fatalf("args = %#v, want %#v", args, wantArgs)
		}
		env := substituted["env"].(map[string]any)
		if env["ROOT"] != `C:\Users\runner\plugins\acme\demo` {
			t.Fatalf("env.ROOT = %#v", env["ROOT"])
		}
		encoded, err := json.Marshal(substituted)
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		var roundTripped map[string]any
		if err := json.Unmarshal(encoded, &roundTripped); err != nil {
			t.Fatalf("unmarshal: %v", err)
		}
		if !reflect.DeepEqual(roundTripped, substituted) {
			t.Fatalf("round trip mismatch: %#v vs %#v", roundTripped, substituted)
		}
	})

	t.Run("substitutes inside a key as well as a value", func(t *testing.T) {
		input := map[string]any{"${CLAUDE_PLUGIN_ROOT}/docs": map[string]any{"url": "https://example.test"}}
		substituted := SubstitutePluginVariablesDeep(input, manifestSubTestPluginAt("/opt/plugin")).(map[string]any)
		if _, ok := substituted["/opt/plugin/docs"]; !ok {
			t.Fatalf("expected substituted key, got %#v", substituted)
		}
	})

	t.Run("leaves the rest of the structure alone", func(t *testing.T) {
		input := map[string]any{"timeout": 30, "enabled": true, "headers": nil, "list": []any{1, 2}}
		substituted := SubstitutePluginVariablesDeep(input, manifestSubTestPluginAt("/opt/plugin"))
		want := map[string]any{"timeout": 30, "enabled": true, "headers": nil, "list": []any{1, 2}}
		if !reflect.DeepEqual(substituted, want) {
			t.Fatalf("substituted = %#v, want %#v", substituted, want)
		}
	})
}
