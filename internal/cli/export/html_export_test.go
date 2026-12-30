// HTML 导出文件测试：默认文件名、写入路径解析与错误文案。
// 来源：extensions/cli/src/export/htmlExport.test.ts
package export

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

func exportTestSession(overrides func(*core.Session)) core.Session {
	session := core.Session{
		SessionID:          "11111111-2222-3333-4444-555555555555",
		Title:              "Demo session",
		WorkspaceDirectory: "/work/tnt",
		History: []core.ChatHistoryItem{
			{Message: core.ChatMessage{Role: "user", Content: "hello"}, ContextItems: []core.ContextItemWithID{}},
		},
	}
	if overrides != nil {
		overrides(&session)
	}
	return session
}

func TestHTMLExportFileName(t *testing.T) {
	if got := HTMLExportFileName(exportTestSession(nil)); got != "tnt-session-demo-session-11111111.html" {
		t.Fatalf("name = %q", got)
	}
	if got := HTMLExportFileName(exportTestSession(func(s *core.Session) { s.Title = "会话导出" })); got != "tnt-session-untitled-11111111.html" {
		t.Fatalf("cjk name = %q", got)
	}
	long := HTMLExportFileName(exportTestSession(func(s *core.Session) {
		s.Title = strings.Repeat("a very long title ", 10)
	}))
	if len(long) >= 80 || strings.Contains(long, "--") {
		t.Fatalf("long name = %q", long)
	}
}

func TestWriteSessionHTML(t *testing.T) {
	withLocaleEn(t)

	t.Run("writes a self-contained document to the given path", func(t *testing.T) {
		directory := t.TempDir()
		target := filepath.Join(directory, "session.html")
		exportedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
		written, err := WriteSessionHtml(exportTestSession(nil), target, &HtmlExportOptions{ExportedAt: &exportedAt})
		if err != nil {
			t.Fatalf("WriteSessionHtml error: %v", err)
		}
		if written != target {
			t.Fatalf("written = %q, want %q", written, target)
		}
		content, err := os.ReadFile(written)
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		html := string(content)
		if !strings.HasPrefix(html, "<!DOCTYPE html>") {
			t.Error("missing doctype")
		}
		if !strings.Contains(html, "hello") {
			t.Error("missing content")
		}
		if regexp.MustCompile(`(?i)<script[^>]+src=`).MatchString(html) {
			t.Error("external script found")
		}
	})

	t.Run("resolves a relative path against the working directory", func(t *testing.T) {
		t.Chdir(t.TempDir())
		written, err := WriteSessionHtml(exportTestSession(nil), "relative.html", nil)
		if err != nil {
			t.Fatalf("WriteSessionHtml error: %v", err)
		}
		if !filepath.IsAbs(written) || !strings.HasSuffix(written, "relative.html") {
			t.Fatalf("written = %q", written)
		}
		if err := os.Remove(written); err != nil {
			t.Fatalf("cleanup: %v", err)
		}
	})

	t.Run("reports a directory that does not exist", func(t *testing.T) {
		directory := t.TempDir()
		target := filepath.Join(directory, "missing", "session.html")
		_, err := WriteSessionHtml(exportTestSession(nil), target, nil)
		var exportErr *HTMLExportError
		if !errors.As(err, &exportErr) {
			t.Fatalf("expected HTMLExportError, got %v", err)
		}
		if !strings.Contains(err.Error(), "does not exist") {
			t.Fatalf("message = %q", err.Error())
		}
	})

	t.Run("reports a path that is a directory", func(t *testing.T) {
		directory := t.TempDir()
		target := filepath.Join(directory, "as-directory.html")
		if err := os.Mkdir(target, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		_, err := WriteSessionHtml(exportTestSession(nil), target, nil)
		if err == nil || !strings.Contains(err.Error(), "is a directory") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("reports a directory it may not write into", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Geteuid() == 0 {
			// Windows 忽略权限位，root 会绕过它们（与 TS 测试一致）。
			t.Skip("permission bits are not enforced on this platform/user")
		}
		directory := t.TempDir()
		locked := filepath.Join(directory, "locked")
		if err := os.Mkdir(locked, 0o500); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })
		_, err := WriteSessionHtml(exportTestSession(nil), filepath.Join(locked, "session.html"), nil)
		if err == nil || !strings.Contains(err.Error(), "no permission") {
			t.Fatalf("err = %v", err)
		}
	})
}
