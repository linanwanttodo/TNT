// 模型选择器：列表顶部固定“添加模型”，其余为可用聊天模型（显示 provider 与上下文窗口），
// 支持上下选择、回车触发回调、Esc 取消。
//
// 来源：extensions/cli/src/ui/ModelSelector.tsx
package ui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

const modelSelectorAddID = "__add__"

// ModelOption 是模型列表的一项。
type ModelOption struct {
	ID            string
	Name          string
	DisplaySuffix string
	Index         int
	Provider      string
	ContextLength *int
}

// ModelProvider 抽象 ModelService 的读取接口，测试可注入假实现。
type ModelProvider interface {
	GetAvailableChatModels() []coreservices.ChatModelInfo
	GetCurrentModelIndex() int
	GetModelContextWindow(index int) *int
}

// ModelSelectorOptions 是回调与数据源。
type ModelSelectorOptions struct {
	OnSelect func(option ModelOption)
	OnAdd    func()
	OnCancel func()
	Provider ModelProvider
	// Columns 是终端列宽，全屏边框按它铺满。
	Columns int
}

// ModelSelectorModel 是模型选择器的 Bubble Tea 模型。
type ModelSelectorModel struct {
	opts              ModelSelectorOptions
	models            []ModelOption
	options           []ModelOption
	selectedIndex     int
	currentModelIndex int
	loading           bool
	errMessage        string
	loadingMessage    string
	notice            string
}

func uiFormatTokens(count int) string {
	if count < 1000 {
		return strconv.Itoa(count)
	}
	if count < 10000 {
		return fmt.Sprintf("%.1fk", float64(count)/1000)
	}
	if count < 1000000 {
		return fmt.Sprintf("%dk", int(float64(count)/1000+0.5))
	}
	if count < 10000000 {
		return fmt.Sprintf("%.1fM", float64(count)/1000000)
	}
	return fmt.Sprintf("%dM", int(float64(count)/1000000+0.5))
}

// NewModelSelectorModel 创建模型并同步加载模型列表（TS 的 useEffect）。
func NewModelSelectorModel(opts ModelSelectorOptions) *ModelSelectorModel {
	model := &ModelSelectorModel{
		opts:           opts,
		loading:        true,
		loadingMessage: i18n.T("models.loading", nil),
	}
	model.load()
	return model
}

func (m *ModelSelectorModel) load() {
	provider := m.opts.Provider
	if provider == nil {
		m.loading = false
		m.notice = i18n.T("models.none", nil)
		m.options = m.buildOptions(nil)
		return
	}
	defer func() { m.loading = false }()
	available := provider.GetAvailableChatModels()
	currentIndex := provider.GetCurrentModelIndex()
	m.currentModelIndex = currentIndex
	options := make([]ModelOption, 0, len(available))
	for _, info := range available {
		var contextLength *int
		if provider != nil {
			contextLength = provider.GetModelContextWindow(info.Index)
		}
		suffix := make([]string, 0, 2)
		if info.Provider != "" {
			suffix = append(suffix, info.Provider)
		}
		if contextLength != nil && *contextLength != 0 {
			suffix = append(suffix, uiFormatTokens(*contextLength)+" context")
		}
		displaySuffix := ""
		if len(suffix) > 0 {
			displaySuffix = "  (" + strings.Join(suffix, " · ") + ")"
		}
		options = append(options, ModelOption{
			ID:            fmt.Sprintf("%s-%s-%d", info.Provider, info.Name, info.Index),
			Name:          info.Name,
			DisplaySuffix: displaySuffix,
			Index:         info.Index,
			Provider:      info.Provider,
			ContextLength: contextLength,
		})
	}
	m.models = options
	currentPosition := -1
	for i, option := range options {
		if option.Index == currentIndex {
			currentPosition = i
			break
		}
	}
	if currentPosition >= 0 {
		m.selectedIndex = currentPosition + 1
	} else {
		m.selectedIndex = 0
	}
	m.options = m.buildOptions(options)
	if len(options) == 0 {
		m.notice = i18n.T("models.none", nil)
	}
}

func (m *ModelSelectorModel) buildOptions(models []ModelOption) []ModelOption {
	options := make([]ModelOption, 0, len(models)+1)
	options = append(options, ModelOption{
		ID:    modelSelectorAddID,
		Name:  i18n.T("models.add", nil),
		Index: -1,
	})
	options = append(options, models...)
	return options
}

func (m *ModelSelectorModel) Init() tea.Cmd { return nil }

// Update 处理导航、选择与取消。
func (m *ModelSelectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
		}
		return m, nil
	}
	if key.down {
		if m.selectedIndex < len(m.options)-1 {
			m.selectedIndex++
		}
		return m, nil
	}
	if key.returnKey {
		if m.selectedIndex >= 0 && m.selectedIndex < len(m.options) {
			option := m.options[m.selectedIndex]
			if option.ID == modelSelectorAddID {
				if m.opts.OnAdd != nil {
					m.opts.OnAdd()
				}
			} else if m.opts.OnSelect != nil {
				m.opts.OnSelect(option)
			}
		}
	}
	return m, nil
}

// View 渲染标题、提示与选项列表。
func (m *ModelSelectorModel) View() tea.View { return tea.NewView(m.render()) }

func (m *ModelSelectorModel) render() string {
	theme := currentUIThemeTokens()
	lines := []string{}
	if m.loading {
		lines = append(lines, uiStyle(m.loadingMessage, theme.TextSecondary, "", false, false, false, false, true))
	}
	if m.errMessage != "" {
		lines = append(lines, uiStyle(m.errMessage, theme.StatusError, "", false, false, false, false, false))
	}
	if m.notice != "" {
		lines = append(lines, uiStyle(m.notice, theme.TextSecondary, "", false, false, false, false, true))
	}
	if !m.loading {
		for index, option := range m.options {
			isSelected := index == m.selectedIndex
			prefix := "  "
			color := theme.TextPrimary
			if isSelected {
				prefix = "> "
				color = theme.Accent
			}
			lines = append(lines, uiStyle(prefix+option.Name+option.DisplaySuffix, color, "", isSelected, false, false, false, false))
		}
	}
	columns := m.opts.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("models.title", nil),
		Body:    lines,
		Footer:  i18n.T("selector.navigateHint", nil),
		Columns: columns,
	}), "\n")
}
