// TUI `/config` 面板：浏览常用设置及其来源层，回车切换枚举/布尔值或就地编辑
// 数字/字符串；写入通过共享执行器落到配置文件，并对 locale、主题、推理强度与
// 权限模式立即生效。
//
// 来源：extensions/cli/src/ui/ConfigSelector.tsx
package ui

import (
	"fmt"
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// configSelectorOption 是面板里的一行设置。
type configSelectorOption struct {
	field settings.CommonSettingField
	name  string
	value string
}

// ConfigSelectorOptions 是回调与执行器端口。
type ConfigSelectorOptions struct {
	OnCancel func()
	Ports    *settings.ConfigCommandPorts
	Columns  int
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

	editing   bool
	editField settings.CommonSettingField
	editValue string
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
		if value == nil && field.HasDefault {
			value = field.DefaultValue
		}
		source := "default"
		if info, ok := m.sources[field.Key]; ok && info.Scope != "" {
			source = info.Scope
		}
		label := field.Label
		if m.zh {
			label = field.LabelZh
		}
		options = append(options, configSelectorOption{
			field: field,
			name:  label,
			value: fmt.Sprintf("%s  [%s]", settings.FormatSettingValue(value), source),
		})
	}
	m.options = options
	if m.selectedIndex >= len(options) {
		m.selectedIndex = maxInt(0, len(options)-1)
	}
}

func (m *ConfigSelectorModel) Init() tea.Cmd { return nil }

// applySideEffect 把配置写入同步到运行中的服务与界面。
func (m *ConfigSelectorModel) applySideEffect(key string, value any) {
	switch key {
	case "reasoningEffort":
		if text, ok := value.(string); ok {
			if depth := session.ParseReasoningDepth(text); depth != nil {
				session.SetReasoningOverride(depth)
			}
		}
	case "permissions.defaultMode":
		if text, ok := value.(string); ok && services.Services.ToolPermissions != nil {
			if normalized := permissions.NormalizePermissionMode(text); normalized != nil {
				services.Services.ToolPermissions.SwitchMode(*normalized)
			}
		}
	case "ui.theme":
		SetThemePreview("")
	}
}

// Update 处理导航、切换、编辑与取消。
func (m *ConfigSelectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	if m.editing {
		return m.updateEditing(key)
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
		if current == nil && option.field.HasDefault {
			current = option.field.DefaultValue
		}
		next := settings.CycleSettingValue(option.field, current)
		if next == nil {
			m.editing = true
			m.editField = option.field
			m.editValue = ""
			return m, nil
		}
		m.saveSetting(option.field.Key, fmt.Sprint(next))
	}
	return m, nil
}

func (m *ConfigSelectorModel) updateEditing(key uiKey) (tea.Model, tea.Cmd) {
	switch {
	case key.escape || (key.ctrl && key.input == "c"):
		m.editing = false
		m.editValue = ""
	case key.returnKey:
		trimmed := strings.TrimSpace(m.editValue)
		if trimmed == "" {
			m.editing = false
			return m, nil
		}
		m.saveSetting(m.editField.Key, trimmed)
		m.editing = false
	case key.backspace || key.del:
		runes := []rune(m.editValue)
		if len(runes) > 0 {
			m.editValue = string(runes[:len(runes)-1])
		}
	case !key.ctrl && !key.meta && key.input != "":
		m.editValue += key.input
	}
	return m, nil
}

func (m *ConfigSelectorModel) saveSetting(key, raw string) {
	wrote := false
	ports := m.ports
	write := ports.Write
	ports.Write = func(k string, v any, layer settings.SettingsWriteLayerName) error {
		wrote = true
		return write(k, v, layer)
	}
	result := settings.ExecuteConfigCommand([]string{"set", key, raw}, ports, m.zh)
	if !wrote {
		m.notice = result.Output
		return
	}
	m.revision++
	m.reload()
	m.applySideEffect(key, settings.SettingsValueAt(m.settings, key))
	m.notice = result.Output
}

// View 渲染设置列表与最近一次操作提示。
func (m *ConfigSelectorModel) View() tea.View { return tea.NewView(m.render()) }

func (m *ConfigSelectorModel) render() string {
	th := tuiBaseTheme()
	columns := m.opts.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	body := make([]string, 0, len(m.options)+4)
	for index, option := range m.options {
		isSelected := index == m.selectedIndex
		prefix := "  "
		color := th.Text.Primary
		valueColor := th.Text.Secondary
		if isSelected {
			prefix = "> "
			color = th.Accent
			valueColor = th.Text.Primary
		}
		body = append(body, tuiStyle(prefix+padRightDisplay(option.name, 28), color, isSelected, false, false)+
			" "+tuiStyle(option.value, valueColor, false, false, false))
	}
	if m.editing {
		body = append(body,
			"",
			ScreenTitle(i18n.T("config.selector.editTitle", nil)),
			ScreenValue("> "+m.editValue+"_"),
		)
	}
	if m.notice != "" {
		body = append(body, "", ScreenSuccess(m.notice))
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("config.selector.title", nil),
		Body:    body,
		Footer:  i18n.T("selector.navigateHint", nil),
		Columns: columns,
	}), "\n")
}
