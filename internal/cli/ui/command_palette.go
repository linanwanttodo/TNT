// 命令面板（Ctrl+P）：列出会话可执行的斜杠命令，支持按名称/描述过滤、
// 上下选择；回车把命令还原成 `/name` 交给调用方执行，不在这里重复实现命令语义。
//
// 来源：extensions/cli/src/ui/CommandPalette.tsx
package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// PaletteCommand 是命令面板里的一条命令（对应 TS 的 SlashCommand 的最小字段）。
type PaletteCommand struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category,omitempty"`
}

const commandPaletteMaxVisible = 8

func fallbackPaletteCommands() []PaletteCommand {
	return []PaletteCommand{
		{Name: "help", Description: i18n.T("cmd.help", nil), Category: "system"},
		{Name: "clear", Description: i18n.T("cmd.clear", nil), Category: "system"},
		{Name: "exit", Description: i18n.T("cmd.exit", nil), Category: "system"},
	}
}

// FilterPaletteCommands 对命令名或描述做大小写不敏感的包含匹配。
func FilterPaletteCommands(commands []PaletteCommand, filter string) []PaletteCommand {
	needle := strings.ToLower(strings.TrimSpace(filter))
	if needle == "" {
		return commands
	}
	out := make([]PaletteCommand, 0, len(commands))
	for _, command := range commands {
		if strings.Contains(strings.ToLower(command.Name), needle) ||
			strings.Contains(strings.ToLower(command.Description), needle) {
			out = append(out, command)
		}
	}
	return out
}

// CommandPaletteOptions 是面板的初始化参数。
type CommandPaletteOptions struct {
	// LoadCommands 对应 TS 的 getAllSlashCommands(assistant)；落盘前由测试或宿主注入。
	LoadCommands func() []PaletteCommand
	OnRun        func(command string)
	OnCancel     func()
	Columns      int
}

// CommandPaletteModel 是命令面板的 Bubble Tea 模型。
type CommandPaletteModel struct {
	commands []PaletteCommand
	filter   string
	selected int
	opts     CommandPaletteOptions
}

// NewCommandPaletteModel 创建面板模型；加载失败时保留兜底的三条命令。
func NewCommandPaletteModel(opts CommandPaletteOptions) *CommandPaletteModel {
	model := &CommandPaletteModel{
		commands: fallbackPaletteCommands(),
		opts:     opts,
	}
	if opts.LoadCommands != nil {
		if loaded := opts.LoadCommands(); len(loaded) > 0 {
			model.commands = loaded
		}
	}
	return model
}

// Commands 返回当前加载到的命令列表。
func (m *CommandPaletteModel) Commands() []PaletteCommand {
	return m.commands
}

func (m *CommandPaletteModel) matches() []PaletteCommand {
	return FilterPaletteCommands(m.commands, m.filter)
}

func (m *CommandPaletteModel) Init() tea.Cmd { return nil }

// Update 处理过滤输入、导航、回车与取消。
func (m *CommandPaletteModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	key, ok := uiKeyFromMessage(msg)
	if !ok {
		return m, nil
	}
	matches := m.matches()
	index := m.selected
	if index > len(matches)-1 {
		index = len(matches) - 1
	}
	if index < 0 {
		index = 0
	}
	if key.escape || (key.ctrl && key.input == "c") {
		if m.opts.OnCancel != nil {
			m.opts.OnCancel()
		}
		return m, nil
	}
	if key.returnKey {
		if index >= 0 && index < len(matches) {
			if m.opts.OnRun != nil {
				m.opts.OnRun("/" + matches[index].Name)
			}
		}
		return m, nil
	}
	if key.up {
		next := index - 1
		if next < 0 {
			next = 0
		}
		m.selected = next
		return m, nil
	}
	if key.down {
		next := index + 1
		if next > len(matches)-1 {
			next = len(matches) - 1
		}
		if next < 0 {
			next = 0
		}
		m.selected = next
		return m, nil
	}
	if key.backspace || key.del {
		runes := []rune(m.filter)
		if len(runes) > 0 {
			m.filter = string(runes[:len(runes)-1])
		}
		m.selected = 0
		return m, nil
	}
	if !key.ctrl && !key.meta && uiIsPrintable(key.input) {
		m.filter += key.input
		m.selected = 0
	}
	return m, nil
}

func uiIsPrintable(input string) bool {
	if input == "" {
		return false
	}
	for _, r := range input {
		if r <= 0x1f {
			return false
		}
	}
	return true
}

// View 渲染标题、过滤输入、匹配列表（最多 8 条）与底部提示。
func (m *CommandPaletteModel) View() tea.View { return tea.NewView(m.render()) }

func (m *CommandPaletteModel) render() string {
	theme := uiDefaultTheme
	matches := m.matches()
	index := m.selected
	if index > len(matches)-1 {
		index = len(matches) - 1
	}
	if index < 0 {
		index = 0
	}
	capacity := shellBodyCapacity(CurrentTerminalSize().Rows, true, false, true)
	fixedRows := 3 // 过滤提示、输入行、空行
	if len(matches) == 0 {
		fixedRows++
	}
	maxVisible := capacity - fixedRows
	if maxVisible < 1 {
		maxVisible = commandPaletteMaxVisible
	}
	first := index - maxVisible + 1
	if first > len(matches)-maxVisible {
		first = len(matches) - maxVisible
	}
	if first < 0 {
		first = 0
	}
	windowEnd := first + maxVisible
	if windowEnd > len(matches) {
		windowEnd = len(matches)
	}

	lines := make([]string, 0, 16)
	lines = append(lines,
		uiStyle(i18n.T("palette.filter", nil), theme.TextSubtle, "", false, false, false, false, true),
		ScreenValue("> "+m.filter+"|"),
		"",
	)
	if len(matches) == 0 {
		lines = append(lines, uiStyle(i18n.T("palette.empty", nil), theme.TextSubtle, "", false, false, false, false, true))
	} else {
		selected := uiSelected()
		for offset, command := range matches[first:windowEnd] {
			position := first + offset
			isSelected := position == index
			prefix := "  "
			color := theme.TextPrimary
			if isSelected {
				prefix = selected + " "
				color = theme.Accent
			}
			lines = append(lines,
				uiStyle(prefix+command.Name, color, "", isSelected, false, false, false, false)+" "+
					uiStyle(command.Description, theme.TextSecondary, "", false, false, false, false, true))
		}
	}
	columns := m.opts.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("palette.title", nil),
		Body:    lines,
		Footer:  i18n.T("palette.hint", nil),
		Columns: columns,
	}), "\n")
}
