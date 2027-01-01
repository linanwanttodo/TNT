// 语言选择器：全屏圆角框，竖排列出可用 locale，上下键或鼠标选中，Enter 切换。
package ui

import (
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// LanguageSelector 是语言选择器状态。
type LanguageSelector struct {
	columns       int
	selectedIndex int
	current       i18n.Locale
	onSelect      func(i18n.Locale)
	onCancel      func()
	hits          map[int]int
	lastClick     int
	lastClickAt   time.Time
}

// NewLanguageSelector 创建选择器。
func NewLanguageSelector(columns int, onSelect func(i18n.Locale), onCancel func()) *LanguageSelector {
	current := i18n.GetLocale()
	s := &LanguageSelector{columns: columns, current: current, onSelect: onSelect, onCancel: onCancel, lastClick: -1}
	for index, locale := range i18n.Locales {
		if locale == current {
			s.selectedIndex = index
			break
		}
	}
	return s
}

func (s *LanguageSelector) move(delta int) {
	total := len(i18n.Locales)
	if total == 0 {
		return
	}
	s.selectedIndex = (s.selectedIndex + delta + total) % total
}

func (s *LanguageSelector) apply() {
	if s.selectedIndex < 0 || s.selectedIndex >= len(i18n.Locales) {
		return
	}
	locale := i18n.Locales[s.selectedIndex]
	s.current = locale
	i18n.SetLocale(locale)
	if s.onSelect != nil {
		s.onSelect(locale)
	}
}

func (s *LanguageSelector) HandleKey(input string, key lo18Key) {
	switch {
	case key.Escape || (key.Ctrl && input == "c"):
		if s.onCancel != nil {
			s.onCancel()
		}
	case key.UpArrow || input == "k":
		s.move(-1)
	case key.DownArrow || input == "j":
		s.move(1)
	case key.Return:
		s.apply()
	}
}

// HandleMouse 单击选中，双击或点击已选项应用。
func (s *LanguageSelector) HandleMouse(row, col int, kind string) bool {
	if kind != "press" {
		return false
	}
	index, ok := s.hits[row]
	if !ok {
		return false
	}
	if index == s.selectedIndex || (s.lastClick == index && time.Since(s.lastClickAt) < 500*time.Millisecond) {
		s.selectedIndex = index
		s.lastClick = -1
		s.lastClickAt = time.Time{}
		s.apply()
		return true
	}
	s.selectedIndex = index
	s.lastClick = index
	s.lastClickAt = time.Now()
	return true
}

// Render 渲染全屏语言选择器。
func (s *LanguageSelector) Render() string {
	columns := s.columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	th := tuiBaseTheme()
	check := CurrentSymbols().Check
	content := make([]string, 0, len(i18n.Locales))
	for index, locale := range i18n.Locales {
		selected := index == s.selectedIndex
		marker := "  "
		if selected {
			marker = "> "
		}
		line := marker + i18n.LocaleLabels[locale] + " (" + string(locale) + ")"
		if locale == s.current {
			line += "  " + check
		}
		if selected {
			content = append(content, ScreenBlock(line, columns))
		} else {
			content = append(content, tuiStyle(line, th.Text.Primary, false, false, false))
		}
	}
	frame, meta := renderScreenShellRows(ScreenShellProps{
		Title:   i18n.T("language.title", nil),
		Body:    content,
		Footer:  i18n.T("selector.navigateHint", nil),
		Columns: columns,
	})
	s.hits = map[int]int{}
	for rowIndex, childIndex := range meta {
		if childIndex >= 0 && childIndex < len(i18n.Locales) {
			s.hits[rowIndex] = childIndex
		}
	}
	return strings.Join(frame, "\n")
}

type languageNavModel struct {
	selector *LanguageSelector
}

func (m *languageNavModel) Render() string { return m.selector.Render() }

func (m *languageNavModel) HandleKey(input string, key lo18Key) {
	m.selector.HandleKey(input, key)
}

func (m *languageNavModel) HandleMouse(row, col int, kind string) bool {
	return m.selector.HandleMouse(row, col, kind)
}

func init() {
	screens.ScreenRenderers[screens.ScreenLanguage] = func(props screens.ScreenProps) any {
		selector := NewLanguageSelector(props.Columns, func(locale i18n.Locale) {
			if props.ShowSystemMessage != nil {
				props.ShowSystemMessage(i18n.T("language.changed", map[string]any{"locale": string(locale)}))
			}
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		}, props.CloseCurrentScreen)
		return &languageNavModel{selector: selector}
	}
}
