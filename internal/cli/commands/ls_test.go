// `tnt ls` 的测试：JSON 输出形状、空会话处理与 listSessions 调用次数。
//
// 来源：extensions/cli/src/commands/ls.test.ts
package commands

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestListSessionsCommand(t *testing.T) {
	previousLocale := i18n.GetLocale()
	i18n.SetLocale(i18n.LocaleEn)
	t.Cleanup(func() { i18n.SetLocale(previousLocale) })

	originalList := listSessionsFn
	t.Cleanup(func() { listSessionsFn = originalList })

	t.Run("should output JSON format when format is json", func(t *testing.T) {
		mockSessions := []session.ExtendedSessionMetadata{
			{
				BaseSessionMetadata: core.BaseSessionMetadata{
					SessionID:          "session-1",
					Title:              "Session 1",
					DateCreated:        "2023-01-01T10:00:00.000Z",
					WorkspaceDirectory: "/workspace",
				},
				FirstUserMessage: "Hello world",
				IsRemote:         false,
			},
			{
				BaseSessionMetadata: core.BaseSessionMetadata{
					SessionID:          "session-2",
					Title:              "Session 2",
					DateCreated:        "2023-01-01T09:00:00.000Z",
					WorkspaceDirectory: "/workspace",
				},
				FirstUserMessage: "Test message",
				IsRemote:         true,
				RemoteID:         "agent-123",
			},
		}
		listSessionsFn = func(int) []session.ExtendedSessionMetadata { return mockSessions }

		output := captureStdout(t, func() {
			if err := ListSessionsCommand(ListSessionsOptions{Format: "json"}); err != nil {
				t.Fatalf("list sessions: %v", err)
			}
		})
		var parsed struct {
			Sessions []map[string]any `json:"sessions"`
		}
		if err := json.Unmarshal([]byte(output), &parsed); err != nil {
			t.Fatalf("parse output %q: %v", output, err)
		}
		if len(parsed.Sessions) != 2 {
			t.Fatalf("sessions = %d, want 2", len(parsed.Sessions))
		}
		first := parsed.Sessions[0]
		if first["id"] != "session-1" || first["timestamp"] != "2023-01-01T10:00:00.000Z" ||
			first["workspaceDirectory"] != "/workspace" || first["title"] != "Session 1" ||
			first["firstUserMessage"] != "Hello world" || first["isRemote"] != false {
			t.Errorf("first = %v", first)
		}
		if _, exists := first["remoteId"]; exists {
			t.Errorf("first has remoteId: %v", first)
		}
		second := parsed.Sessions[1]
		if second["remoteId"] != "agent-123" || second["isRemote"] != true {
			t.Errorf("second = %v", second)
		}
	})

	t.Run("should print one session id per line in quiet format", func(t *testing.T) {
		listSessionsFn = func(int) []session.ExtendedSessionMetadata {
			return []session.ExtendedSessionMetadata{
				{BaseSessionMetadata: core.BaseSessionMetadata{SessionID: "session-1"}},
				{BaseSessionMetadata: core.BaseSessionMetadata{SessionID: "session-2"}},
			}
		}
		output := captureStdout(t, func() {
			if err := ListSessionsCommand(ListSessionsOptions{Format: "quiet"}); err != nil {
				t.Fatalf("list sessions: %v", err)
			}
		})
		if output != "session-1\nsession-2\n" {
			t.Errorf("output = %q, want one id per line", output)
		}
	})

	t.Run("should call listSessions without limit restrictions", func(t *testing.T) {
		calls := 0
		listSessionsFn = func(int) []session.ExtendedSessionMetadata {
			calls++
			return []session.ExtendedSessionMetadata{}
		}
		captureStdout(t, func() {
			_ = ListSessionsCommand(ListSessionsOptions{Format: "json"})
			_ = ListSessionsCommand(ListSessionsOptions{})
		})
		if calls != 2 {
			t.Errorf("listSessions calls = %d, want 2", calls)
		}
	})

	t.Run("should handle empty sessions gracefully in JSON mode", func(t *testing.T) {
		listSessionsFn = func(int) []session.ExtendedSessionMetadata { return []session.ExtendedSessionMetadata{} }
		output := captureStdout(t, func() {
			if err := ListSessionsCommand(ListSessionsOptions{Format: "json"}); err != nil {
				t.Fatalf("list sessions: %v", err)
			}
		})
		var parsed struct {
			Sessions []any `json:"sessions"`
		}
		if err := json.Unmarshal([]byte(output), &parsed); err != nil {
			t.Fatalf("parse output %q: %v", output, err)
		}
		if parsed.Sessions == nil || len(parsed.Sessions) != 0 {
			t.Errorf("sessions = %v, want empty array", parsed.Sessions)
		}
		if !strings.Contains(output, `"sessions": []`) {
			t.Errorf("output = %q, want sessions: []", output)
		}
	})

	t.Run("should handle empty sessions gracefully in TUI mode", func(t *testing.T) {
		listSessionsFn = func(int) []session.ExtendedSessionMetadata { return []session.ExtendedSessionMetadata{} }
		output := captureStdout(t, func() {
			if err := ListSessionsCommand(ListSessionsOptions{}); err != nil {
				t.Fatalf("list sessions: %v", err)
			}
		})
		want := "No previous sessions found. Start a new conversation with: tnt"
		if !strings.Contains(output, want) {
			t.Errorf("output = %q, want %q", output, want)
		}
	})
}
