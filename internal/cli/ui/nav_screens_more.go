// 导航屏幕接线（续）：插件、技能、更新、命令面板、导出、子代理、后台任务、
// 任务板、团队任务、差异查看与消息编辑。
//
// 来源：extensions/cli/src/ui/screens/registry.tsx
package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/linanwanttodo/TNT/internal/cli/ui/screens"
	uiutils "github.com/linanwanttodo/TNT/internal/cli/ui/utils"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// ---- /plugins ----

type pluginsNavModel struct {
	browser *PluginsBrowser
}

func (m *pluginsNavModel) Render() string { return m.browser.View() }

func (m *pluginsNavModel) HandleKey(input string, key lo18Key) {
	m.browser.HandleKey(input, key)
}

// NeedsTick 在后台仍加载插件目录时让主循环持续重绘，加载完自动停下。
func (m *pluginsNavModel) NeedsTick() bool { return m.browser.Loading() }

// HandleMouse 把面板上的点击转发给浏览器。
func (m *pluginsNavModel) HandleMouse(row, col int, kind string) bool {
	return m.browser.HandleMouse(row, col, kind)
}

func newPluginsNavModel(props screens.ScreenProps) navScreenModel {
	return &pluginsNavModel{browser: NewPluginsBrowser(PluginsBrowserProps{
		OnCancel: props.CloseCurrentScreen,
		OpenMCP: func() {
			if props.OpenScreen != nil {
				props.OpenScreen(string(screens.ScreenMCP))
			}
		},
		Columns: props.Columns,
	})}
}

// ---- /skills ----

type skillsNavModel struct {
	browser *SkillsBrowser
}

func (m *skillsNavModel) Render() string { return m.browser.View() }

func (m *skillsNavModel) HandleKey(input string, key lo18Key) {
	m.browser.HandleKey(input, key)
}

func newSkillsNavModel(props screens.ScreenProps) navScreenModel {
	return &skillsNavModel{browser: NewSkillsBrowser(SkillsBrowserProps{
		OnCancel: props.CloseCurrentScreen,
		Columns:  props.Columns,
		OnRun: func(input string) {
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
			if props.HandleUserMessage != nil {
				props.HandleUserMessage(input)
			}
		},
	})}
}

// ---- /update ----

type updateNavModel struct {
	selector *UpdateSelector
	selected int
	columns  int
}

func (m *updateNavModel) Render() string {
	th := tuiTheme()
	rows := []string{}
	if err := m.selector.Error(); err != "" {
		rows = append(rows, tuiStyle(err, th.Status.Error, false, false, false))
	}
	if m.selector.IsWorking() {
		rows = append(rows, tuiStyle("  "+m.selector.LoadingMessage(), th.Text.Secondary, false, false, false))
	}
	options := m.selector.Options()
	symbol := CurrentSymbols().Selected
	columns := m.columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	for index, option := range options {
		pointer := "  "
		if index == m.selected {
			pointer = symbol + " "
			rows = append(rows, ScreenBlock(pointer+option.Name, columns))
			continue
		}
		rows = append(rows, tuiStyle(pointer+option.Name, th.Text.Primary, false, false, false))
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   m.selector.Title(),
		Body:    rows,
		Footer:  i18n.T("selector.navigateHint", nil),
		Columns: columns,
	}), "\n")
}

func (m *updateNavModel) HandleKey(input string, key lo18Key) {
	options := m.selector.Options()
	switch {
	case key.Escape || (key.Ctrl && input == "c"):
		if m.selector.opts.OnCancel != nil {
			m.selector.opts.OnCancel()
		}
	case key.UpArrow:
		if m.selected > 0 {
			m.selected--
		} else {
			m.selected = len(options) - 1
		}
	case key.DownArrow:
		if m.selected < len(options)-1 {
			m.selected++
		} else {
			m.selected = 0
		}
	case key.Return:
		if m.selected >= 0 && m.selected < len(options) {
			m.selector.HandleSelect(options[m.selected])
		}
	}
}

func newUpdateNavModel(props screens.ScreenProps) navScreenModel {
	return &updateNavModel{selector: NewUpdateSelector(UpdateSelectorOptions{OnCancel: props.CloseCurrentScreen}), columns: props.Columns}
}

// ---- Ctrl+P 命令面板 ----

type paletteNavModel struct {
	model *CommandPaletteModel
}

func (m *paletteNavModel) Render() string { return m.model.render() }

func (m *paletteNavModel) HandleKey(input string, key lo18Key) {
	_, _ = m.model.Update(navKeyToTeaMsg(input, key))
}

func newPaletteNavModel(props screens.ScreenProps) navScreenModel {
	return &paletteNavModel{model: NewCommandPaletteModel(CommandPaletteOptions{
		LoadCommands: func() []PaletteCommand {
			commands := make([]PaletteCommand, 0, len(props.Commands))
			for _, command := range props.Commands {
				commands = append(commands, PaletteCommand{Name: command.Name, Description: command.Description})
			}
			return commands
		},
		OnRun: func(command string) {
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
			if props.HandleUserMessage != nil {
				props.HandleUserMessage(command)
			}
		},
		OnCancel: props.CloseCurrentScreen,
		Columns:  props.Columns,
	})}
}

// ---- /export 与 /subagents（会话选择器的两个变体） ----

func newExportNavModel(props screens.ScreenProps) navScreenModel {
	columns := props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	selector := NewSessionSelector(SessionSelectorProps{
		Sessions: session.ListSessions(0),
		Columns:  columns,
		Rows:     CurrentTerminalSize().Rows,
		OnSelect: func(sessionID string) {
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
			if props.HandleUserMessage != nil {
				props.HandleUserMessage("/export " + sessionID)
			}
		},
		OnExit: props.CloseCurrentScreen,
	})
	return &sessionNavModel{selector: selector}
}

func newSubagentsNavModel(props screens.ScreenProps) navScreenModel {
	sessions := session.ListSubagentSessions(session.GetCurrentSessionID())
	columns := props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	selector := NewSessionSelector(SessionSelectorProps{
		Sessions: sessions,
		Columns:  columns,
		Rows:     CurrentTerminalSize().Rows,
		Title:    i18n.T("subagent.selectorTitle", nil),
		OnSelect: func(sessionID string) {
			if props.SelectSession != nil {
				props.SelectSession(sessionID)
				return
			}
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		},
		OnExit: props.CloseCurrentScreen,
	})
	return &sessionNavModel{selector: selector}
}

// ---- /jobs ----

type jobsNavModel struct {
	model *JobsSelectorModel
}

func (m *jobsNavModel) Render() string { return m.model.render() }

func (m *jobsNavModel) HandleKey(input string, key lo18Key) {
	_, _ = m.model.Update(navKeyToTeaMsg(input, key))
}

func newJobsNavModel(props screens.ScreenProps) navScreenModel {
	return &jobsNavModel{model: NewJobsSelectorModel(JobsSelectorOptions{OnCancel: props.CloseCurrentScreen, Columns: props.Columns})}
}

// ---- /tasks 任务板 ----

type taskBoardNavModel struct {
	selector *TaskBoardSelector
}

func (m *taskBoardNavModel) Render() string { return m.selector.View() }

func (m *taskBoardNavModel) HandleKey(input string, key lo18Key) {
	m.selector.HandleKey(input, key)
}

func newTaskBoardNavModel(props screens.ScreenProps) navScreenModel {
	return &taskBoardNavModel{selector: NewTaskBoardSelector(TaskBoardSelectorProps{OnCancel: props.CloseCurrentScreen, Columns: props.Columns})}
}

// ---- 团队任务 ----

type teamTasksNavModel struct {
	selector *TeamTasksSelector
	columns  int
}

func (m *teamTasksNavModel) Render() string {
	columns := m.columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("teamTasks.title", nil),
		Body:    m.selector.Lines(),
		Footer:  i18n.T("session.pressEsc", nil),
		Columns: columns,
	}), "\n")
}

func (m *teamTasksNavModel) HandleKey(input string, key lo18Key) {
	m.selector.HandleKey(input, navInputKey(input, key))
}

func newTeamTasksNavModel(props screens.ScreenProps) navScreenModel {
	return &teamTasksNavModel{selector: NewTeamTasksSelector(TeamTasksSelectorOptions{OnCancel: props.CloseCurrentScreen}), columns: props.Columns}
}

// ---- 差异查看 ----

type diffNavModel struct {
	model *DiffViewerModel
}

func (m *diffNavModel) Render() string { return m.model.render() }

func (m *diffNavModel) HandleKey(input string, key lo18Key) {
	_, _ = m.model.Update(navKeyToTeaMsg(input, key))
}

func newDiffNavModel(props screens.ScreenProps) navScreenModel {
	return &diffNavModel{model: NewDiffViewerModel(uiutils.SanitizeTerminalText(props.DiffContent), DiffViewerOptions{
		OnClose: props.CloseCurrentScreen,
		Rows:    30,
		Columns: 100,
	})}
}

// ---- 消息编辑 ----

type editNavModel struct {
	model *EditMessageSelectorModel
}

func (m *editNavModel) Render() string { return m.model.render() }

func (m *editNavModel) HandleKey(input string, key lo18Key) {
	_, _ = m.model.Update(navKeyToTeaMsg(input, key))
}

func newEditNavModel(props screens.ScreenProps) navScreenModel {
	history := make([]core.ChatHistoryItem, 0, len(props.ChatHistory))
	for _, item := range props.ChatHistory {
		if typed, ok := item.(core.ChatHistoryItem); ok {
			history = append(history, typed)
		}
	}
	return &editNavModel{model: NewEditMessageSelectorModel(EditMessageSelectorOptions{
		ChatHistory: history,
		OnEdit: func(messageIndex int, newContent string) {
			if props.EditMessage != nil {
				props.EditMessage(messageIndex, newContent)
			}
			if props.CloseCurrentScreen != nil {
				props.CloseCurrentScreen()
			}
		},
		OnExit: props.CloseCurrentScreen,
	})}
}

func init() {
	renderers := []struct {
		id  screens.ScreenID
		new func(screens.ScreenProps) navScreenModel
	}{
		{screens.ScreenPlugins, newPluginsNavModel},
		{screens.ScreenSkills, newSkillsNavModel},
		{screens.ScreenUpdate, newUpdateNavModel},
		{screens.ScreenPalette, newPaletteNavModel},
		{screens.ScreenExport, newExportNavModel},
		{screens.ScreenSubagents, newSubagentsNavModel},
		{screens.ScreenJobs, newJobsNavModel},
		{screens.ScreenTaskBoard, newTaskBoardNavModel},
		{screens.ScreenTeamTasks, newTeamTasksNavModel},
		{screens.ScreenDiff, newDiffNavModel},
		{screens.ScreenEdit, newEditNavModel},
	}
	for _, entry := range renderers {
		screenID, makeModel := entry.id, entry.new
		screens.ScreenRenderers[screenID] = func(props screens.ScreenProps) any {
			return makeModel(props)
		}
	}
}

var _ = tea.KeyEnter
