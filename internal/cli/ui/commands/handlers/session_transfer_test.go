// /export 处理器测试（翻译自 sessionTransfer.test.ts）。
package handlers

import (
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/export"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/session"
)

func TestHandleExport(t *testing.T) {
	originalSession := core.Session{
		SessionID:          "11111111-2222-3333-4444-555555555555",
		Title:              "Demo session",
		WorkspaceDirectory: "/work/tnt",
		History: []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "hello"}, ContextItems: []core.ContextItemWithID{}},
		},
	}

	setup := func(t *testing.T) {
		t.Helper()
		session.GetSessionManager().SetSession(originalSession)
		originalHTML := writeSessionHTMLLegacy
		originalTree := readSessionTreeLegacy
		t.Cleanup(func() {
			writeSessionHTMLLegacy = originalHTML
			readSessionTreeLegacy = originalTree
		})
	}

	t.Run("opens the JSON picker when no format is given", func(t *testing.T) {
		setup(t)
		got := HandleExport(nil)
		if !reflect.DeepEqual(got, SlashCommandResult{Exit: false, OpenExportSelector: true}) {
			t.Fatalf("HandleExport([]) = %+v", got)
		}
	})

	t.Run("opens the picker for the JSON format by name", func(t *testing.T) {
		setup(t)
		got := HandleExport([]string{"json"})
		if !reflect.DeepEqual(got, SlashCommandResult{Exit: false, OpenExportSelector: true}) {
			t.Fatalf("HandleExport([json]) = %+v", got)
		}
	})

	t.Run("writes the current session as HTML", func(t *testing.T) {
		setup(t)
		readSessionTreeLegacy = func(sessionID string) *session.SessionTreeView {
			if sessionID != originalSession.SessionID {
				t.Fatalf("readTree(%q)", sessionID)
			}
			return &session.SessionTreeView{Nodes: []session.SessionTreeNode{
				{ID: "msg-1", Role: "user", Preview: "hello"},
				{ID: "msg-2", Role: "assistant", Preview: "summary", BranchSummary: true},
			}}
		}
		calls := 0
		var gotSession core.Session
		var gotTarget string
		var gotOptions *export.HtmlExportOptions
		writeSessionHTMLLegacy = func(s core.Session, target string, options *export.HtmlExportOptions) (string, error) {
			calls++
			gotSession = s
			gotTarget = target
			gotOptions = options
			return "/work/tnt/tnt-session-demo.html", nil
		}
		result := HandleExport([]string{"html"})
		if calls != 1 {
			t.Fatalf("writeSessionHtml called %d times, want 1", calls)
		}
		if !reflect.DeepEqual(gotSession, originalSession) {
			t.Fatalf("session = %+v", gotSession)
		}
		if gotTarget != "" {
			t.Fatalf("target = %q, want empty", gotTarget)
		}
		if !gotOptions.BranchSummaryIDs["msg-2"] || len(gotOptions.BranchSummaryIDs) != 1 {
			t.Fatalf("branchSummaryIds = %+v", gotOptions.BranchSummaryIDs)
		}
		if !strings.Contains(result.Output, "/work/tnt/tnt-session-demo.html") {
			t.Fatalf("output = %q", result.Output)
		}
	})

	t.Run("passes a path through, spaces included", func(t *testing.T) {
		setup(t)
		var gotTarget string
		writeSessionHTMLLegacy = func(_ core.Session, target string, _ *export.HtmlExportOptions) (string, error) {
			gotTarget = target
			return target, nil
		}
		HandleExport([]string{"html", "out", "dir/session.html"})
		if gotTarget != "out dir/session.html" {
			t.Fatalf("target = %q", gotTarget)
		}
	})

	t.Run("accepts the format in any case", func(t *testing.T) {
		setup(t)
		var gotTarget string
		writeSessionHTMLLegacy = func(_ core.Session, target string, _ *export.HtmlExportOptions) (string, error) {
			gotTarget = target
			return target, nil
		}
		HandleExport([]string{"HTML", "page.html"})
		if gotTarget != "page.html" {
			t.Fatalf("target = %q", gotTarget)
		}
	})

	t.Run("explains the usage for an unknown format", func(t *testing.T) {
		setup(t)
		called := false
		writeSessionHTMLLegacy = func(_ core.Session, target string, _ *export.HtmlExportOptions) (string, error) {
			called = true
			return target, nil
		}
		result := HandleExport([]string{"pdf"})
		if called {
			t.Fatal("writeSessionHtml should not be called")
		}
		if !strings.Contains(result.Output, "/export html") {
			t.Fatalf("output = %q", result.Output)
		}
	})

	t.Run("prints the readable reason when the write fails", func(t *testing.T) {
		setup(t)
		writeSessionHTMLLegacy = func(_ core.Session, _ string, _ *export.HtmlExportOptions) (string, error) {
			return "", &export.HTMLExportError{Message: "Cannot write the export: /x is a directory"}
		}
		result := HandleExport([]string{"html", "/x"})
		if !strings.Contains(result.Output, "is a directory") {
			t.Fatalf("output = %q", result.Output)
		}
		if result.Exit {
			t.Fatal("exit = true, want false")
		}
	})
}
