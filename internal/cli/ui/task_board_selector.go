// 任务板选择器：把 todos、后台任务、团队任务和子 agent 运行归一列表，
// 支持上下导航与按 x 取消运行中的后台任务。
// TS 版每秒刷新一次；Go 版提供 Refresh 供宿主定时调用，渲染成纯文本行。
//
// 来源：extensions/cli/src/ui/TaskBoardSelector.tsx
package ui

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// 测试可替换的钩子（TS 用 vi.mock 替换 taskBoard 与 BackgroundJobService）。
var (
	taskBoardBuild = func(history []core.ChatHistoryItem, sessionID string) []services.BoardItem {
		return services.BuildTaskBoard(history, sessionID)
	}
	taskBoardSessionID = func() string { return session.GetCurrentSessionID() }
	taskBoardCancelJob = func(jobID, sessionID string) bool {
		return coreservices.BackgroundJobServiceInstance.CancelJob(jobID, sessionID)
	}
)

// TaskBoardSelectorProps 是任务板选择器的属性。
type TaskBoardSelectorProps struct {
	OnCancel func()
	Columns  int
}

// TaskBoardSelector 是任务板选择器状态。
type TaskBoardSelector struct {
	Props TaskBoardSelectorProps

	Items     []services.BoardItem
	SessionID string
	selected  int
	notice    string
}

// NewTaskBoardSelector 创建任务板选择器并读取一次当前任务列表。
func NewTaskBoardSelector(props TaskBoardSelectorProps) *TaskBoardSelector {
	selector := &TaskBoardSelector{Props: props}
	selector.SessionID = taskBoardSessionID()
	selector.Refresh()
	return selector
}

// Refresh 重新拉取任务列表；读会话失败时退回空历史。
func (s *TaskBoardSelector) Refresh() {
	if s.SessionID == "" {
		s.SessionID = taskBoardSessionID()
	}
	history := []core.ChatHistoryItem{}
	func() {
		defer func() { _ = recover() }()
		history = session.GetCurrentSession().History
	}()
	s.Items = taskBoardBuild(history, s.SessionID)
	s.clampSelected()
}

func (s *TaskBoardSelector) clampSelected() {
	if len(s.Items) == 0 {
		s.selected = 0
		return
	}
	if s.selected > len(s.Items)-1 {
		s.selected = len(s.Items) - 1
	}
	if s.selected < 0 {
		s.selected = 0
	}
}

// HandleKey 处理面板按键。
func (s *TaskBoardSelector) HandleKey(input string, key lo18Key) {
	if key.Escape || (key.Ctrl && input == "c") {
		if s.Props.OnCancel != nil {
			s.Props.OnCancel()
		}
		return
	}
	if input == "x" {
		if s.selected >= 0 && s.selected < len(s.Items) {
			item := s.Items[s.selected]
			if item.Source == "job" && item.Cancelable {
				if taskBoardCancelJob(item.ID, s.SessionID) {
					s.notice = i18n.T("taskBoard.jobCancelled", nil)
				} else {
					s.notice = i18n.T("taskBoard.jobStopped", nil)
				}
				s.Refresh()
			} else {
				s.notice = i18n.T("taskBoard.onlyRunning", nil)
			}
		}
		return
	}
	if key.UpArrow {
		if len(s.Items) > 0 {
			s.selected = (s.selected - 1 + len(s.Items)) % len(s.Items)
		}
		return
	}
	if key.DownArrow {
		if len(s.Items) > 0 {
			s.selected = (s.selected + 1) % len(s.Items)
		}
	}
}

// View 渲染任务板文本（全屏圆角框 + 主题配色）。
func (s *TaskBoardSelector) View() string {
	th := currentUIThemeTokens()
	columns := s.Props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	lines := []string{}
	if len(s.Items) == 0 {
		lines = append(lines, uiStyle(i18n.T("taskBoard.none", nil), th.TextSecondary, "", false, false, false, false, true))
	} else {
		symbol := CurrentSymbols().Selected
		for index, item := range s.Items {
			pointer := "  "
			color := th.TextPrimary
			if index == s.selected {
				pointer = symbol + " "
				color = th.Accent
			}
			title := item.Title
			if runes := []rune(title); len(runes) > 70 {
				title = string(runes[:70])
			}
			lines = append(lines, uiStyle(pointer+lo18PadRight(item.Status, 7)+" "+lo18PadRight(item.Source, 8)+" "+title+" "+item.ID, color, "", index == s.selected, false, false, false, false))
		}
	}
	if s.notice != "" {
		lines = append(lines, uiStyle(s.notice, th.StatusSuccess, "", false, false, false, false, false))
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   i18n.T("taskBoard.title", map[string]any{"count": len(s.Items)}),
		Body:    lines,
		Footer:  i18n.T("taskBoard.hint", nil),
		Columns: columns,
	}), "\n")
}
