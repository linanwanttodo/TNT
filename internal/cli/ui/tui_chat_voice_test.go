// TUIChat 语音输入测试：Ctrl+Q 与 /voice 触发、Esc 取消、转写文本写入输入框、无录音程序报错。
package ui

import (
	"runtime"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

func fakeTUIChatVoice(phase *string) *VoiceController {
	return &VoiceController{
		Toggle: func() {
			if *phase == "recording" {
				*phase = "idle"
			} else {
				*phase = "recording"
			}
		},
		Cancel: func() bool {
			if *phase != "recording" {
				return false
			}
			*phase = "idle"
			return true
		},
		Phase:          func() string { return *phase },
		Error:          func() string { return "" },
		Levels:         func() []float64 { return nil },
		ElapsedSeconds: func() int { return 0 },
		StopKeyLabel:   func() string { return "Ctrl+Q" },
	}
}

func TestTUIChatVoiceToggleAndCancel(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	phase := "idle"
	chat := t18Chat("")
	chat.Voice = fakeTUIChatVoice(&phase)

	chat.HandleKey("q", lo18Key{Input: "q", Ctrl: true})
	if phase != "recording" {
		t.Fatalf("phase = %q, want recording", phase)
	}
	frame := chat.View()
	if !strings.Contains(frame, "recording") || !strings.Contains(frame, "Ctrl+Q stop") {
		t.Fatalf("frame missing recording UI:\n%s", frame)
	}
	chat.HandleKey("", lo18Key{Escape: true})
	if phase != "idle" || strings.Contains(chat.View(), "recording") {
		t.Fatalf("Esc did not cancel recording: phase=%q", phase)
	}
}

func TestTUIChatVoiceSlashCommandTogglesWithoutSubmitting(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	phase := "idle"
	chat := t18Chat("")
	chat.Voice = fakeTUIChatVoice(&phase)
	submitted := 0
	chat.OnSubmit = func(string) { submitted++ }

	t18Send(chat, "/voice")
	t18Send(chat, "\r")
	t18Send(chat, "\r")
	if phase != "recording" {
		t.Fatalf("phase = %q, want recording", phase)
	}
	if submitted != 0 {
		t.Fatalf("slash voice submitted %d times, want 0", submitted)
	}
	if chat.InputBuffer != "" {
		t.Fatalf("InputBuffer = %q, want empty", chat.InputBuffer)
	}
	found := false
	for _, command := range chat.SlashCommands {
		if command.Name == "voice" {
			found = true
		}
	}
	if !found {
		t.Fatalf("voice command missing from slash palette")
	}
}

func TestTUIChatVoiceTranscriptFillsInputWithoutSubmitting(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	chat := t18Chat("")
	submitted := 0
	chat.OnSubmit = func(string) { submitted++ }

	chat.enqueueVoiceText("hello world")
	frame := chat.View()
	if chat.InputBuffer != "hello world" {
		t.Fatalf("InputBuffer = %q, want hello world", chat.InputBuffer)
	}
	if !strings.Contains(ansi.Strip(frame), "hello world") {
		t.Fatalf("frame missing transcript:\n%s", frame)
	}
	if submitted != 0 {
		t.Fatalf("transcript was auto-submitted %d times", submitted)
	}
}

func TestTUIChatVoiceNoRecorderError(t *testing.T) {
	t18SetLocale(t, i18n.LocaleEn)
	ClearSessionNotices()
	t.Cleanup(ClearSessionNotices)
	t.Setenv("PATH", "")
	chat := t18Chat("")

	chat.HandleKey("q", lo18Key{Input: "q", Ctrl: true})
	frame := chat.View()
	if !strings.Contains(frame, "No audio recorder found") {
		t.Fatalf("frame missing recorder error:\n%s", frame)
	}
	if strings.Contains(strings.Join(chat.composerLines(), "\n"), "No audio recorder") {
		t.Fatalf("voice error should not stay above composer:\n%s", strings.Join(chat.composerLines(), "\n"))
	}
	if len(chat.ChatHistory) != 0 {
		t.Fatalf("voice notice leaked into model history: %+v", chat.ChatHistory)
	}
	if notices := GetSessionNotices(); len(notices) != 1 || !strings.Contains(notices[0].Text, "No audio recorder found") {
		t.Fatalf("voice error should be a local session notice, got %+v", notices)
	}
	// 安装提示按平台给出：Linux 提示 parecord，macOS 提示 brew，Windows 提示 ffmpeg。
	hint := "parecord"
	switch runtime.GOOS {
	case "darwin":
		hint = "brew install sox ffmpeg"
	case "windows":
		hint = "ffmpeg"
	}
	if !strings.Contains(frame, hint) {
		t.Fatalf("frame missing install hint:\n%s", frame)
	}
	if chat.Voice.Phase() != "idle" {
		t.Fatalf("phase = %q, want idle", chat.Voice.Phase())
	}
}
