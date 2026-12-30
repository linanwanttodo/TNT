// /config 命令执行器测试：面板打开、列表、写入层、校验与密钥脱敏。
//
// 来源：core/settings/configCommand.vitest.ts
package settings

import (
	"strings"
	"testing"
)

type recordedWrite struct {
	key   string
	value any
	layer SettingsWriteLayerName
}

func configCommandPorts(settings map[string]any) (ConfigCommandPorts, *[]recordedWrite) {
	writes := []recordedWrite{}
	ports := ConfigCommandPorts{
		Load: func() ConfigCommandLoadResult {
			return ConfigCommandLoadResult{
				Settings: settings,
				Sources: map[string]ConfigCommandSource{
					"permissions.defaultMode": {Scope: "project"},
				},
			}
		},
		Write: func(key string, value any, layer SettingsWriteLayerName) error {
			writes = append(writes, recordedWrite{key: key, value: value, layer: layer})
			parts := strings.Split(key, ".")
			cursor := settings
			for _, part := range parts[:len(parts)-1] {
				next, ok := cursor[part].(map[string]any)
				if !ok {
					next = map[string]any{}
					cursor[part] = next
				}
				cursor = next
			}
			cursor[parts[len(parts)-1]] = value
			return nil
		},
	}
	return ports, &writes
}

func TestExecuteConfigCommand(t *testing.T) {
	newPorts := func() (ConfigCommandPorts, *[]recordedWrite) {
		return configCommandPorts(map[string]any{
			"language":    "zh-CN",
			"permissions": map[string]any{"defaultMode": "plan"},
		})
	}

	t.Run("no args opens panel", func(t *testing.T) {
		ports, _ := newPorts()
		result := ExecuteConfigCommand([]string{}, ports, false)
		if !result.OpenPanel {
			t.Fatal("expected openPanel")
		}
	})

	t.Run("list shows values with source layers", func(t *testing.T) {
		ports, _ := newPorts()
		output := ExecuteConfigCommand([]string{"list"}, ports, false).Output
		if !strings.Contains(output, "permissions.defaultMode = plan  [project]") {
			t.Fatalf("output missing defaultMode: %s", output)
		}
		if !strings.Contains(output, "language = zh-CN  [default]") {
			t.Fatalf("output missing language: %s", output)
		}
	})

	t.Run("set validates enums and writes chosen layer", func(t *testing.T) {
		ports, writes := newPorts()
		output := ExecuteConfigCommand([]string{"set", "permissions.defaultMode", "auto", "--layer", "local"}, ports, false).Output
		if !strings.Contains(output, "[local]") {
			t.Fatalf("output = %s", output)
		}
		if len(*writes) != 1 || (*writes)[0].key != "permissions.defaultMode" || (*writes)[0].value != "auto" || (*writes)[0].layer != "local" {
			t.Fatalf("writes = %+v", *writes)
		}
		bad := ExecuteConfigCommand([]string{"set", "permissions.defaultMode", "nope"}, ports, false).Output
		if !strings.Contains(bad, "expects one of") {
			t.Fatalf("bad output = %s", bad)
		}
	})

	t.Run("set parses booleans and numbers", func(t *testing.T) {
		ports, writes := newPorts()
		ExecuteConfigCommand([]string{"set", "ui.codeWrap", "off"}, ports, false)
		ExecuteConfigCommand([]string{"set", "ui.fontSize", "16"}, ports, false)
		if len(*writes) != 2 {
			t.Fatalf("writes = %+v", *writes)
		}
		if (*writes)[0].key != "ui.codeWrap" || (*writes)[0].value != false || (*writes)[0].layer != "user" {
			t.Fatalf("codeWrap write = %+v", (*writes)[0])
		}
		if (*writes)[1].key != "ui.fontSize" || (*writes)[1].value != float64(16) || (*writes)[1].layer != "user" {
			t.Fatalf("fontSize write = %+v", (*writes)[1])
		}
	})
}

func TestExecuteConfigCommandSecretRedaction(t *testing.T) {
	t.Run("get models/env never prints plaintext keys", func(t *testing.T) {
		settings := map[string]any{
			"models": []any{
				map[string]any{"name": "a", "provider": "p", "apiKey": "sk-plain-a"},
				map[string]any{"name": "b", "provider": "p", "apiKey": map[string]any{"$secret": "model:b"}},
				map[string]any{"name": "c", "provider": "p", "apiKey": map[string]any{"$env": "C_KEY"}},
			},
			"providers": map[string]any{"p": map[string]any{"apiKey": "sk-provider"}},
			"env":       map[string]any{"TOKEN": "env-secret", "EMPTY": ""},
		}
		ports := ConfigCommandPorts{
			Load:  func() ConfigCommandLoadResult { return ConfigCommandLoadResult{Settings: settings} },
			Write: func(string, any, SettingsWriteLayerName) error { return nil },
		}
		models := ExecuteConfigCommand([]string{"get", "models"}, ports, false).Output
		if strings.Contains(models, "sk-plain-a") || !strings.Contains(models, "********") || !strings.Contains(models, "$secret") || !strings.Contains(models, "$env") {
			t.Fatalf("models output = %s", models)
		}
		env := ExecuteConfigCommand([]string{"get", "env"}, ports, false).Output
		if strings.Contains(env, "env-secret") || !strings.Contains(env, `"TOKEN":"********"`) {
			t.Fatalf("env output = %s", env)
		}
		providers := ExecuteConfigCommand([]string{"get", "providers"}, ports, false).Output
		if strings.Contains(providers, "sk-provider") {
			t.Fatalf("providers output = %s", providers)
		}
		modelList, _ := anySliceOK(settings["models"])
		first, _ := asRecord(modelList[0])
		if first["apiKey"] != "sk-plain-a" {
			t.Fatalf("redaction mutated settings: %v", first["apiKey"])
		}
	})

	t.Run("get env.key dotted paths masked like whole env", func(t *testing.T) {
		settings := map[string]any{
			"env":         map[string]any{"MY_CUSTOM": "custom-secret", "EMPTY": ""},
			"mcpServers":  map[string]any{"x": map[string]any{"env": map[string]any{"PLAIN_NAME": "nested-secret"}}},
			"environment": "not-a-secret-table",
		}
		ports := ConfigCommandPorts{
			Load:  func() ConfigCommandLoadResult { return ConfigCommandLoadResult{Settings: settings} },
			Write: func(string, any, SettingsWriteLayerName) error { return nil },
		}
		dotted := ExecuteConfigCommand([]string{"get", "env.MY_CUSTOM"}, ports, false).Output
		if strings.Contains(dotted, "custom-secret") || !strings.Contains(dotted, "env.MY_CUSTOM = ********") {
			t.Fatalf("dotted output = %s", dotted)
		}
		nested := ExecuteConfigCommand([]string{"get", "mcpServers.x.env.PLAIN_NAME"}, ports, false).Output
		if strings.Contains(nested, "nested-secret") || !strings.Contains(nested, "********") {
			t.Fatalf("nested output = %s", nested)
		}
		wholeNested := ExecuteConfigCommand([]string{"get", "mcpServers"}, ports, false).Output
		if strings.Contains(wholeNested, "nested-secret") {
			t.Fatalf("whole nested output = %s", wholeNested)
		}
		similar := ExecuteConfigCommand([]string{"get", "environment"}, ports, false).Output
		if !strings.Contains(similar, "not-a-secret-table") {
			t.Fatalf("similar output = %s", similar)
		}
		empty := ExecuteConfigCommand([]string{"get", "env.EMPTY"}, ports, false).Output
		if !strings.Contains(empty, "env.EMPTY = ") {
			t.Fatalf("empty output = %s", empty)
		}
	})

	t.Run("ui.submitWithCtrlEnter default is true", func(t *testing.T) {
		ports := ConfigCommandPorts{
			Load:  func() ConfigCommandLoadResult { return ConfigCommandLoadResult{Settings: map[string]any{}} },
			Write: func(string, any, SettingsWriteLayerName) error { return nil },
		}
		output := ExecuteConfigCommand([]string{"get", "ui.submitWithCtrlEnter"}, ports, false).Output
		if !strings.Contains(output, "ui.submitWithCtrlEnter = true") {
			t.Fatalf("output = %s", output)
		}
	})
}
