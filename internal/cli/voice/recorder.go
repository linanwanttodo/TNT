// 终端语音采集：调用系统录音程序把 16kHz 单声道 WAV 写到临时文件。
// 终端没有 keyup 事件，所以用 start/stop 切换语义；找不到录音程序时只给提示，不影响其它功能。
//
// 来源：extensions/cli/src/voice/recorder.ts
package voice

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// RecorderCommand 是一个候选录音命令。
type RecorderCommand struct {
	Command string
	Args    func(outputPath string) []string
	// Stop 是让进程结束并刷新 WAV 头的方式："stdin-q" | "sigint" | "sigterm"。
	Stop string
}

func isWindowsPlatform(platform string) bool {
	return platform == "win32" || platform == "windows"
}

// RecorderCandidates 按平台返回候选录音命令，ffmpeg 在最前。
// platform 接受 TS 的 "win32" 与 Go 的 "windows"。
func RecorderCandidates(platform string) []RecorderCommand {
	var ffmpegInput []string
	switch {
	case platform == "darwin":
		ffmpegInput = []string{"-f", "avfoundation", "-i", ":0"}
	case isWindowsPlatform(platform):
		ffmpegInput = []string{"-f", "dshow", "-i", "audio=default"}
	default:
		ffmpegInput = []string{"-f", "pulse", "-i", "default"}
	}
	ffmpeg := RecorderCommand{
		Command: "ffmpeg",
		Args: func(out string) []string {
			args := []string{"-hide_banner", "-loglevel", "error"}
			args = append(args, ffmpegInput...)
			return append(args, "-ac", "1", "-ar", "16000", "-y", out)
		},
		Stop: "stdin-q",
	}
	if isWindowsPlatform(platform) {
		return []RecorderCommand{ffmpeg}
	}
	sox := RecorderCommand{
		Command: "sox",
		Args:    func(out string) []string { return []string{"-d", "-c", "1", "-r", "16000", out} },
		Stop:    "sigint",
	}
	rec := RecorderCommand{
		Command: "rec",
		Args:    func(out string) []string { return []string{"-c", "1", "-r", "16000", out} },
		Stop:    "sigint",
	}
	if platform != "linux" {
		return []RecorderCommand{ffmpeg, sox, rec}
	}
	// Linux 上优先 PulseAudio/ALSA 原生命令行，再退到 sox/rec 与 ffmpeg。
	return []RecorderCommand{
		{
			Command: "parecord",
			Args: func(out string) []string {
				return []string{"--channels=1", "--rate=16000", "--file-format=wav", out}
			},
			Stop: "sigterm",
		},
		{
			Command: "arecord",
			Args:    func(out string) []string { return []string{"-f", "S16_LE", "-c", "1", "-r", "16000", out} },
			Stop:    "sigterm",
		},
		sox,
		rec,
		ffmpeg,
	}
}

// NoRecorderError 返回找不到录音程序时的提示，按平台给出可安装的包或工具。
func NoRecorderError(platform string) error {
	switch {
	case platform == "linux":
		return errors.New("No audio recorder found. Install one to use voice input: parecord (pulseaudio-utils), arecord (alsa-utils), sox, or ffmpeg.")
	case platform == "darwin":
		return errors.New("No audio recorder found. Install one to use voice input: sox or ffmpeg (brew install sox ffmpeg).")
	default:
		return errors.New("No audio recorder found. Install ffmpeg to use voice input.")
	}
}

func commandExists(command string) bool {
	exts := []string{""}
	if isWindowsPlatform(runtime.GOOS) {
		exts = []string{".exe", ".cmd", ".bat", ""}
	}
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		for _, ext := range exts {
			info, err := os.Stat(filepath.Join(dir, command+ext))
			if err != nil || info.IsDir() {
				continue
			}
			// Unix 上要求可执行位；Windows 只看文件存在。
			if isWindowsPlatform(runtime.GOOS) || info.Mode()&0o111 != 0 {
				return true
			}
		}
	}
	return false
}

// PcmLevel 返回 16-bit 小端 PCM 字节的归一化 RMS 电平（0..1）。
func PcmLevel(bytes []byte) float64 {
	sampleCount := len(bytes) / 2
	if sampleCount == 0 {
		return 0
	}
	sum := 0.0
	for i := 0; i < sampleCount; i++ {
		sample := float64(int16(binary.LittleEndian.Uint16(bytes[i*2:i*2+2]))) / 32768
		sum += sample * sample
	}
	return math.Min(1, math.Sqrt(sum/float64(sampleCount))*3)
}

// RecorderExitInfo 是录音进程提前退出的原因。
type RecorderExitInfo struct {
	Code   *int
	Signal string
}

// RecorderEvents 是录音过程事件。
type RecorderEvents struct {
	// OnAutoStop 在到达最长录音时长时触发，此时录音已完整落盘。
	OnAutoStop func()
	// OnEarlyExit 在 stop() 之前进程自己退出（设备丢失、权限被收回、崩溃）时触发；
	// 已采集的音频仍在磁盘上，调用方决定是否转写，但不能静默丢弃。
	OnEarlyExit func(info RecorderExitInfo)
}

// VoiceRecorderProcess 管理一次录音进程。
type VoiceRecorderProcess struct {
	mu            sync.Mutex
	child         *exec.Cmd
	stdin         io.WriteCloser
	exited        chan struct{}
	outputPath    string
	candidate     *RecorderCommand
	autoStopTimer *time.Timer
	stopRequested bool
	events        RecorderEvents
}

// Recording 报告是否正在录音。
func (r *VoiceRecorderProcess) Recording() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.child != nil
}

// ReadLevel 读取最近写入的 PCM 帧电平，让电平条反映麦克风而不是计时器。
// 录音程序会缓冲写入，读数可能略有滞后。
func (r *VoiceRecorderProcess) ReadLevel() float64 {
	r.mu.Lock()
	outputPath := r.outputPath
	r.mu.Unlock()
	if outputPath == "" {
		return 0
	}
	file, err := os.Open(outputPath)
	if err != nil {
		return 0
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() <= 44 {
		return 0
	}
	tailBytes := int(math.Min(4096, float64(info.Size()-44)))
	buffer := make([]byte, tailBytes)
	if _, err := file.ReadAt(buffer, info.Size()-int64(tailBytes)); err != nil {
		return 0
	}
	return PcmLevel(buffer)
}

// Start 开始录音；maxSeconds 是自动停止上限，<=0 时按 120 秒。
func (r *VoiceRecorderProcess) Start(maxSeconds int, events RecorderEvents) error {
	if maxSeconds <= 0 {
		maxSeconds = 120
	}
	r.mu.Lock()
	r.events = events
	r.stopRequested = false
	if r.child != nil {
		r.mu.Unlock()
		return nil
	}
	var candidate *RecorderCommand
	for _, option := range RecorderCandidates(runtime.GOOS) {
		if commandExists(option.Command) {
			chosen := option
			candidate = &chosen
			break
		}
	}
	if candidate == nil {
		r.mu.Unlock()
		return NoRecorderError(runtime.GOOS)
	}
	outputPath := filepath.Join(os.TempDir(), fmt.Sprintf("tnt-voice-%d-%d.wav", os.Getpid(), time.Now().UnixMilli()))
	cmd := exec.Command(candidate.Command, candidate.Args(outputPath)...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		r.mu.Unlock()
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		// 对应 TS spawn 的 error 事件：进程没起来也按提前退出通知调用方。
		r.mu.Unlock()
		if events.OnEarlyExit != nil {
			events.OnEarlyExit(RecorderExitInfo{})
		}
		return nil
	}
	exited := make(chan struct{})
	r.child = cmd
	r.stdin = stdin
	r.exited = exited
	r.outputPath = outputPath
	r.candidate = candidate
	r.mu.Unlock()

	go func() {
		waitErr := cmd.Wait()
		close(exited)
		r.mu.Lock()
		if r.child != cmd {
			// stop() 已接管这次进程；退出信息由它自己读取。
			r.mu.Unlock()
			return
		}
		r.child = nil
		if r.autoStopTimer != nil {
			r.autoStopTimer.Stop()
			r.autoStopTimer = nil
		}
		stopRequested := r.stopRequested
		listeners := r.events
		r.mu.Unlock()
		if stopRequested {
			return
		}
		info := exitInfoFrom(waitErr)
		if listeners.OnEarlyExit != nil {
			listeners.OnEarlyExit(info)
		}
	}()

	timer := time.AfterFunc(time.Duration(maxSeconds)*time.Second, func() {
		r.mu.Lock()
		listener := r.events.OnAutoStop
		r.mu.Unlock()
		if listener != nil {
			listener()
		}
	})
	r.mu.Lock()
	r.autoStopTimer = timer
	r.mu.Unlock()
	return nil
}

func exitInfoFrom(err error) RecorderExitInfo {
	if err == nil {
		zero := 0
		return RecorderExitInfo{Code: &zero}
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		code := exitErr.ExitCode()
		if code >= 0 {
			return RecorderExitInfo{Code: &code}
		}
		return RecorderExitInfo{Signal: exitErr.Error()}
	}
	return RecorderExitInfo{}
}

// Stop 停止录音并返回 WAV 字节；取消时返回空。
func (r *VoiceRecorderProcess) Stop(cancel bool) []byte {
	r.mu.Lock()
	r.stopRequested = true
	child := r.child
	stdin := r.stdin
	exited := r.exited
	outputPath := r.outputPath
	candidate := r.candidate
	r.child = nil
	r.stdin = nil
	r.exited = nil
	r.outputPath = ""
	if r.autoStopTimer != nil {
		r.autoStopTimer.Stop()
		r.autoStopTimer = nil
	}
	r.mu.Unlock()
	if outputPath == "" {
		return nil
	}
	readOutput := func() []byte {
		if cancel {
			return nil
		}
		data, err := os.ReadFile(outputPath)
		if err != nil {
			return nil
		}
		return data
	}
	if child == nil {
		// 录音进程已自行退出（提前退出 / 自动停止竞态）：音频仍在磁盘上。
		defer os.Remove(outputPath)
		return readOutput()
	}
	if candidate != nil {
		switch candidate.Stop {
		case "stdin-q":
			if stdin != nil {
				_, _ = stdin.Write([]byte("q"))
				_ = stdin.Close()
			}
		case "sigint":
			_ = child.Process.Signal(os.Interrupt)
		default:
			_ = child.Process.Signal(syscall.SIGTERM)
		}
	} else {
		_ = child.Process.Signal(syscall.SIGTERM)
	}
	if exited != nil {
		select {
		case <-exited:
		case <-time.After(3 * time.Second):
			_ = child.Process.Kill()
		}
	}
	defer os.Remove(outputPath)
	return readOutput()
}
