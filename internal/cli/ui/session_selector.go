// 会话选择器：按时间分组的会话列表 + 宽终端下的预览面板，支持上下/滚动。
// TS 版依赖 date-fns 与 Ink；Go 版用标准库时间格式化与纯文本行渲染。
//
// 来源：extensions/cli/src/ui/SessionSelector.tsx
package ui

import (
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	coreconfig "github.com/linanwanttodo/TNT/internal/core/config"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// SessionSelectorProps 是会话选择器的属性。
type SessionSelectorProps struct {
	Sessions []session.ExtendedSessionMetadata
	OnSelect func(sessionID string)
	OnExit   func()
	Title    string
	Columns  int
	Rows     int
	Now      func() time.Time
}

// SessionSelector 是会话选择器的状态。
type SessionSelector struct {
	Props SessionSelectorProps

	selectedIndex  int
	previewSession *core.Session
	preview        *SessionPreview
}

// NewSessionSelector 创建会话选择器。
func NewSessionSelector(props SessionSelectorProps) *SessionSelector {
	if props.Columns <= 0 {
		props.Columns = 80
	}
	if props.Rows <= 0 {
		props.Rows = 24
	}
	s := &SessionSelector{Props: props}
	s.refreshPreview()
	return s
}

func (s *SessionSelector) now() time.Time {
	if s.Props.Now != nil {
		return s.Props.Now()
	}
	return time.Now()
}

func parseSessionDate(value string) (time.Time, bool) {
	if value == "" {
		return time.Time{}, false
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed.Local(), true
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.Local(), true
	}
	return time.Time{}, false
}

func sameDay(a, b time.Time) bool {
	return a.Year() == b.Year() && a.YearDay() == b.YearDay()
}

// startOfWeek 对应 date-fns 默认的周日为一周开始。
func startOfWeek(t time.Time) time.Time {
	day := t.Local()
	offset := int(day.Weekday())
	start := time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location())
	return start.AddDate(0, 0, -offset)
}

// formatTimestamp 按"今天显示时间、昨天显示 yesterday、本周显示星期、今年显示月日、
// 更早显示月日年"的顺序格式化会话时间。周/月/日英文格式与 date-fns 一致，不随 locale 变化。
func formatTimestamp(date, now time.Time) string {
	if sameDay(date, now) {
		return date.Format("3:04 PM")
	}
	yesterday := now.AddDate(0, 0, -1)
	if sameDay(date, yesterday) {
		return i18n.T("session.yesterday", nil)
	}
	if !date.Before(startOfWeek(now)) && date.Before(startOfWeek(now).AddDate(0, 0, 7)) {
		return date.Format("Monday")
	}
	if date.Year() == now.Year() {
		return date.Format("Jan 2")
	}
	return date.Format("Jan 2, 2006")
}

func formatSessionMessage(message string) string {
	if message == "" {
		return i18n.T("session.noMessages", nil)
	}
	return strings.Split(message, "\n")[0]
}

func (s *SessionSelector) refreshPreview() {
	if s.selectedIndex < 0 || s.selectedIndex >= len(s.Props.Sessions) {
		s.previewSession = nil
		s.preview = nil
		return
	}
	selected := s.Props.Sessions[s.selectedIndex]
	if selected.IsRemote {
		s.previewSession = nil
		s.preview = nil
		return
	}
	loaded := session.LoadSessionByID(selected.SessionID)
	s.previewSession = loaded
	if loaded != nil {
		s.preview = &SessionPreview{ChatHistory: loaded.History, SessionTitle: loaded.Title, ViewportHeight: maxInt(1, s.Props.Rows-12)}
	} else {
		s.preview = nil
	}
}

// HandleKey 处理列表导航键。
func (s *SessionSelector) HandleKey(input string, key lo18Key) {
	if len(s.Props.Sessions) == 0 {
		return
	}
	if key.UpArrow || input == "k" {
		if s.selectedIndex > 0 {
			s.selectedIndex--
		} else {
			s.selectedIndex = len(s.Props.Sessions) - 1
		}
		s.refreshPreview()
	} else if key.DownArrow || input == "j" {
		if s.selectedIndex < len(s.Props.Sessions)-1 {
			s.selectedIndex++
		} else {
			s.selectedIndex = 0
		}
		s.refreshPreview()
	} else if key.Return {
		if s.Props.OnSelect != nil {
			s.Props.OnSelect(s.Props.Sessions[s.selectedIndex].SessionID)
		}
	} else if key.Escape || (key.Ctrl && input == "d") {
		if s.Props.OnExit != nil {
			s.Props.OnExit()
		}
	} else if s.preview != nil {
		s.preview.HandleKey(input, key)
	}
}

func (s *SessionSelector) displaySessions() ([]session.ExtendedSessionMetadata, int) {
	const magicNumber = 9
	availableHeight := maxInt(1, s.Props.Rows-magicNumber)
	maxDisplayable := availableHeight / 3
	if len(s.Props.Sessions) <= maxDisplayable || maxDisplayable <= 0 {
		return s.Props.Sessions, 0
	}
	scrollOffset := 0
	if s.selectedIndex >= maxDisplayable {
		scrollOffset = minInt(s.selectedIndex-maxDisplayable+1, len(s.Props.Sessions)-maxDisplayable)
	}
	end := minInt(len(s.Props.Sessions), scrollOffset+maxDisplayable)
	return s.Props.Sessions[scrollOffset:end], scrollOffset
}

// View 渲染会话选择器文本（全屏圆角框 + 主题配色）。
func (s *SessionSelector) View() string {
	th := currentUIThemeTokens()
	columns := s.Props.Columns
	if columns <= 0 {
		columns = CurrentTerminalSize().Columns
	}
	if len(s.Props.Sessions) == 0 {
		return strings.Join(RenderScreenShell(ScreenShellProps{
			Title:   i18n.T("session.recent", nil),
			Body:    []string{ScreenDim(i18n.T("session.empty", nil))},
			Footer:  i18n.T("session.pressEsc", nil),
			Columns: columns,
		}), "\n")
	}
	displaySessions, scrollOffset := s.displaySessions()
	title := s.Props.Title
	if title == "" {
		title = i18n.T("session.recent", nil)
	}
	header := title
	if len(s.Props.Sessions) > len(displaySessions) {
		header += " (" + itoa(s.selectedIndex+1) + "/" + itoa(len(s.Props.Sessions)) + ")"
	}
	lines := []string{}
	now := s.now()
	check := CurrentSymbols().Check
	currentID := session.GetCurrentSessionID()
	for index, item := range displaySessions {
		globalIndex := index + scrollOffset
		indicator := "  "
		if globalIndex == s.selectedIndex {
			indicator = "> "
		}
		displayTitle := formatSessionMessage(item.Title)
		if item.Title != "" && item.Title != coreconfig.DefaultSessionTitle {
			displayTitle = session.SessionLabel(item.Title, item.SessionID)
		} else if item.SessionID != "" {
			displayTitle = session.SessionIDPrefix(item.SessionID)
		}
		titleLine := indicator + displayTitle
		if item.SessionID != "" && item.SessionID == currentID {
			titleLine += "  " + check
		}
		if globalIndex == s.selectedIndex {
			lines = append(lines, ScreenBlock(titleLine, columns))
		} else {
			lines = append(lines, uiStyle(titleLine, th.TextPrimary, "", false, false, false, false, false))
		}
		dateText := ""
		if created, ok := parseSessionDate(item.DateCreated); ok {
			dateText = formatTimestamp(created, now)
		}
		location := i18n.T("session.local", nil)
		if item.IsRemote {
			location = i18n.T("session.remote", nil)
		}
		lines = append(lines, uiStyle("  "+dateText+" "+location, th.TextSecondary, "", false, false, false, false, false))
		if index < len(displaySessions)-1 {
			lines = append(lines, " ")
		}
	}

	showPreview := columns > 100
	if showPreview {
		lines = append(lines, uiStyle(strings.Repeat("─", frameInnerWidth(columns)), th.TextSubtle, "", false, false, false, false, false))
		if s.preview != nil {
			for _, line := range strings.Split(s.preview.View(), "\n") {
				lines = append(lines, uiStyle(line, th.TextPrimary, "", false, false, false, false, false))
			}
		} else {
			lines = append(lines, uiStyle(i18n.T("session.preview", nil), th.TextSecondary, "", false, false, false, false, false))
			if s.selectedIndex < len(s.Props.Sessions) && s.Props.Sessions[s.selectedIndex].IsRemote {
				lines = append(lines, uiStyle(i18n.T("session.remotePreviewUnavailable", nil), th.TextSecondary, "", false, false, false, false, false))
			} else {
				lines = append(lines, uiStyle(i18n.T("session.loadingPreview", nil), th.TextSecondary, "", false, false, false, false, false))
			}
		}
	}
	return strings.Join(RenderScreenShell(ScreenShellProps{
		Title:   header,
		Body:    lines,
		Footer:  i18n.T("session.navigate", nil),
		Columns: columns,
	}), "\n")
}

func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	buf := make([]byte, 0, 12)
	for value > 0 {
		buf = append([]byte{byte('0' + value%10)}, buf...)
		value /= 10
	}
	if negative {
		buf = append([]byte{'-'}, buf...)
	}
	return string(buf)
}
