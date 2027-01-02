// TUI 语音输入控制器：用系统录音命令录音，交给 voice.TranscribeWav 转写，
// 文本通过回调写回输入框而不是自动提交。终端没有 keyup，所以是开始/停止切换。
package ui

import (
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/voice"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

type tuiVoice struct {
	mu        sync.Mutex
	phase     string
	err       string
	elapsed   int
	levels    []float64
	recorder  *voice.VoiceRecorderProcess
	startedAt time.Time
	stop      chan struct{}
	onText    func(string)
}

// newTUIChatVoice 构造挂在 TUIChat 上的语音控制器。
func newTUIChatVoice(onText func(string)) *VoiceController {
	v := &tuiVoice{phase: "idle", levels: []float64{}, onText: onText}
	return &VoiceController{
		Toggle:         v.toggle,
		Cancel:         v.cancel,
		Phase:          func() string { v.mu.Lock(); defer v.mu.Unlock(); return v.phase },
		Error:          func() string { v.mu.Lock(); defer v.mu.Unlock(); return v.err },
		ClearError:     func() { v.setError("") },
		Levels:         func() []float64 { v.mu.Lock(); defer v.mu.Unlock(); return append([]float64(nil), v.levels...) },
		ElapsedSeconds: func() int { v.mu.Lock(); defer v.mu.Unlock(); return v.elapsed },
		StopKeyLabel:   func() string { return "Ctrl+Q" },
	}
}

func (v *tuiVoice) setError(message string) {
	v.mu.Lock()
	v.err = message
	v.mu.Unlock()
}

func (v *tuiVoice) stopTimerLocked() {
	if v.stop != nil {
		close(v.stop)
		v.stop = nil
	}
}

func (v *tuiVoice) toggle() {
	v.mu.Lock()
	phase := v.phase
	v.mu.Unlock()
	if phase == "transcribing" {
		return
	}
	if phase == "recording" {
		v.finish("")
		return
	}
	v.setError("")
	recorder := &voice.VoiceRecorderProcess{}
	// 先赋值再 start，提前退出事件才能找到它。
	v.mu.Lock()
	v.recorder = recorder
	v.mu.Unlock()
	err := recorder.Start(120, voice.RecorderEvents{
		OnAutoStop: func() {
			v.finish(i18n.T("voice.limitReached", nil))
		},
		OnEarlyExit: func(info voice.RecorderExitInfo) {
			reason := info.Signal
			if reason == "" {
				if info.Code != nil {
					reason = i18n.T("voice.recorderCode", map[string]any{"code": *info.Code})
				} else {
					reason = i18n.T("voice.recorderCodeUnknown", nil)
				}
			}
			v.finish(i18n.T("voice.recorderExited", map[string]any{"code": reason}))
		},
	})
	if err != nil {
		v.mu.Lock()
		v.recorder = nil
		v.mu.Unlock()
		v.setError(err.Error())
		return
	}
	v.mu.Lock()
	// 启动期间进程可能已经提前退出并进入转写阶段，此时不再覆盖状态。
	if v.recorder != recorder {
		v.mu.Unlock()
		return
	}
	v.startedAt = time.Now()
	v.elapsed = 0
	v.levels = []float64{}
	v.phase = "recording"
	stop := make(chan struct{})
	v.stop = stop
	v.mu.Unlock()
	go v.tick(stop)
}

func (v *tuiVoice) tick(stop chan struct{}) {
	ticker := time.NewTicker(120 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			v.mu.Lock()
			recorder := v.recorder
			v.elapsed = int(time.Since(v.startedAt).Seconds())
			level := 0.0
			if recorder != nil {
				level = recorder.ReadLevel()
			}
			kept := v.levels
			if len(kept) > 11 {
				kept = kept[len(kept)-11:]
			}
			v.levels = append(append([]float64(nil), kept...), level)
			v.mu.Unlock()
		}
	}
}

func (v *tuiVoice) finish(notice string) {
	v.mu.Lock()
	recorder := v.recorder
	if recorder == nil {
		v.mu.Unlock()
		return
	}
	v.recorder = nil
	v.phase = "transcribing"
	v.stopTimerLocked()
	v.mu.Unlock()

	wav := recorder.Stop(false)
	go func() {
		if len(wav) == 0 {
			v.mu.Lock()
			v.phase = "idle"
			v.mu.Unlock()
			if notice == "" {
				notice = i18n.T("voice.noAudio", nil)
			}
			v.setError(notice)
			return
		}
		result := voice.TranscribeWav(voice.VoiceTranscribeDeps{Locale: string(i18n.GetLocale())}, wav)
		v.mu.Lock()
		v.phase = "idle"
		onText := v.onText
		v.mu.Unlock()
		if result.Error != "" {
			v.setError(result.Error)
			return
		}
		if result.Text != "" {
			// 提示与插入的文本一并保留，读者才知道录音为何自行停下。
			v.setError(notice)
			if onText != nil {
				onText(result.Text)
			}
			return
		}
		if notice == "" {
			notice = i18n.T("voice.noSpeech", nil)
		}
		v.setError(notice)
	}()
}

func (v *tuiVoice) cancel() bool {
	v.mu.Lock()
	if v.phase != "recording" {
		v.mu.Unlock()
		return false
	}
	recorder := v.recorder
	v.recorder = nil
	v.phase = "idle"
	v.stopTimerLocked()
	v.mu.Unlock()
	go func() {
		if recorder != nil {
			recorder.Stop(true)
		}
	}()
	return true
}
