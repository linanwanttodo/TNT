// SessionSelectorWithLoading 子代理来源测试：只列出父会话派生的子代理运行。
// 来源：extensions/cli/src/ui/components/SessionSelectorWithLoading.subagents.test.tsx
package components

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestSessionSelectorWithLoadingSubagentSource(t *testing.T) {
	previous := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previous) })

	var parentArg string
	subagentsCalled := false
	sessionsCalled := false
	selector := NewSessionSelectorWithLoading(SessionSelectorWithLoadingProps{
		Source:          "subagents",
		ParentSessionID: "parent",
		OnSelect:        func(string) {},
		OnExit:          func() {},
		ListSubagentSessions: func(parent string) []session.ExtendedSessionMetadata {
			subagentsCalled = true
			parentArg = parent
			return []session.ExtendedSessionMetadata{{
				BaseSessionMetadata: core.BaseSessionMetadata{
					SessionID:          "parent:one",
					Title:              "Explore session",
					DateCreated:        "2026-01-01T00:00:00Z",
					WorkspaceDirectory: "/tmp",
					SubagentType:       "Explore",
				},
			}}
		},
		ListSessions: func() []session.ExtendedSessionMetadata {
			sessionsCalled = true
			return nil
		},
		Columns: 80,
		Rows:    24,
	})
	selector.Load()
	frame := strings.Join(strings.Split(selector.View(), "\n"), "\n")
	if !strings.Contains(frame, "Explore session") {
		t.Fatalf("frame missing delegated session:\n%s", frame)
	}
	if !subagentsCalled || parentArg != "parent" {
		t.Fatalf("ListSubagentSessions called=%v parent=%q", subagentsCalled, parentArg)
	}
	if sessionsCalled {
		t.Fatalf("ListSessions should not be called for subagent source")
	}
}
