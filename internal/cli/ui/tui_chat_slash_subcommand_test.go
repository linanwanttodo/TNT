// 斜杠命令二级选项：带子命令的命令回车展开二级列表，Enter 选中提交、Esc 返回上一级；
// 有全屏面板的裸命令（/config、/model、/theme、/export、/resume）回车直接执行。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func TestTUIChatSlashSecondLevel(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)

	openSSH := func() (*TUIChat, *[]string) {
		chat := t18Chat("")
		var submitted []string
		chat.OnSubmit = func(text string) { submitted = append(submitted, text) }
		t18Send(chat, "/ssh")
		t18Send(chat, "\r")
		return chat, &submitted
	}

	t.Run("expands the second level instead of running the command", func(t *testing.T) {
		chat, submitted := openSSH()
		if len(*submitted) != 0 {
			t.Fatalf("submits = %v", *submitted)
		}
		frame := chat.View()
		for _, want := range []string{"-- /ssh --", "status", "disconnect"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		t18Send(chat, "\r")
		if len(*submitted) != 0 {
			t.Fatalf("second Enter should only insert the child command: %v", *submitted)
		}
		if chat.InputBuffer != "/ssh status " {
			t.Fatalf("input = %q, want /ssh status ", chat.InputBuffer)
		}
		t18Send(chat, "\r")
		if len(*submitted) != 1 || (*submitted)[0] != "/ssh status" {
			t.Fatalf("submits = %v, want [/ssh status]", *submitted)
		}
	})

	t.Run("selects the second option with the arrow keys", func(t *testing.T) {
		chat, submitted := openSSH()
		t18Send(chat, "\x1b[B")
		t18Send(chat, "\r")
		t18Send(chat, "\r")
		if len(*submitted) != 1 || (*submitted)[0] != "/ssh disconnect" {
			t.Fatalf("submits = %v, want [/ssh disconnect]", *submitted)
		}
	})

	t.Run("esc returns to the parent level before closing", func(t *testing.T) {
		chat, submitted := openSSH()
		t18Send(chat, "\x1b")
		if len(*submitted) != 0 {
			t.Fatalf("submits = %v", *submitted)
		}
		if chat.InputBuffer != "/ssh" {
			t.Fatalf("input = %q, want /ssh", chat.InputBuffer)
		}
		if !strings.Contains(chat.View(), "/ssh") {
			t.Fatalf("frame missing first level:\n%s", chat.View())
		}
		t18Send(chat, "\x1b")
		if chat.InputBuffer != "" {
			t.Fatalf("input = %q, want empty", chat.InputBuffer)
		}
	})

	t.Run("runs commands whose panel opens directly", func(t *testing.T) {
		for _, name := range []string{"config", "model", "theme", "export", "resume"} {
			chat := t18Chat("")
			var submitted []string
			chat.OnSubmit = func(text string) { submitted = append(submitted, text) }
			t18Send(chat, "/"+name)
			t18Send(chat, "\r")
			if chat.InputBuffer != "/"+name+" " {
				t.Fatalf("/%s Enter should insert, buffer = %q", name, chat.InputBuffer)
			}
			t18Send(chat, "\r")
			if len(submitted) != 1 || submitted[0] != "/"+name {
				t.Fatalf("/%s Enter submits = %v", name, submitted)
			}
		}
	})

	t.Run("context expands the window presets and submits the picked one", func(t *testing.T) {
		chat := t18Chat("")
		var submitted []string
		chat.OnSubmit = func(text string) { submitted = append(submitted, text) }
		t18Send(chat, "/context")
		t18Send(chat, "\r")
		if len(submitted) != 0 {
			t.Fatalf("submits = %v", submitted)
		}
		frame := chat.View()
		for _, want := range []string{"-- /context --", "128k", "200k"} {
			if !strings.Contains(frame, want) {
				t.Fatalf("frame missing %q:\n%s", want, frame)
			}
		}
		for i := 0; i < 5; i++ {
			t18Send(chat, "\x1b[B")
		}
		if !strings.Contains(chat.View(), "1M") {
			t.Fatalf("palette should scroll to the 1M preset:\n%s", chat.View())
		}
		for i := 0; i < 4; i++ {
			t18Send(chat, "\x1b[A")
		}
		t18Send(chat, "\r")
		if len(submitted) != 0 {
			t.Fatalf("Enter should only insert the preset: %v", submitted)
		}
		t18Send(chat, "\r")
		if len(submitted) != 1 || submitted[0] != "/context 200k" {
			t.Fatalf("submits = %v, want [/context 200k]", submitted)
		}
	})

	t.Run("permissions mode expands a third level", func(t *testing.T) {
		chat := t18Chat("")
		var submitted []string
		chat.OnSubmit = func(text string) { submitted = append(submitted, text) }
		t18Send(chat, "/permissions")
		t18Send(chat, "\r")
		if len(submitted) != 0 {
			t.Fatalf("submits = %v", submitted)
		}
		t18Send(chat, "mode")
		t18Send(chat, "\r")
		frame := chat.View()
		if !strings.Contains(frame, "-- /permissions mode --") || !strings.Contains(frame, "bypassPermissions") {
			t.Fatalf("frame missing mode options:\n%s", frame)
		}
		t18Send(chat, "\x1b[B")
		t18Send(chat, "\x1b[B")
		t18Send(chat, "\r")
		if len(submitted) != 0 {
			t.Fatalf("Enter should only insert the mode: %v", submitted)
		}
		t18Send(chat, "\r")
		if len(submitted) != 1 || submitted[0] != "/permissions mode auto" {
			t.Fatalf("submits = %v", submitted)
		}
	})
}
