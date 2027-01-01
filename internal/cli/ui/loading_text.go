// 加载文本：在文案后按 300ms 循环追加 1→2→3 个点。
//
// 来源：extensions/cli/src/ui/LoadingText.tsx
package ui

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

type loadingTextTickMsg struct{}

// LoadingTextModel 是带点动画的文本模型。
type LoadingTextModel struct {
	text      string
	color     string
	interval  time.Duration
	dotsCount int
}

// NewLoadingTextModel 创建模型；interval <= 0 使用默认 300ms，color 为空使用 "dim"。
func NewLoadingTextModel(text, color string, interval time.Duration) *LoadingTextModel {
	if color == "" {
		color = "dim"
	}
	if interval <= 0 {
		interval = 300 * time.Millisecond
	}
	return &LoadingTextModel{text: text, color: color, interval: interval, dotsCount: 1}
}

func (m *LoadingTextModel) Init() tea.Cmd {
	return tea.Tick(m.interval, func(time.Time) tea.Msg { return loadingTextTickMsg{} })
}

func (m *LoadingTextModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(loadingTextTickMsg); !ok {
		return m, nil
	}
	m.dotsCount = (m.dotsCount % 3) + 1
	return m, tea.Tick(m.interval, func(time.Time) tea.Msg { return loadingTextTickMsg{} })
}

// Text 返回当前带点的文本。
func (m *LoadingTextModel) Text() string {
	return m.text + string(makeDots(m.dotsCount))
}

func makeDots(count int) []rune {
	dots := make([]rune, 0, count)
	for i := 0; i < count; i++ {
		dots = append(dots, '.')
	}
	return dots
}

// View 返回着色后的文本。
func (m *LoadingTextModel) View() tea.View { return tea.NewView(m.render()) }

func (m *LoadingTextModel) render() string {
	if m.color == "dim" {
		return uiStyle(m.Text(), "", "", false, false, false, false, true)
	}
	return uiStyle(m.Text(), m.color, "", false, false, false, false, false)
}
