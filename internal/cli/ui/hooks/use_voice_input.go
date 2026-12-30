// 终端 composer 的语音输入开关：Ctrl+Space 开始，再按一次停止并转写，Escape 取消。
// 文本插入编辑点而不是自动发送。终端没有 keyup，无法做按住说话。
//
// 来源：extensions/cli/src/ui/hooks/useVoiceInput.ts
package hooks

import (
	"fmt"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/voice"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
)

// VoiceInputPhase 是语音输入阶段。
type VoiceInputPhase string

const (
	VoiceInputPhaseIdle         VoiceInputPhase = "idle"
	VoiceInputPhaseRecording    VoiceInputPhase = "recording"
	VoiceInputPhaseTranscribing VoiceInputPhase = "transcribing"
)

// VoiceInputOptions 是语音输入的开关与文本回调。
type VoiceInputOptions struct {
	Enabled bool
	OnText  func(text string)
}

// VoiceInput 是 useVoiceInput 的状态对象。
type VoiceInput struct {
	mu             sync.Mutex
	enabled        bool
	onText         func(string)
	onChange       func()
	phase          VoiceInputPhase
	err            *string
	elapsedSeconds int
	levels         []float64
	recorder       *voice.VoiceRecorderProcess
	startedAt      int64
	mounted        bool
	stopTimers     chan struct{}
}

// UseVoiceInput 创建语音输入状态对象并开始挂载。
func UseVoiceInput(options VoiceInputOptions) *VoiceInput {
	return &VoiceInput{
		enabled: options.Enabled,
		onText:  options.OnText,
		phase:   VoiceInputPhaseIdle,
		levels:  []float64{},
		mounted: true,
	}
}

// OnChange 注册状态变化回调（对应宿主重渲染）。
func (v *VoiceInput) OnChange(callback func()) {
	v.mu.Lock()
	v.onChange = callback
	v.mu.Unlock()
}

// SetEnabled 更新语音输入是否启用。
func (v *VoiceInput) SetEnabled(enabled bool) {
	v.mu.Lock()
	v.enabled = enabled
	v.mu.Unlock()
}

func (v *VoiceInput) notify() {
	v.mu.Lock()
	cb := v.onChange
	v.mu.Unlock()
	if cb != nil {
		cb()
	}
}

func (v *VoiceInput) setPhase(phase VoiceInputPhase) {
	v.mu.Lock()
	v.phase = phase
	v.mu.Unlock()
	v.notify()
}

func (v *VoiceInput) setError(message string) {
	value := message
	v.mu.Lock()
	if message == "" {
		v.err = nil
	} else {
		v.err = &value
	}
	v.mu.Unlock()
	v.notify()
}

// Phase 返回当前阶段。
func (v *VoiceInput) Phase() VoiceInputPhase {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.phase
}

// Error 返回当前错误文案；无错误时返回 nil。
func (v *VoiceInput) Error() *string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.err == nil {
		return nil
	}
	copy := *v.err
	return &copy
}

// ElapsedSeconds 返回录音已持续秒数。
func (v *VoiceInput) ElapsedSeconds() int {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.elapsedSeconds
}

// Levels 返回最近的电平采样。
func (v *VoiceInput) Levels() []float64 {
	v.mu.Lock()
	defer v.mu.Unlock()
	return append([]float64(nil), v.levels...)
}

func (v *VoiceInput) stopTimersLocked() {
	if v.stopTimers != nil {
		close(v.stopTimers)
		v.stopTimers = nil
	}
}

func (v *VoiceInput) startTimersLocked() {
	stop := make(chan struct{})
	v.stopTimers = stop
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				v.mu.Lock()
				elapsed := int((time.Now().UnixMilli() - v.startedAt) / 1000)
				v.elapsedSeconds = elapsed
				v.mu.Unlock()
				v.notify()
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(120 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case <-ticker.C:
				v.mu.Lock()
				level := 0.0
				if v.recorder != nil {
					level = v.recorder.ReadLevel()
				}
				kept := v.levels
				if len(kept) > 11 {
					kept = kept[len(kept)-11:]
				}
				v.levels = append(append([]float64(nil), kept...), level)
				v.mu.Unlock()
				v.notify()
			}
		}
	}()
}

func (v *VoiceInput) finishRecording(notice string) {
	v.mu.Lock()
	recorder := v.recorder
	if recorder == nil {
		v.mu.Unlock()
		return
	}
	v.recorder = nil
	v.phase = VoiceInputPhaseTranscribing
	v.stopTimersLocked()
	v.mu.Unlock()
	v.notify()

	if recorder == nil {
		return
	}
	wav := recorder.Stop(false)
	v.mu.Lock()
	mounted := v.mounted
	v.mu.Unlock()
	if !mounted {
		return
	}
	if len(wav) == 0 {
		v.mu.Lock()
		v.phase = VoiceInputPhaseIdle
		v.mu.Unlock()
		if notice == "" {
			notice = i18n.T("voice.noAudio", nil)
		}
		v.setError(notice)
		return
	}
	result := voice.TranscribeWav(voice.VoiceTranscribeDeps{Locale: string(i18n.GetLocale())}, wav)
	v.mu.Lock()
	mounted = v.mounted
	v.phase = VoiceInputPhaseIdle
	onText := v.onText
	v.mu.Unlock()
	if !mounted {
		return
	}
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
}

// Toggle 对应 Ctrl+Space：按当前阶段开始、停止或忽略。
func (v *VoiceInput) Toggle() {
	v.mu.Lock()
	enabled := v.enabled
	phase := v.phase
	v.mu.Unlock()
	if !enabled {
		return
	}
	if phase == VoiceInputPhaseTranscribing {
		return
	}
	if phase == VoiceInputPhaseRecording {
		v.finishRecording("")
		return
	}
	v.setError("")
	recorder := &voice.VoiceRecorderProcess{}
	// 先赋值再 start，提前退出事件才能找到它。
	v.mu.Lock()
	v.recorder = recorder
	v.mu.Unlock()
	startErr := recorder.Start(120, voice.RecorderEvents{
		OnAutoStop: func() {
			v.finishRecording(i18n.T("voice.limitReached", nil))
		},
		OnEarlyExit: func(info voice.RecorderExitInfo) {
			reason := info.Signal
			if reason == "" {
				if info.Code != nil {
					reason = fmt.Sprintf("code %d", *info.Code)
				} else {
					reason = "code unknown"
				}
			}
			v.finishRecording(fmt.Sprintf("Recorder exited early (%s); transcribing what was captured.", reason))
		},
	})
	if startErr != nil {
		v.mu.Lock()
		v.recorder = nil
		v.mu.Unlock()
		v.setError(startErr.Error())
		return
	}
	v.mu.Lock()
	v.startedAt = time.Now().UnixMilli()
	v.elapsedSeconds = 0
	v.levels = []float64{}
	v.phase = VoiceInputPhaseRecording
	v.stopTimersLocked()
	v.startTimersLocked()
	v.mu.Unlock()
	v.notify()
}

// Cancel 取消录音；只有正在录音时返回 true。
func (v *VoiceInput) Cancel() bool {
	v.mu.Lock()
	if v.phase != VoiceInputPhaseRecording {
		v.mu.Unlock()
		return false
	}
	recorder := v.recorder
	v.recorder = nil
	v.phase = VoiceInputPhaseIdle
	v.stopTimersLocked()
	v.mu.Unlock()
	go func() {
		if recorder != nil {
			recorder.Stop(true)
		}
	}()
	v.notify()
	return true
}

// Close 卸载清理：绝不留下占用麦克风的录音进程。
func (v *VoiceInput) Close() {
	v.mu.Lock()
	v.mounted = false
	recorder := v.recorder
	v.recorder = nil
	v.stopTimersLocked()
	v.mu.Unlock()
	go func() {
		if recorder != nil {
			recorder.Stop(true)
		}
	}()
}
