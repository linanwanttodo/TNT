// 把选中文本复制到剪贴板。
// 每次复制同时尝试两条通道：OSC 52 让终端设置剪贴板（SSH/容器里唯一可行的路径），
// 平台辅助命令（pbcopy/clip/wl-copy/xclip/xsel）写入本机剪贴板。
// 两条都不通时把文本写到私有临时文件并返回路径，使没有 OSC 52 的终端只是多一步而不是丢内容。
//
// 来源：extensions/cli/src/utils/clipboardText.ts
package utils

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/google/uuid"
)

// OSC52MaxPayload 是终端接受 OSC 52 载荷的上限，超过则不发送。
const OSC52MaxPayload = 100_000

// CopyChannel 是成功写入文本的通道。
type CopyChannel string

const (
	CopyChannelOSC52  CopyChannel = "osc52"
	CopyChannelNative CopyChannel = "native"
	CopyChannelFile   CopyChannel = "file"
)

// CopyOutcome 记录哪些通道接受了文本。
type CopyOutcome struct {
	Channels []CopyChannel
	// File 是任何剪贴板都不可达时文本落盘的路径。
	File string
}

// ClipboardCommand 描述一个平台剪贴板读写命令。
type ClipboardCommand struct {
	Command string
	Args    []string
}

func processEnvMap() map[string]string {
	env := os.Environ()
	out := make(map[string]string, len(env))
	for _, entry := range env {
		if key, value, ok := strings.Cut(entry, "="); ok {
			out[key] = value
		}
	}
	return out
}

func resolvePlatform(platform string) string {
	if platform == "" {
		return runtime.GOOS
	}
	return platform
}

func isWindowsPlatform(platform string) bool {
	return platform == "win32" || platform == "windows"
}

func resolveEnv(env map[string]string) map[string]string {
	if env == nil {
		return processEnvMap()
	}
	return env
}

// Osc52Sequence 返回复制 text 的 OSC 52 序列；ok=false 表示文本过大，终端不会接受。
// tmux 与 screen 需要各自的多路复用器透传包装；tmux 还要求载荷里的每个 ESC 都加倍。
func Osc52Sequence(text string, env map[string]string) (string, bool) {
	payload := base64.StdEncoding.EncodeToString([]byte(text))
	if len(payload) > OSC52MaxPayload {
		return "", false
	}

	sequence := "\x1b]52;c;" + payload + "\x07"
	if resolveEnv(env)["TMUX"] != "" {
		return "\x1bPtmux;\x1b" + strings.ReplaceAll(sequence, "\x1b", "\x1b\x1b") + "\x1b\\", true
	}
	if resolveEnv(env)["STY"] != "" {
		return "\x1bP" + sequence + "\x1b\\", true
	}
	return sequence, true
}

// NativeClipboardCommands 返回要尝试的平台剪贴板写入命令，最具体的排前面。
func NativeClipboardCommands(env map[string]string, platform string) []ClipboardCommand {
	platform = resolvePlatform(platform)
	env = resolveEnv(env)
	if platform == "darwin" {
		return []ClipboardCommand{{Command: "pbcopy"}}
	}
	if isWindowsPlatform(platform) {
		return []ClipboardCommand{{Command: "clip"}}
	}
	if platform != "linux" {
		return nil
	}

	commands := []ClipboardCommand{}
	if env["WAYLAND_DISPLAY"] != "" {
		commands = append(commands, ClipboardCommand{Command: "wl-copy"})
	}
	if env["DISPLAY"] != "" {
		commands = append(commands, ClipboardCommand{Command: "xclip", Args: []string{"-selection", "clipboard"}})
	}
	commands = append(commands, ClipboardCommand{Command: "xsel", Args: []string{"--clipboard", "--input"}})
	return commands
}

func writeClipboardCommand(command ClipboardCommand, text string, timeoutMs int64) bool {
	if timeoutMs <= 0 {
		timeoutMs = 2000
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, command.Command, command.Args...)
	// stderr left nil (/dev/null): io.Discard would make os/exec build a pipe
	// that the daemonized xclip inherits, leaving Wait blocked forever.
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return false
	}
	if err := cmd.Start(); err != nil {
		return false
	}
	go func() {
		_, _ = io.WriteString(stdin, text)
		_ = stdin.Close()
	}()
	if err := cmd.Wait(); err != nil {
		return false
	}
	return ctx.Err() == nil
}

func writeFallbackFile(text string, directory string) (string, error) {
	target := directory
	if target == "" {
		created, err := os.MkdirTemp(os.TempDir(), "tnt-copy-")
		if err != nil {
			return "", err
		}
		target = created
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		return "", err
	}
	file := filepath.Join(target, "selection-"+uuid.NewString()+".txt")
	// O_EXCL：文件名唯一，绝不覆盖已有文件。
	f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return "", err
	}
	if _, err := f.WriteString(text); err != nil {
		_ = f.Close()
		return "", err
	}
	if err := f.Close(); err != nil {
		return "", err
	}
	return file, nil
}

// CopyOptions 是 CopyText 的可选参数；测试可替换写入与命令执行。
type CopyOptions struct {
	Env      map[string]string
	Platform string
	// FallbackDirectory 是两条剪贴板通道都失败时文本落盘的目录。
	FallbackDirectory string
	// Write 写出 OSC 52 请求，测试可替换。
	Write func(data string)
	// Run 执行一个平台辅助命令，测试可替换。
	Run func(command ClipboardCommand, text string) bool
}

// CopyText 通过所有可用通道复制 text，并报告实际接受的通道。
// 失败通道保持静默：剪贴板写入绝不能把异常抛进按键处理。
func CopyText(text string, options CopyOptions) (CopyOutcome, error) {
	env := resolveEnv(options.Env)
	platform := resolvePlatform(options.Platform)
	run := options.Run
	if run == nil {
		run = func(command ClipboardCommand, value string) bool {
			return writeClipboardCommand(command, value, 2000)
		}
	}
	write := options.Write
	if write == nil {
		write = func(data string) { _, _ = os.Stdout.WriteString(data) }
	}
	channels := []CopyChannel{}

	sequence := ""
	if env["TNT_OSC_CLIPBOARD"] != "0" {
		if seq, ok := Osc52Sequence(text, env); ok {
			sequence = seq
		}
	}
	if sequence != "" {
		// 关闭的 stdout 说明应用正在退出，由文件兜底接管。
		write(sequence)
		channels = append(channels, CopyChannelOSC52)
	}

	for _, command := range NativeClipboardCommands(env, platform) {
		if run(command, text) {
			channels = append(channels, CopyChannelNative)
			break
		}
	}

	if len(channels) > 0 {
		return CopyOutcome{Channels: channels}, nil
	}

	file, err := writeFallbackFile(text, options.FallbackDirectory)
	if err != nil {
		return CopyOutcome{}, err
	}
	return CopyOutcome{Channels: []CopyChannel{CopyChannelFile}, File: file}, nil
}

// NativeClipboardReadCommands 返回要尝试的平台剪贴板读取命令，最具体的排前面。
func NativeClipboardReadCommands(env map[string]string, platform string) []ClipboardCommand {
	platform = resolvePlatform(platform)
	env = resolveEnv(env)
	if platform == "darwin" {
		return []ClipboardCommand{{Command: "pbpaste"}}
	}
	if isWindowsPlatform(platform) {
		return []ClipboardCommand{{Command: "powershell", Args: []string{"-NoProfile", "-Command", "Get-Clipboard"}}}
	}
	if platform != "linux" {
		return nil
	}

	commands := []ClipboardCommand{}
	if env["WAYLAND_DISPLAY"] != "" {
		commands = append(commands, ClipboardCommand{Command: "wl-paste", Args: []string{"--no-newline"}})
	}
	if env["DISPLAY"] != "" {
		commands = append(commands, ClipboardCommand{Command: "xclip", Args: []string{"-selection", "clipboard", "-o"}})
	}
	commands = append(commands, ClipboardCommand{Command: "xsel", Args: []string{"--clipboard", "--output"}})
	return commands
}

func readClipboardCommand(command ClipboardCommand, timeoutMs int64) (string, bool) {
	if timeoutMs <= 0 {
		timeoutMs = 2000
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(timeoutMs)*time.Millisecond)
	defer cancel()

	cmd := exec.CommandContext(ctx, command.Command, command.Args...)
	cmd.Stdin = nil
	cmd.Stderr = io.Discard
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Start(); err != nil {
		return "", false
	}
	if err := cmd.Wait(); err != nil {
		return "", false
	}
	if ctx.Err() != nil {
		return "", false
	}
	return out.String(), true
}

// ReadClipboardOptions 是 ReadClipboardText 的可选参数。
type ReadClipboardOptions struct {
	Env      map[string]string
	Platform string
	// Run 读取一个辅助命令的 stdout，测试可替换。
	Run func(command ClipboardCommand) (string, bool)
}

// ReadClipboardText 从平台剪贴板读取纯文本；没有辅助命令应答时 ok=false。
func ReadClipboardText(options ReadClipboardOptions) (string, bool) {
	env := resolveEnv(options.Env)
	platform := resolvePlatform(options.Platform)
	run := options.Run
	if run == nil {
		run = func(command ClipboardCommand) (string, bool) {
			return readClipboardCommand(command, 2000)
		}
	}
	for _, command := range NativeClipboardReadCommands(env, platform) {
		text, ok := run(command)
		if ok && text != "" {
			return text, true
		}
	}
	return "", false
}
