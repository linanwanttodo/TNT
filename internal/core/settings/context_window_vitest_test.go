// 上下文窗口边界校验、GUI 写入策略、设置加载注册与 /config 测试。
//
// 来源：core/settings/contextWindow.vitest.ts
package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestContextWindowValueError(t *testing.T) {
	t.Run("accepts integers inside range", func(t *testing.T) {
		if ContextWindowValueError(200_000) != "" {
			t.Fatal("200000 should be valid")
		}
		if ContextWindowValueError(MIN_CONTEXT_WINDOW_TOKENS) != "" {
			t.Fatal("min should be valid")
		}
		if ContextWindowValueError(MAX_CONTEXT_WINDOW_TOKENS) != "" {
			t.Fatal("max should be valid")
		}
	})
	t.Run("rejects zero negative fractional huge and non-number", func(t *testing.T) {
		for _, value := range []any{0, -1, 1.5, 10_000_001, "200000", nil, map[string]any{}} {
			message := ContextWindowValueError(value)
			if message == "" || !strings.Contains(message, "must be an integer between") {
				t.Fatalf("value %v message = %q", value, message)
			}
		}
	})
}

func TestContextWindowSettingsValidation(t *testing.T) {
	t.Run("keeps valid window and reports invalid ones", func(t *testing.T) {
		settings, errors := ValidateSettingsLayer(map[string]any{
			"context": map[string]any{"contextWindow": 1_000_000},
		}, ScopeUser)
		contextRecord, _ := asRecord(settings["context"])
		mustJSONEqual(t, contextRecord["contextWindow"], 1_000_000)
		if len(errors) != 0 {
			t.Fatalf("errors = %v", errors)
		}
		bad, badErrors := ValidateSettingsLayer(map[string]any{
			"context": map[string]any{"contextWindow": 0},
			"models": []any{
				map[string]any{"name": "m", "provider": "openai", "model": "x", "contextLength": "big"},
			},
		}, ScopeUser)
		badContext, _ := asRecord(bad["context"])
		if _, exists := badContext["contextWindow"]; exists {
			t.Fatal("invalid contextWindow should be dropped")
		}
		models, _ := anySliceOK(bad["models"])
		first, _ := asRecord(models[0])
		if _, exists := first["contextLength"]; exists {
			t.Fatal("invalid contextLength should be dropped")
		}
		if !hasErrorContaining(badErrors, "context.contextWindow", "must be an integer between") {
			t.Fatalf("missing context error: %v", badErrors)
		}
		if !hasErrorContaining(badErrors, "models[m].contextLength", "must be an integer between") {
			t.Fatalf("missing model error: %v", badErrors)
		}
	})

	t.Run("is writable from GUI with validated range", func(t *testing.T) {
		if !IsGuiWritableSettingsKey("context.contextWindow", WriteLayerUser) || !IsGuiWritableSettingsKey("context.contextWindow", WriteLayerProject) {
			t.Fatal("contextWindow should be GUI writable")
		}
		if IsGuiWritableSettingsKey("context.compactRatio", WriteLayerUser) {
			t.Fatal("compactRatio should not be GUI writable")
		}
		if err := AssertSettingsWriteAllowed(SettingsWriteRequest{Key: "context.contextWindow", Value: 1_000_000, Layer: WriteLayerUser, Channel: ChannelGUI}); err != nil {
			t.Fatal(err)
		}
		err := AssertSettingsWriteAllowed(SettingsWriteRequest{Key: "context.contextWindow", Value: 0, Layer: WriteLayerUser, Channel: ChannelGUI})
		if err == nil || !strings.Contains(err.Error(), "context.contextWindow must be an integer between") {
			t.Fatalf("invalid window error = %v", err)
		}
	})
}

func TestContextWindowRegistrationAndConfig(t *testing.T) {
	t.Cleanup(func() { SetGlobalContextWindow(nil) })

	t.Run("registers merged window when settings load", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"context":{"contextWindow":777777}}`), 0o644); err != nil {
			t.Fatal(err)
		}
		NewSettingsService(SettingsServiceOptions{GlobalDir: dir, Cwd: dir}).Load()
		value, ok := GetGlobalContextWindow()
		if !ok || value != 777_777 {
			t.Fatalf("global window = %d, %v", value, ok)
		}
	})

	t.Run("lists sets and validates through /config", func(t *testing.T) {
		settings := map[string]any{}
		writes := []recordedWrite{}
		ports := ConfigCommandPorts{
			Load: func() ConfigCommandLoadResult { return ConfigCommandLoadResult{Settings: settings} },
			Write: func(key string, value any, layer SettingsWriteLayerName) error {
				writes = append(writes, recordedWrite{key: key, value: value, layer: layer})
				settings[key] = value
				return nil
			},
		}
		listed := ExecuteConfigCommand([]string{"list"}, ports, false).Output
		if !strings.Contains(listed, "context.contextWindow") {
			t.Fatalf("list output = %s", listed)
		}
		set := ExecuteConfigCommand([]string{"set", "context.contextWindow", "500000"}, ports, false).Output
		if !strings.Contains(set, "context.contextWindow = 500000") {
			t.Fatalf("set output = %s", set)
		}
		if len(writes) != 1 || writes[0].key != "context.contextWindow" || writes[0].value != float64(500_000) || writes[0].layer != WriteLayerUser {
			t.Fatalf("writes = %+v", writes)
		}
		bad := ExecuteConfigCommand([]string{"set", "context.contextWindow", "-5"}, ports, false).Output
		if !strings.Contains(bad, "must be an integer between") {
			t.Fatalf("bad output = %s", bad)
		}
		if len(writes) != 1 {
			t.Fatalf("invalid value must not write: %+v", writes)
		}
	})
}
