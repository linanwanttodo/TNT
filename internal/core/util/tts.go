// 文本转语音：清洗文本后以无 shell 的参数数组调用平台朗读程序。
//
// 来源：core/util/tts.ts
package util

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

// ttsKillTimeout 是 kill 后等待进程退出的上限，避免僵尸进程无限挂起。
const ttsKillTimeout = 5 * time.Second

var (
	ttsWhitespaceRe  = regexp.MustCompile(`\s+`)
	ttsUnsafeCharsRe = regexp.MustCompile(`[&|;()<>]`)
)

// TTSOS 是朗读程序所在平台（darwin/windows/linux）；为空时 TTSSetup 填入 runtime.GOOS。
var TTSOS string

// TTSNotify 在朗读开始/结束时被调用（对应 messenger.request("setTTSActive", ...)）。
var TTSNotify func(active bool)

var (
	ttsMu   sync.Mutex
	ttsCmd  *exec.Cmd
	ttsDone chan struct{}
)

// SanitizeMessageForTTS 去掉代码块与 shell 敏感字符，并把空白折叠为单个空格。
func SanitizeMessageForTTS(message string) string {
	message = RemoveCodeBlocksAndTrim(message)
	message = strings.ReplaceAll(message, `"`, "")
	message = strings.ReplaceAll(message, "`", "")
	message = strings.ReplaceAll(message, "$", "")
	message = strings.ReplaceAll(message, `\`, "")
	message = ttsUnsafeCharsRe.ReplaceAllString(message, "")
	return ttsWhitespaceRe.ReplaceAllString(strings.TrimSpace(message), " ")
}

// TTSSetup 记录当前平台。
func TTSSetup() {
	TTSOS = runtime.GOOS
}

// TTSRead 朗读一段文本；会先结束上一次朗读。
func TTSRead(message string) {
	message = SanitizeMessageForTTS(message)
	if err := TTSKill(); err != nil {
		fmt.Fprintln(os.Stderr, "Error killing TTS process:", err)
		return
	}

	osName := TTSOS
	if osName == "" {
		TTSSetup()
		osName = TTSOS
	}

	var cmd *exec.Cmd
	switch osName {
	case "darwin":
		cmd = exec.Command("say", message)
	case "windows", "win32":
		// 文本经环境变量传给 PowerShell，不会成为脚本的一部分。
		script := "Add-Type -AssemblyName System.Speech; (New-Object System.Speech.Synthesis.SpeechSynthesizer).Speak($env:TTS_MESSAGE)"
		cmd = exec.Command("powershell.exe", "-NoProfile", "-Command", script)
		cmd.Env = append(os.Environ(), "TTS_MESSAGE="+message)
	case "linux":
		cmd = exec.Command("espeak", message)
	default:
		fmt.Println("Text-to-speech is not supported on this operating system.")
		return
	}

	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "Error starting TTS process:", err)
		return
	}
	done := make(chan struct{})
	ttsMu.Lock()
	ttsCmd = cmd
	ttsDone = done
	ttsMu.Unlock()

	if TTSNotify != nil {
		TTSNotify(true)
	}
	go func() {
		_ = cmd.Wait()
		close(done)
		ttsMu.Lock()
		if ttsDone == done {
			ttsCmd = nil
			ttsDone = nil
		}
		ttsMu.Unlock()
		if TTSNotify != nil {
			TTSNotify(false)
		}
	}()
}

// TTSKill 结束当前朗读进程并等待它退出。
func TTSKill() error {
	ttsMu.Lock()
	cmd := ttsCmd
	done := ttsDone
	ttsMu.Unlock()
	if cmd == nil || done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	default:
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	timer := time.NewTimer(ttsKillTimeout)
	defer timer.Stop()
	select {
	case <-done:
		return nil
	case <-timer.C:
		pid := 0
		if cmd.Process != nil {
			pid = cmd.Process.Pid
		}
		return fmt.Errorf("Unable to kill TTS process: %d", pid)
	}
}
