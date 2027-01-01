// 模型选择器：全屏圆角框，顶部可输入过滤，第二行键位提示，第三行厂商页签，
// 列表右侧对齐厂商并在当前项加 ←current；下方是思考档位与底部状态行。
//
// 来源：extensions/cli/src/ui/ModelSelector.tsx
package ui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

const modelSelectorAddID = "__add__"

const modelCurrentLabel = "←current"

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
	OnSelect        func(option ModelOption)
	OnSelectSession func(option ModelOption)
	OnAdd           func()
	OnCancel        func()
	Provider        ModelProvider
	// Columns 是终端列宽，全屏边框按它铺满。
	Columns int
	// CurrentEffort 是当前 effort 档位，仅用于底部状态行显示。
	CurrentEffort session.ReasoningDepth
	// InitialSelection 是打开时要高亮的模型名（从添加模型向导返回时用）。
	InitialSelection string
}

type modelHitKind int

const (
	hitModelNone modelHitKind = iota
	hitModelTab
	hitModelRow
)

type modelSpan struct {
	start int
	end   int
	index int
}

type modelHit struct {
	kind  modelHitKind
	index int
	spans []modelSpan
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

	query            string
	initialSelection string
	tabs             []string
	tabLabels        []string
	activeTab        int
	hits             map[int]modelHit
	lastClickRow     int
	lastClickAt      time.Time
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
		opts:             opts,
		loading:          true,
		loadingMessage:   i18n.T("models.loading", nil),
		initialSelection: opts.InitialSelection,
		hits:             map[int]modelHit{},
	}
	model.load()
	return model
}

func (m *ModelSelectorModel) load() {
	provider := m.opts.Provider
	if provider == nil {
		m.loading = false
		m.notice = i18n.T("models.none", nil)
		m.rebuildOptions()
		return
	}
	defer func() { m.loading = false }()
	available := provider.GetAvailableChatModels()
	currentIndex := provider.GetCurrentModelIndex()
	m.currentModelIndex = currentIndex
	options := make([]ModelOption, 0, len(available))
	for _, info := range available {
		options = append(options, ModelOption{
			ID:            fmt.Sprintf("%s-%s-%d", info.Provider, info.Name, info.Index),
			Name:          info.Name,
			Index:         info.Index,
			Provider:      info.Provider,
			ContextLength: provider.GetModelContextWindow(info.Index),
		})
	}
	m.models = options
	m.rebuildTabs()
	m.rebuildOptions()
	if m.initialSelection != "" {
		for index, option := range m.options {
			if option.ID != modelSelectorAddID && option.Name == m.initialSelection {
				m.selectedIndex = index
				break
			}
		}
		m.initialSelection = ""
	}
	if len(available) == 0 {
		m.notice = i18n.T("models.none", nil)
	}
}

func (m *ModelSelectorModel) rebuildTabs() {
	m.tabs = []string{""}
	m.tabLabels = []string{"All"}
	seen := map[string]bool{}
	for _, option := range m.models {
		if option.Provider == "" || seen[option.Provider] {
			continue
		}
		seen[option.Provider] = true
		m.tabs = append(m.tabs, option.Provider)
		m.tabLabels = append(m.tabLabels, option.Provider)
	}
	m.tabs = append(m.tabs, modelSelectorAddID)
	m.tabLabels = append(m.tabLabels, i18n.T("models.addTab", nil))
	if m.activeTab >= len(m.tabs) {
		m.activeTab = 0
	}
}

func (m *ModelSelectorModel) matchesTab(option ModelOption) bool {
	if m.activeTab <= 0 || m.activeTab >= len(m.tabs) {
		return true
	}
	return option.Provider == m.tabs[m.activeTab]
}

func (m *ModelSelectorModel) addTabActive() bool {
	return len(m.tabs) > 1 && m.activeTab == len(m.tabs)-1
}

func (m *ModelSelectorModel) matchesQuery(text string) bool {
	if m.query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(m.query))
}

func (m *ModelSelectorModel) rebuildOptions() {
	options := make([]ModelOption, 0, len(m.models)+1)
	addName := i18n.T("models.add", nil)
	if (m.addTabActive() || len(m.models) == 0) && m.matchesQuery(addName) {
		options = append(options, ModelOption{ID: modelSelectorAddID, Name: addName, Index: -1})
	}
	for _, option := range m.models {
		if !m.matchesTab(option) {
			continue
		}
		if !m.matchesQuery(option.Name + " " + option.Provider) {
			continue
		}
		options = append(options, option)
	}
	m.options = options
	selected := -1
	for index, option := range options {
		if option.ID != modelSelectorAddID && option.Index == m.currentModelIndex {
			selected = index
			break
		}
	}
	if selected >= 0 {
		m.selectedIndex = selected
	} else if m.selectedIndex >= len(options) {
		m.selectedIndex = maxInt(0, len(options)-1)
	} else if m.selectedIndex < 0 {
		m.selectedIndex = 0
	}
}

func (m *ModelSelectorModel) Init() tea.Cmd { return nil }

func (m *ModelSelectorModel) applySelected(sessionOnly bool) {
	if m.selectedIndex < 0 || m.selectedIndex >= len(m.options) {
		return
	}
	option := m.options[m.selectedIndex]
	if option.ID == modelSelectorAddID {
		if m.opts.OnAdd != nil {
			m.opts.OnAdd()
		}
		return
	}
	if sessionOnly && m.opts.OnSelectSession != nil {
		m.opts.OnSelectSession(option)
		return
	}
	if m.opts.OnSelect != nil {
		m.opts.OnSelect(option)
	}
}

// Update 处理搜索输入、导航、选择与取消。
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
	if key.meta && strings.EqualFold(key.input, "s") {
		m.applySelected(true)
		return m, nil
	}
	if key.tab {
		if len(m.tabs) > 0 {
			delta := 1
			if key.shift {
				delta = len(m.tabs) - 1
			}
			m.activeTab = (m.activeTab + delta) % len(m.tabs)
			m.rebuildOptions()
		}
		return m, nil
	}
	if key.left || key.right {
		if len(m.tabs) > 0 {
			delta := 1
			if key.left {
				delta = len(m.tabs) - 1
			}
			m.activeTab = (m.activeTab + delta) % len(m.tabs)
			m.rebuildOptions()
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
		m.applySelected(false)
		return m, nil
	}
	if key.backspace || key.del {
		runes := []rune(m.query)
		if len(runes) > 0 {
			m.query = string(runes[:len(runes)-1])
			m.rebuildOptions()
			m.selectedIndex = 0
			m.rebuildOptions()
		}
		return m, nil
	}
	if !key.ctrl && !key.meta && key.input != "" {
		m.query += key.input
		m.rebuildOptions()
		m.selectedIndex = 0
		m.rebuildOptions()
	}
	return m, nil
}

// HandleMouse 处理列表行、厂商页签与思考档位的点击。
func (m *ModelSelectorModel) HandleMouse(screenRow, col int, kind string) bool {
	if kind != "press" {
		return false
	}
	hit, ok := m.hits[screenRow]
	if !ok {
		return false
	}
	switch hit.kind {
	case hitModelTab:
		rel := col - m.contentLeft()
		for _, span := range hit.spans {
			if rel >= span.start && rel < span.end {
				m.activeTab = span.index
				m.rebuildOptions()
				return true
			}
		}
	case hitModelRow:
		if m.lastClickRow == hit.index && time.Since(m.lastClickAt) < 500*time.Millisecond {
			m.lastClickRow = -1
			m.lastClickAt = time.Time{}
			m.selectedIndex = hit.index
			m.applySelected(false)
			return true
		}
		m.selectedIndex = hit.index
		m.lastClickRow = hit.index
		m.lastClickAt = time.Now()
		return true
	}
	return true
}

func (m *ModelSelectorModel) contentLeft() int {
	return frameContentLeft(m.columns())
}

func (m *ModelSelectorModel) columns() int {
	columns := m.opts.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	return columns
}

// View 渲染全屏模型选择器。
func (m *ModelSelectorModel) View() tea.View { return tea.NewView(m.render()) }

func padLeftDisplay(text string, width int) string {
	gap := width - ansi.StringWidth(text)
	if gap <= 0 {
		return text
	}
	return strings.Repeat(" ", gap) + text
}

// renderFixedInput 画一个固定宽度的圆角输入框，内容再短也不收缩，
// 长内容按框宽截断，框宽不随输入变化。
func renderFixedInput(text string, width int, borderColor string) []string {
	if width < 6 {
		width = 6
	}
	inner := width - 2
	contentWidth := inner - 2
	shown := ansi.Truncate(text, contentWidth, "…")
	gap := contentWidth - ansi.StringWidth(shown)
	if gap < 0 {
		gap = 0
	}
	border := func(value string) string { return tuiStyle(value, borderColor, false, false, false) }
	return []string{
		border("╭" + strings.Repeat("─", inner) + "╮"),
		border("│") + " " + shown + strings.Repeat(" ", gap) + " " + border("│"),
		border("╰" + strings.Repeat("─", inner) + "╯"),
	}
}

func (m *ModelSelectorModel) currentOption() *ModelOption {
	for index := range m.models {
		if m.models[index].Index == m.currentModelIndex {
			return &m.models[index]
		}
	}
	return nil
}

func (m *ModelSelectorModel) render() string {
	th := tuiBaseTheme()
	columns := m.columns()
	inner := frameInnerWidth(columns)
	lines := make([]string, 0, 24)
	bodyHits := make([]modelHit, 0, 24)
	addLine := func(text string, hit modelHit) {
		lines = append(lines, text)
		bodyHits = append(bodyHits, hit)
	}

	addLine(tuiStyle(i18n.T("models.title", nil), th.Accent, true, false, false), modelHit{})
	search := tuiStyle("(type to search)", th.Text.Secondary, false, false, true) + tuiStyle("▋", th.Accent, false, false, false)
	if m.query != "" {
		search = tuiStyle(m.query, th.Text.Primary, false, false, false) + tuiStyle("▋", th.Accent, false, false, false)
	}
	for _, line := range renderFixedInput(search, inner, th.Accent) {
		addLine(line, modelHit{})
	}
	addLine(ScreenHint("Tab toggle provider · ↑↓ navigate · Enter select · Alt+S session-only · Esc cancel"), modelHit{})

	tabParts := make([]string, 0, len(m.tabLabels))
	tabSpans := make([]modelSpan, 0, len(m.tabLabels))
	column := 0
	for index, label := range m.tabLabels {
		text := " " + label + " "
		var styled string
		if index == m.activeTab {
			styled = uiStyle(text, th.Text.Inverse, th.Accent, true, false, false, false, false)
		} else {
			styled = tuiStyle(text, th.Text.Secondary, false, false, false)
		}
		width := ansi.StringWidth(text)
		tabSpans = append(tabSpans, modelSpan{start: column, end: column + width, index: index})
		tabParts = append(tabParts, styled)
		column += width + 1
	}
	addLine(strings.Join(tabParts, " "), modelHit{kind: hitModelTab, spans: tabSpans})

	if m.loading {
		addLine(tuiStyle(m.loadingMessage, th.Text.Secondary, false, false, true), modelHit{})
	}
	if m.errMessage != "" {
		addLine(tuiStyle(m.errMessage, th.Status.Error, false, false, false), modelHit{})
	}
	if m.notice != "" && !m.loading {
		addLine(tuiStyle(m.notice, th.Text.Secondary, false, false, true), modelHit{})
	}

	providerWidth := 0
	for _, option := range m.models {
		if width := ansi.StringWidth(option.Provider); width > providerWidth {
			providerWidth = width
		}
	}
	hasCurrent := m.currentOption() != nil
	rightWidth := providerWidth + 2
	if hasCurrent {
		rightWidth += 1 + ansi.StringWidth(modelCurrentLabel)
	}
	nameCol := inner - 2 - rightWidth
	if nameCol < 6 {
		nameCol = 6
	}
	const maxVisible = 9
	windowStart := 0
	if len(m.options) > maxVisible {
		windowStart = maxInt(0, minInt(m.selectedIndex-(maxVisible-1), len(m.options)-maxVisible))
	}
	end := minInt(len(m.options), windowStart+maxVisible)
	for index := windowStart; index < end; index++ {
		option := m.options[index]
		isSelected := index == m.selectedIndex
		isAdd := option.ID == modelSelectorAddID
		isCurrent := !isAdd && option.Index == m.currentModelIndex
		name := option.Name
		marker := "  "
		if isSelected {
			marker = "> "
		}
		var line string
		if isAdd {
			plain := marker + name
			if isSelected {
				line = tuiStyle(plain, th.Accent, true, false, false)
			} else {
				line = tuiStyle(plain, th.Accent, false, false, false)
			}
		} else {
			providerText := padLeftDisplay(option.Provider, providerWidth)
			plain := marker + padRightDisplay(name, nameCol) + "  " + providerText
			if isCurrent {
				plain += " " + modelCurrentLabel
			}
			if isSelected {
				line = tuiStyle(marker+padRightDisplay(name, nameCol)+"  ", th.Accent, true, false, false) +
					tuiStyle(providerText, th.Accent, false, false, false)
				if isCurrent {
					line += " " + tuiStyle(modelCurrentLabel, th.Status.Success, false, false, false)
				}
			} else {
				line = tuiStyle(marker+padRightDisplay(name, nameCol)+"  ", th.Text.Primary, false, false, false) +
					tuiStyle(providerText, th.Text.Secondary, false, false, false)
				if isCurrent {
					line += " " + tuiStyle(modelCurrentLabel, th.Status.Success, false, false, false)
				}
			}
		}
		addLine(line, modelHit{kind: hitModelRow, index: index})
	}
	if len(m.options) == 0 && !m.loading {
		addLine(tuiStyle("   No matching models", th.Text.Secondary, false, false, true), modelHit{})
	}

	addLine("", modelHit{})
	modelName := i18n.T("models.none", nil)
	providerName := "-"
	if current := m.currentOption(); current != nil {
		modelName = current.Name
		if current.Provider != "" {
			providerName = current.Provider
		}
	}
	dir, _ := os.Getwd()
	effort := m.opts.CurrentEffort
	if effort == "" {
		effort = session.ReasoningOff
	}
	status := fmt.Sprintf("%s · %s effort:%s  %s", modelName, providerName, thinkingDepthLabel(effort), dir)
	addLine(ScreenDim(status), modelHit{})

	frame, meta := renderScreenShellRows(ScreenShellProps{Body: lines, Columns: columns})
	m.hits = map[int]modelHit{}
	for rowIndex, childIndex := range meta {
		if childIndex < 0 || childIndex >= len(bodyHits) {
			continue
		}
		if bodyHits[childIndex].kind != hitModelNone {
			m.hits[rowIndex] = bodyHits[childIndex]
		}
	}
	return strings.Join(frame, "\n")
}
