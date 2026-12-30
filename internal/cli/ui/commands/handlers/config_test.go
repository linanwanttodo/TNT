// /config 命令测试：无参数打开面板、文本输出 localOnly，以及写入 language 时立即切换 locale。
//
// 来源：extensions/cli/src/ui/commands/handlers/config.test.ts
package handlers

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

func TestHandleConfigOpensPanelAndListsText(t *testing.T) {
	ports := settings.ConfigCommandPorts{
		Load: func() settings.ConfigCommandLoadResult {
			return settings.ConfigCommandLoadResult{
				Settings: map[string]any{"language": "en"},
				Sources:  map[string]settings.ConfigCommandSource{},
			}
		},
		Write: func(key string, value any, layer settings.SettingsWriteLayerName) error { return nil },
	}
	panel := HandleConfig(nil, ports)
	if !panel.OpenConfigSelector {
		t.Fatalf("expected openConfigSelector")
	}
	listed := HandleConfig([]string{"list"}, ports)
	if !listed.LocalOnly {
		t.Fatalf("expected localOnly")
	}
	if !strings.Contains(listed.Output, "language = en") {
		t.Fatalf("unexpected output: %q", listed.Output)
	}
}

func TestConfigCommandPortsAppliesLocaleImmediately(t *testing.T) {
	original := i18n.GetLocale()
	t.Cleanup(func() { i18n.SetLocale(original) })
	globalDir := t.TempDir()
	t.Setenv("TNT_GLOBAL_DIR", globalDir)
	t.Setenv("HOME", globalDir)

	i18n.SetLocale(i18n.LocaleEn)
	ports := ConfigCommandPorts()
	if err := ports.Write("language", "zh-CN", settings.WriteLayerUser); err != nil {
		t.Fatalf("write language: %v", err)
	}
	if i18n.GetLocale() != i18n.LocaleZhCN {
		t.Fatalf("expected zh-CN, got %s", i18n.GetLocale())
	}

	if err := ports.Write("language", "en", settings.WriteLayerUser); err != nil {
		t.Fatalf("write language: %v", err)
	}
	if i18n.GetLocale() != i18n.LocaleEn {
		t.Fatalf("expected en, got %s", i18n.GetLocale())
	}

	if err := ports.Write("context.contextWindow", 100000, settings.WriteLayerUser); err != nil {
		t.Fatalf("write contextWindow: %v", err)
	}
	if i18n.GetLocale() != i18n.LocaleEn {
		t.Fatalf("expected locale unchanged, got %s", i18n.GetLocale())
	}
}
