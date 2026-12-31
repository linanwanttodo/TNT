// 会话标签页、Composer 多标签与内嵌终端的模型测试。
package ui

import (
	"io"
	"strings"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestSessionTabsModel(t *testing.T) {
	tabs := NewSessionTabs("s1", "first")
	tabs.Add(SessionTab{ID: "s2", Title: "second"})
	if current, ok := tabs.Current(); !ok || current.ID != "s2" {
		t.Fatalf("add should activate new tab: %+v", tabs)
	}
	if got, ok := tabs.Next(); !ok || got.ID != "s1" {
		t.Fatalf("next should wrap to first: %+v", got)
	}
	if !tabs.Visible() {
		t.Fatalf("two tabs should be visible")
	}
	if line := tabs.Render(); !strings.Contains(line, "[1 first]") || !strings.Contains(line, "2 second") || !strings.Contains(line, "+") {
		t.Fatalf("unexpected tab bar: %q", line)
	}
	if !tabs.Close(1) || len(tabs.Tabs) != 1 {
		t.Fatalf("close should remove tab: %+v", tabs)
	}
	if tabs.Close(0) {
		t.Fatalf("last tab must not close")
	}
	if _, ok := tabs.Select(3); ok {
		t.Fatalf("out of range select should fail")
	}
}

func TestTUIChatSessionTabsSwitchAndNew(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.SessionTabs = NewSessionTabs("s1", "first")
	chat.SessionTabs.Add(SessionTab{ID: "s2", Title: "second"})
	chat.SessionTabs.Select(0)
	var switched []string
	chat.OnSessionSelect = func(id string) { switched = append(switched, id) }

	chat.HandleKey("", lo18Key{Tab: true})
	if len(switched) != 1 || switched[0] != "s2" {
		t.Fatalf("Tab should switch to s2: %v", switched)
	}
	if frame := chat.View(); !strings.Contains(frame, "[2 second]") {
		t.Fatalf("tab bar missing active tab:\n%s", frame)
	}

	chat.HandleKey("t", lo18Key{Input: "t", Ctrl: true})
	if len(chat.SessionTabs.Tabs) != 3 || chat.SessionTabs.Tabs[2].ID != "" {
		t.Fatalf("Ctrl+T should add a new tab: %+v", chat.SessionTabs)
	}
}

func TestTUIChatComposerPanelsAndQueue(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	chat.QueuedMessages = []string{"first queued", "second queued"}
	if frame := chat.View(); !strings.Contains(frame, "[Input]") || !strings.Contains(frame, "Queue(2)") || !strings.Contains(frame, "Terminal") {
		t.Fatalf("composer tab bar missing:\n%s", frame)
	}

	chat.HandleKey("n", lo18Key{Input: "n", Ctrl: true})
	if chat.ComposerPanel != composerPanelQueue {
		t.Fatalf("expected queue panel, got %v", chat.ComposerPanel)
	}
	frame := chat.View()
	if !strings.Contains(frame, "› 1 first queued") || !strings.Contains(frame, "[Queue(2)]") {
		t.Fatalf("queue panel frame:\n%s", frame)
	}
	chat.HandleKey("", lo18Key{DownArrow: true})
	chat.HandleKey("", lo18Key{Return: true})
	if chat.ComposerPanel != composerPanelInput || chat.InputBuffer != "second queued" {
		t.Fatalf("enter should load queued message: panel=%v input=%q", chat.ComposerPanel, chat.InputBuffer)
	}
}

type fakeTerminal struct {
	reader  *io.PipeReader
	writer  *io.PipeWriter
	written strings.Builder
	closed  bool
}

func (f *fakeTerminal) Read(p []byte) (int, error)  { return f.reader.Read(p) }
func (f *fakeTerminal) Write(p []byte) (int, error) { return f.written.Write(p) }
func (f *fakeTerminal) Resize(uint16, uint16) error { return nil }
func (f *fakeTerminal) Close() error {
	f.closed = true
	return f.writer.Close()
}

func TestTUIChatTerminalPanel(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	reader, writer := io.Pipe()
	fake := &fakeTerminal{reader: reader, writer: writer}
	chat.Terminal = &TerminalPanel{
		Cwd: "/tmp",
		Start: func(string, uint16, uint16) (TerminalIO, error) {
			return fake, nil
		},
	}

	chat.HandleKey("n", lo18Key{Input: "n", Ctrl: true})
	chat.HandleKey("n", lo18Key{Input: "n", Ctrl: true})
	if chat.ComposerPanel != composerPanelTerminal || !chat.Terminal.Running() {
		t.Fatalf("terminal panel did not open: %v running=%v", chat.ComposerPanel, chat.Terminal.Running())
	}
	if _, err := writer.Write([]byte("\x1b[32mhello\x1b[0m\r\nworld\n")); err != nil {
		t.Fatalf("write pipe: %v", err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if lines := chat.Terminal.Lines(terminalPanelRows); len(lines) == 2 && lines[0] == "hello" && lines[1] == "world" {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	lines := chat.Terminal.Lines(terminalPanelRows)
	if len(lines) != 2 || lines[0] != "hello" || lines[1] != "world" {
		t.Fatalf("terminal lines = %q", lines)
	}
	if frame := chat.View(); !strings.Contains(frame, "hello") || !strings.Contains(frame, "[Terminal]") {
		t.Fatalf("terminal frame:\n%s", frame)
	}

	chat.HandleKey("l", lo18Key{Input: "l"})
	chat.HandleKey("s", lo18Key{Input: "s"})
	chat.HandleKey("", lo18Key{Return: true})
	if fake.written.String() != "ls\r" {
		t.Fatalf("terminal input = %q", fake.written.String())
	}

	chat.HandleKey("", lo18Key{Escape: true})
	if chat.ComposerPanel != composerPanelInput {
		t.Fatalf("Esc should return to input panel")
	}
	chat.Terminal.Close()
	if !fake.closed {
		t.Fatalf("close should close process")
	}
}
