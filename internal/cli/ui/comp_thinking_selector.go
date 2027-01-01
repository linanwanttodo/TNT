// 思考深度选择器：列出全部档位，上下键选择、Enter 生效并写回用户设置、
// Esc 返回。/think 命令的会话覆盖与持久化走同一份 session/settings。
package ui

import (
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// thinkingWriteSettingsValue / thinkingUserSettingsPath 是测试缝。
var (
	thinkingWriteSettingsValue = settings.WriteSettingsValue
	thinkingUserSettingsPath   = func() string { return settings.GetUserSettingsPath("") }
)

// thinkingDepthOptions 是选择器里的档位顺序；default 表示跟随模型设置。
func thinkingDepthOptions() []session.ReasoningDepth {
	options := make([]session.ReasoningDepth, 0, len(session.ReasoningDepthValues)+1)
	options = append(options, session.ReasoningDepthValues...)
	return append(options, session.ReasoningDefault)
}

// thinkingDepthLabel 是选择器与提示里的本地化档位名。
func thinkingDepthLabel(depth session.ReasoningDepth) string {
	switch depth {
	case session.ReasoningOff:
		return i18n.T("thought.level.off", nil)
	case session.ReasoningLow:
		return i18n.T("thought.level.low", nil)
	case session.ReasoningMedium:
		return i18n.T("thought.level.medium", nil)
	case session.ReasoningHigh:
		return i18n.T("thought.level.high", nil)
	case session.ReasoningXHigh:
		return i18n.T("thought.level.xhigh", nil)
	case session.ReasoningMax:
		return i18n.T("thought.level.max", nil)
	default:
		return i18n.T("think.default", nil)
	}
}

// ThinkingSelectorProps 是选择器的输入。
type ThinkingSelectorProps struct {
	Current  session.ReasoningDepth
	Columns  int
	OnSelect func(depth session.ReasoningDepth)
	OnCancel func()
}

// ThinkingSelector 是思考深度选择器状态。
type ThinkingSelector struct {
	Props         ThinkingSelectorProps
	SelectedIndex int
	hits          map[int]int
	lastClick     int
	lastClickAt   time.Time
}

// NewThinkingSelector 创建选择器并定位到当前档位。
func NewThinkingSelector(props ThinkingSelectorProps) *ThinkingSelector {
	s := &ThinkingSelector{Props: props}
	for index, option := range thinkingDepthOptions() {
		if option == props.Current {
			s.SelectedIndex = index
			break
		}
	}
	return s
}

func (s *ThinkingSelector) apply() {
	options := thinkingDepthOptions()
	if s.SelectedIndex < 0 || s.SelectedIndex >= len(options) {
		return
	}
	depth := options[s.SelectedIndex]
	session.SetReasoningOverride(&depth)
	_ = thinkingWriteSettingsValue(thinkingUserSettingsPath(), "reasoningEffort", string(depth))
	if s.Props.OnSelect != nil {
		s.Props.OnSelect(depth)
	}
}

// HandleKey 处理上下、Enter 与 Esc。
func (s *ThinkingSelector) HandleKey(input string, key KeyState) {
	switch {
	case key.Escape || (key.Ctrl && input == "c"):
		if s.Props.OnCancel != nil {
			s.Props.OnCancel()
		}
	case key.UpArrow:
		if s.SelectedIndex > 0 {
			s.SelectedIndex--
		}
	case key.DownArrow:
		if s.SelectedIndex < len(thinkingDepthOptions())-1 {
			s.SelectedIndex++
		}
	case key.Return:
		s.apply()
	}
}

// HandleMouse 单击选中档位，短时间内再次点击或点击已选档位即应用。
func (s *ThinkingSelector) HandleMouse(row, col int, kind string) bool {
	if kind != "press" {
		return false
	}
	index, ok := s.hits[row]
	if !ok {
		return false
	}
	if index == s.SelectedIndex || (s.lastClick == index && time.Since(s.lastClickAt) < 500*time.Millisecond) {
		s.SelectedIndex = index
		s.lastClick = -1
		s.lastClickAt = time.Time{}
		s.apply()
		return true
	}
	s.SelectedIndex = index
	s.lastClick = index
	s.lastClickAt = time.Now()
	return true
}

// Render 渲染全屏圆角框里的档位列表。
func (s *ThinkingSelector) Render() string {
	columns := s.Props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	th := tuiBaseTheme()
	options := thinkingDepthOptions()
	_, check := c192ThemeSymbols()
	content := []string{}
	for index, depth := range options {
		selected := index == s.SelectedIndex
		marker := "  "
		if selected {
			marker = "> "
		}
		line := marker + thinkingDepthLabel(depth)
		if depth == s.Props.Current {
			line += "  " + check
		}
		if selected {
			content = append(content, ScreenBlock(line, columns))
		} else {
			content = append(content, tuiStyle(line, th.Text.Primary, false, false, false))
		}
	}
	frame, meta := renderScreenShellRows(ScreenShellProps{
		Title:   i18n.T("cmd.think", nil),
		Body:    content,
		Footer:  i18n.T("selector.navigateHint", nil),
		Columns: columns,
	})
	s.hits = map[int]int{}
	for rowIndex, childIndex := range meta {
		if childIndex >= 0 && childIndex < len(options) {
			s.hits[rowIndex] = childIndex
		}
	}
	return strings.Join(frame, "\n")
}

// ThinkingNavModel 把选择器适配成导航屏幕模型。
type ThinkingNavModel struct {
	selector *ThinkingSelector
}

func (m *ThinkingNavModel) Render() string { return m.selector.Render() }

func (m *ThinkingNavModel) HandleKey(input string, key lo18Key) {
	m.selector.HandleKey(input, key)
}

func (m *ThinkingNavModel) HandleMouse(row, col int, kind string) bool {
	return m.selector.HandleMouse(row, col, kind)
}

// currentThinkingDepth 读取当前生效档位（会话覆盖优先，其次模型默认）。
func currentThinkingDepth() session.ReasoningDepth {
	session.RestoreReasoningOverride()
	var status *ModelStatus
	if services.Services.Model != nil {
		if state := services.Services.Model.GetState(); state.Model != nil {
			status = &ModelStatus{Name: state.Model.Name, Model: state.Model.Model}
			if options := state.Model.DefaultCompletionOptions; options != nil {
				status.DefaultCompletionOptions = &ModelThinkingOptions{
					Reasoning:       options.Reasoning,
					ReasoningEffort: options.ReasoningEffort,
				}
			}
		}
	}
	if depth := session.ParseReasoningDepth(GetThinkingDepth(status)); depth != nil {
		return *depth
	}
	return session.ReasoningDefault
}

func newThinkingNavModel(props screens.ScreenProps) navScreenModel {
	selector := NewThinkingSelector(ThinkingSelectorProps{
		Current: currentThinkingDepth(),
		Columns: props.Columns,
		OnSelect: func(depth session.ReasoningDepth) {
			if props.ShowSystemMessage != nil {
				props.ShowSystemMessage(i18n.T("think.set", map[string]any{"depth": thinkingDepthLabel(depth)}))
			}
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		},
		OnCancel: props.CloseCurrentScreen,
	})
	return &ThinkingNavModel{selector: selector}
}

func init() {
	screens.ScreenRenderers[screens.ScreenThinking] = func(props screens.ScreenProps) any {
		return newThinkingNavModel(props)
	}
}
