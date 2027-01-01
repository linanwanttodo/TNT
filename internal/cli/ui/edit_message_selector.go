// 编辑历史消息选择器：列出未隐藏的用户消息，回车进入编辑（Esc 取消），
// 编辑完成回车提交并触发回溯；导航模式上下移动、Esc 退出。
//
// 来源：extensions/cli/src/ui/EditMessageSelector.tsx
package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

type uiEditableMessage struct {
	originalIndex int
	content       string
}

// EditMessageSelectorOptions 是组件回调与历史数据。
type EditMessageSelectorOptions struct {
	ChatHistory []core.ChatHistoryItem
	OnEdit      func(messageIndex int, newContent string)
	OnExit      func()
}

// EditMessageSelectorModel 是消息编辑选择器的 Bubble Tea 模型。
type EditMessageSelectorModel struct {
	opts          EditMessageSelectorOptions
	userMessages  []uiEditableMessage
	selectedIndex int
	isEditing     bool
	textBuf       []rune
	cursor        int
}

func coreMessageContentString(content any) string {
	switch value := content.(type) {
	case string:
		return value
	case nil:
		return ""
	default:
		return ""
	}
}

func uiSanitizeChatContent(content any) string {
	return uiutils.SanitizeTerminalText(coreMessageContentString(content))
}

// NewEditMessageSelectorModel 创建模型并选中最后一条用户消息。
func NewEditMessageSelectorModel(opts EditMessageSelectorOptions) *EditMessageSelectorModel {
	model := &EditMessageSelectorModel{opts: opts}
	for index, item := range opts.ChatHistory {
		if item.Hidden || item.Message.Role != "user" {
			continue
		}
		model.userMessages = append(model.userMessages, uiEditableMessage{
			originalIndex: index,
			content:       uiSanitizeChatContent(item.Message.Content),
		})
	}
	if len(model.userMessages) > 0 {
		model.selectedIndex = len(model.userMessages) - 1
		model.resetBuffer()
	}
	return model
}

func (m *EditMessageSelectorModel) resetBuffer() {
	if m.selectedIndex < 0 || m.selectedIndex >= len(m.userMessages) {
		m.textBuf = nil
		m.cursor = 0
		return
	}
	m.textBuf = []rune(m.userMessages[m.selectedIndex].content)
	m.cursor = len(m.textBuf)
}

func (m *EditMessageSelectorModel) Init() tea.Cmd { return nil }

// Update 处理导航与编辑两种输入模式。
func (m *EditMessageSelectorModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	if m.isEditing {
		m.handleEditModeInput(key)
	} else {
		m.handleNavigationInput(key)
	}
	return m, nil
}

func (m *EditMessageSelectorModel) handleEditModeInput(key uiKey) {
	if key.escape {
		m.isEditing = false
		m.resetBuffer()
		return
	}
	if key.returnKey && !key.shift {
		trimmed := strings.TrimSpace(string(m.textBuf))
		if trimmed != "" && m.selectedIndex >= 0 && m.selectedIndex < len(m.userMessages) {
			if m.opts.OnEdit != nil {
				m.opts.OnEdit(m.userMessages[m.selectedIndex].originalIndex, trimmed)
			}
		}
		return
	}
	if key.returnKey && key.shift {
		m.insertText("\n")
		return
	}
	switch {
	case key.backspace:
		if m.cursor > 0 {
			m.textBuf = append(m.textBuf[:m.cursor-1], m.textBuf[m.cursor:]...)
			m.cursor--
		}
	case key.del:
		if m.cursor < len(m.textBuf) {
			m.textBuf = append(m.textBuf[:m.cursor], m.textBuf[m.cursor+1:]...)
		}
	case key.left:
		if m.cursor > 0 {
			m.cursor--
		}
	case key.right:
		if m.cursor < len(m.textBuf) {
			m.cursor++
		}
	case key.home:
		m.cursor = 0
	case key.end:
		m.cursor = len(m.textBuf)
	case key.input != "":
		m.insertText(key.input)
	}
}

func (m *EditMessageSelectorModel) insertText(text string) {
	runes := []rune(text)
	if len(runes) == 0 {
		return
	}
	out := make([]rune, 0, len(m.textBuf)+len(runes))
	out = append(out, m.textBuf[:m.cursor]...)
	out = append(out, runes...)
	out = append(out, m.textBuf[m.cursor:]...)
	m.textBuf = out
	m.cursor += len(runes)
}

func (m *EditMessageSelectorModel) handleNavigationInput(key uiKey) {
	if key.up || key.input == "k" {
		if len(m.userMessages) > 0 {
			if m.selectedIndex > 0 {
				m.selectedIndex--
			} else {
				m.selectedIndex = len(m.userMessages) - 1
			}
			m.resetBuffer()
		}
		return
	}
	if key.down || key.input == "j" {
		if len(m.userMessages) > 0 {
			if m.selectedIndex < len(m.userMessages)-1 {
				m.selectedIndex++
			} else {
				m.selectedIndex = 0
			}
			m.resetBuffer()
		}
		return
	}
	if key.returnKey {
		if len(m.userMessages) > 0 {
			m.resetBuffer()
			m.isEditing = true
		}
		return
	}
	if key.escape || (key.ctrl && key.input == "d") {
		if m.opts.OnExit != nil {
			m.opts.OnExit()
		}
	}
}

func uiFirstRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit])
}

// View 渲染导航列表或编辑框。
func (m *EditMessageSelectorModel) View() tea.View { return tea.NewView(m.render()) }

func (m *EditMessageSelectorModel) render() string {
	theme := currentUIThemeTokens()
	columns := CurrentTerminalSize().Columns
	if len(m.userMessages) == 0 {
		return strings.Join(RenderScreenShell(ScreenShellProps{
			Title:   i18n.T("edit.title", nil),
			Body:    []string{uiStyle(i18n.T("edit.none", nil), theme.StatusWarning, "", false, false, false, false, false)},
			Footer:  i18n.T("edit.exitHint", nil),
			Columns: columns,
		}), "\n")
	}
	lines := []string{}
	if m.isEditing {
		lines[1] = uiStyle(i18n.T("edit.inputHint", nil), theme.TextSecondary, "", false, false, false, false, false)
		lines = append(lines, uiStyle(i18n.T("edit.editingTitle", map[string]any{"index": m.selectedIndex + 1}), theme.Accent, "", false, false, false, false, false), "")
		editText := string(m.textBuf)
		if len(m.textBuf) == 0 {
			lines = append(lines, uiStyle("▋"+i18n.T("edit.emptyMessage", nil), theme.TextSecondary, "", false, true, false, false, false))
		} else {
			editLines := strings.Split(editText, "\n")
			charCount := 0
			cursorLine, cursorCol := 0, 0
			for i, line := range editLines {
				lineLen := len([]rune(line))
				if m.cursor <= charCount+lineLen {
					cursorLine = i
					cursorCol = m.cursor - charCount
					break
				}
				charCount += lineLen + 1
			}
			if m.cursor >= len(m.textBuf) {
				cursorLine = len(editLines) - 1
				cursorCol = len([]rune(editLines[cursorLine]))
			}
			for i, line := range editLines {
				if i == cursorLine {
					runes := []rune(line)
					if cursorCol > len(runes) {
						cursorCol = len(runes)
					}
					before := string(runes[:cursorCol])
					atCursor := " "
					if cursorCol < len(runes) {
						atCursor = string(runes[cursorCol])
					}
					after := ""
					if cursorCol+1 < len(runes) {
						after = string(runes[cursorCol+1:])
					}
					lines = append(lines, before+uiStyle(atCursor, "", "", false, false, false, false, false)+after)
				} else if line == "" {
					lines = append(lines, " ")
				} else {
					lines = append(lines, line)
				}
			}
		}
		return strings.Join(RenderScreenShell(ScreenShellProps{
			Title:   i18n.T("edit.title", nil),
			Body:    lines,
			Footer:  i18n.T("edit.inputHint", nil),
			Columns: columns,
		}), "\n")
	}

	lines = append(lines,
		uiStyle(i18n.T("edit.prompt", nil), theme.Accent, "", false, false, false, false, false),
		"",
	)
	for index, msg := range m.userMessages {
		isSelected := index == m.selectedIndex
		indicator := "  "
		color := theme.TextPrimary
		if isSelected {
			indicator = "> "
			color = theme.BorderFocus
		}
		firstLine := strings.Split(msg.content, "\n")[0]
		preview := uiFirstRunes(firstLine, 54)
		truncated := ""
		if len([]rune(msg.content)) > 54 {
			truncated = "..."
		}
		label := i18n.T("edit.messageLabel", map[string]any{
			"index":     index + 1,
			"preview":   preview,
			"truncated": truncated,
		})
		lines = append(lines, uiStyle(indicator+label, color, "", isSelected, false, false, false, false))
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("edit.title", nil),
		Body:    lines,
		Footer:  i18n.T("edit.navHint", nil),
		Columns: columns,
	}), "\n")
}
