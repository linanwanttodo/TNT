// 会话选择器测试：时间格式、空列表提示、无首条消息时仍显示标题。
//
// 来源：extensions/cli/src/ui/SessionSelector.test.tsx
package ui

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func t18SessionMeta(id, title, dateCreated string) session.ExtendedSessionMetadata {
	return session.ExtendedSessionMetadata{
		BaseSessionMetadata: core.BaseSessionMetadata{
			SessionID:          id,
			Title:              title,
			DateCreated:        dateCreated,
			WorkspaceDirectory: "/test",
		},
	}
}

func TestSessionSelectorFormatsTimestamps(t *testing.T) {
	t18SetLocale(t, "en")
	now := time.Now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 14, 0, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	thisWeek := today.AddDate(0, 0, -3)
	thisYear := today.AddDate(0, -2, 0)
	lastYear := today.AddDate(-1, 0, 0)

	sessions := []session.ExtendedSessionMetadata{
		t18SessionMeta("session-1", "Today's session", today.Format(time.RFC3339)),
		t18SessionMeta("session-2", "Yesterday's session", yesterday.Format(time.RFC3339)),
		t18SessionMeta("session-3", "This week's session", thisWeek.Format(time.RFC3339)),
		t18SessionMeta("session-4", "This year's session", thisYear.Format(time.RFC3339)),
		t18SessionMeta("session-5", "Last year's session", lastYear.Format(time.RFC3339)),
	}
	selector := NewSessionSelector(SessionSelectorProps{Sessions: sessions, Now: func() time.Time { return now }})
	frame := selector.View()

	if !strings.Contains(frame, "2:00 PM") {
		t.Fatalf("frame missing today's time: %s", frame)
	}
	if !strings.Contains(frame, "yesterday") {
		t.Fatalf("frame missing yesterday: %s", frame)
	}
	if strings.Contains(frame, "days ago") {
		t.Fatalf("frame should not use relative 'days ago': %s", frame)
	}
	if !regexp.MustCompile(`[A-Z][a-z]{2} \d{1,2}`).MatchString(frame) {
		t.Fatalf("frame missing MMM d format: %s", frame)
	}
	if !regexp.MustCompile(`[A-Z][a-z]{2} \d{1,2}, \d{4}`).MatchString(frame) {
		t.Fatalf("frame missing MMM d, yyyy format: %s", frame)
	}
}

func TestSessionSelectorEmptySessions(t *testing.T) {
	t18SetLocale(t, "en")
	selector := NewSessionSelector(SessionSelectorProps{})
	frame := selector.View()
	if !strings.Contains(frame, "No previous sessions found") {
		t.Fatalf("frame missing empty message: %s", frame)
	}
	if !strings.Contains(frame, "Start a new conversation with: tnt") {
		t.Fatalf("frame missing start hint: %s", frame)
	}
}

func TestSessionSelectorShowsTitleWithoutFirstMessage(t *testing.T) {
	t18SetLocale(t, "en")
	sessions := []session.ExtendedSessionMetadata{
		t18SessionMeta("session-1", "Empty session", time.Now().Format(time.RFC3339)),
	}
	selector := NewSessionSelector(SessionSelectorProps{Sessions: sessions})
	if !strings.Contains(selector.View(), "Empty session") {
		t.Fatalf("frame missing session title: %s", selector.View())
	}
}
