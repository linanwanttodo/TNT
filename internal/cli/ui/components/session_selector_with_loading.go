// 带加载态的会话选择器：加载中显示提示，完成后渲染会话列表；
// source="subagents" 时只列出父会话派生的子代理运行。
//
// 来源：extensions/cli/src/ui/components/SessionSelectorWithLoading.tsx
package components

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

// SessionSelectorWithLoadingProps 是会话选择器的输入。
type SessionSelectorWithLoadingProps struct {
	OnSelect             func(sessionID string)
	OnExit               func()
	Source               string // "sessions" | "subagents"
	ParentSessionID      string
	ListSessions         func() []session.ExtendedSessionMetadata
	ListSubagentSessions func(parentSessionID string) []session.ExtendedSessionMetadata
	Columns              int
	Rows                 int
}

// SessionSelectorWithLoading 是加载态会话选择器的状态。
type SessionSelectorWithLoading struct {
	Props SessionSelectorWithLoadingProps

	Sessions []session.ExtendedSessionMetadata
	Loading  bool
}

// NewSessionSelectorWithLoading 创建选择器（初始处于加载中，Load 完成加载）。
func NewSessionSelectorWithLoading(props SessionSelectorWithLoadingProps) *SessionSelectorWithLoading {
	if props.Source == "" {
		props.Source = "sessions"
	}
	if props.Columns <= 0 {
		props.Columns = c192DefaultColumns
	}
	if props.Rows <= 0 {
		props.Rows = c192DefaultRows
	}
	return &SessionSelectorWithLoading{Props: props, Loading: true}
}

// Load 加载会话列表：subagents 走 listSubagentSessions，其余走 listSessions。
func (s *SessionSelectorWithLoading) Load() {
	s.Loading = true
	var list []session.ExtendedSessionMetadata
	if s.Props.Source == "subagents" {
		lister := s.Props.ListSubagentSessions
		if lister == nil {
			lister = session.ListSubagentSessions
		}
		parent := s.Props.ParentSessionID
		// 调用 lister 的可 panic 错误由调用方承担；Go 版按同步执行捕获异常为失败路径。
		list = func() (out []session.ExtendedSessionMetadata) {
			defer func() {
				if recover() != nil {
					out = nil
				}
			}()
			return lister(parent)
		}()
	} else {
		lister := s.Props.ListSessions
		if lister == nil {
			lister = func() []session.ExtendedSessionMetadata { return session.ListSessions(0) }
		}
		list = func() (out []session.ExtendedSessionMetadata) {
			defer func() {
				if recover() != nil {
					out = nil
				}
			}()
			return lister()
		}()
	}
	if list == nil {
		list = []session.ExtendedSessionMetadata{}
	}
	s.Sessions = list
	s.Loading = false
}

// View 渲染当前状态：加载中显示提示文案，否则渲染会话选择器。
func (s *SessionSelectorWithLoading) View() string {
	if s.Loading {
		key := "session.loading"
		if s.Props.Source == "subagents" {
			key = "subagent.loading"
		}
		return i18n.T(key, nil)
	}
	title := ""
	if s.Props.Source == "subagents" {
		title = i18n.T("subagent.selectorTitle", nil)
	}
	selector := ui.NewSessionSelector(ui.SessionSelectorProps{
		Sessions: s.Sessions,
		OnSelect: s.Props.OnSelect,
		OnExit:   s.Props.OnExit,
		Title:    title,
		Columns:  s.Props.Columns,
		Rows:     s.Props.Rows,
	})
	return selector.View()
}

// RenderSessionSelectorWithLoading 加载并返回渲染行。
func RenderSessionSelectorWithLoading(props SessionSelectorWithLoadingProps) []string {
	state := NewSessionSelectorWithLoading(props)
	state.Load()
	return strings.Split(state.View(), "\n")
}
