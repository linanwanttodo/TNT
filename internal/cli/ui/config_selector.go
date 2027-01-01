// TUI `/config` 面板：浏览常用设置及其来源层，回车通过共享执行器切换枚举/布尔值；
// 数字/字符串字段只读显示，提示用 `/config set` 编辑。
//
// 来源：extensions/cli/src/ui/ConfigSelector.tsx
package ui

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// configSelectorOption 是面板里的一行设置。
type configSelectorOption struct {
	field settings.CommonSettingField
	name  string
}

// ConfigSelectorOptions 是回调与执行器端口。
type ConfigSelectorOptions struct {
	OnCancel func()
	Ports    *settings.ConfigCommandPorts
}

// ConfigSelectorModel 是配置面板的 Bubble Tea 模型。
type ConfigSelectorModel struct {
	opts          ConfigSelectorOptions
	ports         settings.ConfigCommandPorts
	zh            bool
	selectedIndex int
	revision      int
	notice        string
	settings      map[string]any
	sources       map[string]settings.ConfigCommandSource
	options       []configSelectorOption
}

// DefaultConfigCommandPorts 对应 handlers/config.ts 的 configCommandPorts()。
func DefaultConfigCommandPorts() settings.ConfigCommandPorts {
	return settings.ConfigCommandPorts{
		Load: func() settings.ConfigCommandLoadResult {
			cwd, _ := os.Getwd()
			loaded, sources, _ := coreconfig.LoadSettingsWithSources(cwd)
			converted := make(map[string]settings.ConfigCommandSource, len(sources))
			for key, entry := range sources {
				scope, _ := entry["scope"].(string)
				converted[key] = settings.ConfigCommandSource{Scope: scope}
			}
			return settings.ConfigCommandLoadResult{Settings: map[string]any(loaded), Sources: converted}
		},
		Write: func(key string, value any, layer settings.SettingsWriteLayerName) error {
			cwd, _ := os.Getwd()
			if err := coreconfig.WriteSettingValue(key, value, string(layer), cwd); err != nil {
				return err
			}
			// language 变更要立即生效，和 /language 一致。
			if key == "language" {
				if text, ok := value.(string); ok {
					for _, locale := range i18n.Locales {
						if strings.EqualFold(string(locale), text) {
							i18n.SetLocale(locale)
							break
						}
					}
				}
			}
			return nil
		},
	}
}

// NewConfigSelectorModel 创建配置面板模型。
func NewConfigSelectorModel(opts ConfigSelectorOptions) *ConfigSelectorModel {
	model := &ConfigSelectorModel{
		opts: opts,
		zh:   i18n.GetLocale() == i18n.LocaleZhCN,
	}
	if opts.Ports != nil && opts.Ports.Load != nil {
		model.ports = *opts.Ports
		if model.ports.Write == nil {
			model.ports.Write = DefaultConfigCommandPorts().Write
		}
	} else {
		model.ports = DefaultConfigCommandPorts()
	}
	model.reload()
	return model
}

func (m *ConfigSelectorModel) reload() {
	if m.ports.Load == nil {
		m.settings = map[string]any{}
		m.sources = map[string]settings.ConfigCommandSource{}
	} else {
		loaded := m.ports.Load()
		m.settings = loaded.Settings
		m.sources = loaded.Sources
	}
	if m.settings == nil {
		m.settings = map[string]any{}
	}
	options := make([]configSelectorOption, 0, len(settings.COMMON_SETTING_FIELDS))
	for _, field := range settings.COMMON_SETTING_FIELDS {
		value := settings.SettingsValueAt(m.settings, field.Key)
		if value == nil {
			value = field.DefaultValue
		}
		source := "default"
		if info, ok := m.sources[field.Key]; ok && info.Scope != "" {
			source = info.Scope
		}
		cyclable := field.Type == "enum" || field.Type == "boolean"
		label := field.Label
		if m.zh {
			label = field.LabelZh
		}
		name := fmt.Sprintf("%s  %s  [%s]", label, settings.FormatSettingValue(value), source)
		if !cyclable {
			name += i18n.T("config.selector.readonly", nil)
		}
		options = append(options, configSelectorOption{field: field, name: name})
	}
	m.options = options
}

func (m *ConfigSelectorModel) Init() tea.Cmd { return nil }

// Update 处理导航、切换与取消。
func (m *ConfigSelectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	if key.escape || (key.ctrl && key.input == "c") {
		if m.opts.OnCancel != nil {
			m.opts.OnCancel()
		}
		return m, nil
	}
	if key.up {
		if m.selectedIndex > 0 {
			m.selectedIndex--
		} else if len(m.options) > 0 {
			m.selectedIndex = len(m.options) - 1
		}
		return m, nil
	}
	if key.down {
		if m.selectedIndex < len(m.options)-1 {
			m.selectedIndex++
		} else {
			m.selectedIndex = 0
		}
		return m, nil
	}
	if key.returnKey && m.selectedIndex >= 0 && m.selectedIndex < len(m.options) {
		option := m.options[m.selectedIndex]
		current := settings.SettingsValueAt(m.settings, option.field.Key)
		if current == nil {
			current = option.field.DefaultValue
		}
		next := settings.CycleSettingValue(option.field, current)
		if next == nil {
			m.notice = i18n.T("config.selector.editHint", map[string]any{"key": option.field.Key})
			return m, nil
		}
		result := settings.ExecuteConfigCommand([]string{"set", option.field.Key, fmt.Sprint(next)}, m.ports, m.zh)
		m.notice = result.Output
		m.revision++
		m.reload()
	}
	return m, nil
}

// View 渲染设置列表与最近一次操作提示。
func (m *ConfigSelectorModel) View() tea.View { return tea.NewView(m.render()) }

func (m *ConfigSelectorModel) render() string {
	theme := uiDefaultTheme
	lines := []string{uiStyle(i18n.T("config.selector.title", nil), theme.Accent, "", true, false, false, false, false)}
	for index, option := range m.options {
		isSelected := index == m.selectedIndex
		prefix := "  "
		color := theme.TextPrimary
		if isSelected {
			prefix = "> "
			color = theme.Accent
		}
		lines = append(lines, uiStyle(prefix+option.name, color, "", isSelected, false, false, false, false))
	}
	if m.notice != "" {
		lines = append(lines, uiStyle(m.notice, "", "", false, false, false, false, true))
	}
	return strings.Join(lines, "\n")
}
