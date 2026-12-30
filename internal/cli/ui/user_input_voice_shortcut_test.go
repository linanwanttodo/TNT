// 语音输入快捷键测试：Ctrl+Q 开始录音、Esc 取消，Ctrl+Space 默认不占用。
// 来源：extensions/cli/src/ui/UserInput.voiceShortcut.test.tsx
package ui

import (
	"strings"
	"testing"
	"time"
)

type ui183FakeVoice struct {
	phase string
	err   string
	label string
}

func newUI183VoiceController(fake *ui183FakeVoice) *VoiceController {
	if fake.phase == "" {
		fake.phase = "idle"
	}
	if fake.label == "" {
		fake.label = "Ctrl+Q"
	}
	return &VoiceController{
		Toggle: func() {
			if fake.phase == "recording" {
				fake.phase = "idle"
			} else {
				fake.phase = "recording"
			}
		},
		Cancel: func() bool {
			if fake.phase != "recording" {
				return false
			}
			fake.phase = "idle"
			return true
		},
		Phase:          func() string { return fake.phase },
		Error:          func() string { return fake.err },
		Levels:         func() []float64 { return nil },
		ElapsedSeconds: func() int { return 0 },
		StopKeyLabel:   func() string { return fake.label },
	}
}

func TestComposerVoiceShortcut(t *testing.T) {
	t.Run("starts recording on Ctrl+Q and cancels with Esc", func(t *testing.T) {
		fake := &ui183FakeVoice{}
		h := newUI183Composer(t, func(opts *UserInputOptions) {
			opts.Voice = newUI183VoiceController(fake)
		})
		h.feed("\u0011") // Ctrl+Q
		frame := h.frame()
		if !strings.Contains(frame, "recording") || !strings.Contains(frame, "Ctrl+Q stop") {
			t.Fatalf("frame:\n%s", frame)
		}
		h.pressEscape()
		if strings.Contains(h.frame(), "recording") {
			t.Fatalf("frame:\n%s", h.frame())
		}
	})

	t.Run("does not claim Ctrl+Space or swallow typed input by default", func(t *testing.T) {
		fake := &ui183FakeVoice{}
		h := newUI183Composer(t, func(opts *UserInputOptions) {
			opts.Voice = newUI183VoiceController(fake)
		})
		h.feed("\u0000") // Ctrl+Space
		time.Sleep(50 * time.Millisecond)
		if strings.Contains(h.frame(), "recording") {
			t.Fatalf("frame:\n%s", h.frame())
		}
		h.feed("hello")
		h.waitFrame(func(f string) bool { return strings.Contains(f, "hello") })
	})

	t.Run("uses a keybindings.json override for voice input", func(t *testing.T) {
		t.Skip("keybindings.json 加载由子批次 18.4 的 key/keyBindings 提供，Go 侧尚未接入 composer")
	})
}
