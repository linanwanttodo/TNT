// 配置面板测试：枚举循环写回、数字就地编辑写回与取消关闭。
package ui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/settings"
)

func TestConfigSelectorCyclesAndEditsSettings(t *testing.T) {
	values := map[string]any{
		"permissions": map[string]any{"defaultMode": "auto"},
		"ui":          map[string]any{"fontSize": float64(14)},
	}
	ports := settings.ConfigCommandPorts{
		Load: func() settings.ConfigCommandLoadResult {
			return settings.ConfigCommandLoadResult{Settings: values, Sources: map[string]settings.ConfigCommandSource{}}
		},
		Write: func(key string, value any, layer settings.SettingsWriteLayerName) error {
			parts := splitDot(key)
			cursor := values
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
	model := NewConfigSelectorModel(ConfigSelectorOptions{Ports: &ports, Columns: 100})

	// 默认权限模式：Enter 循环到下一个枚举值并写回。
	model.selectedIndex = 0
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := values["permissions"].(map[string]any)["defaultMode"]; got != "dontAsk" {
		t.Fatalf("defaultMode = %v, want dontAsk", got)
	}

	// 字号：Enter 进入编辑，输入 18 后写回。
	for i, option := range model.options {
		if option.field.Key == "ui.fontSize" {
			model.selectedIndex = i
		}
	}
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if !model.editing {
		t.Fatalf("expected editing mode for number field")
	}
	model.Update(tea.KeyPressMsg{Code: '1', Text: "1"})
	model.Update(tea.KeyPressMsg{Code: '8', Text: "8"})
	model.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := values["ui"].(map[string]any)["fontSize"]; got != float64(18) {
		t.Fatalf("fontSize = %v, want 18", got)
	}

	cancelled := false
	model.opts.OnCancel = func() { cancelled = true }
	model.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !cancelled {
		t.Fatalf("escape did not cancel")
	}
}

func splitDot(key string) []string {
	parts := []string{}
	start := 0
	for i := 0; i < len(key); i++ {
		if key[i] == '.' {
			parts = append(parts, key[start:i])
			start = i + 1
		}
	}
	return append(parts, key[start:])
}
