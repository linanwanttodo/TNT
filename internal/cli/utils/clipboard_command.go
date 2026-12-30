// 剪贴板辅助命令执行器：不经过 shell 直接启动子进程并读取 stdout。
// 返回 ok=false 表示命令缺失、超时、超过缓冲上限或非零退出；ok=true 且空切片表示成功返回空内容。
//
// 来源：extensions/cli/src/utils/clipboardCommand.ts
package utils

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"time"
)

// ClipboardCommandOptions 是执行剪贴板辅助命令的可选参数。
type ClipboardCommandOptions struct {
	TimeoutMs      int64
	MaxBufferBytes int64
	// Env 是给子进程的额外环境变量。值只作为子进程数据，不会进入命令行。
	Env map[string]string
}

const (
	defaultClipboardTimeoutMs = 3000
	defaultClipboardMaxBuffer = 50 * 1024 * 1024
)

// RunClipboardCommand 以无 shell 方式运行剪贴板辅助命令并返回其 stdout 字节。
// ok=false 对应 TS 的 undefined；([]byte{}, true) 对应成功的空 Buffer。
func RunClipboardCommand(command string, args []string, options ClipboardCommandOptions) ([]byte, bool) {
	timeout := time.Duration(options.TimeoutMs) * time.Millisecond
	if options.TimeoutMs <= 0 {
		timeout = defaultClipboardTimeoutMs * time.Millisecond
	}
	maxBytes := options.MaxBufferBytes
	if maxBytes <= 0 {
		maxBytes = defaultClipboardMaxBuffer
	}

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, command, args...)
	// TS 的 stdio: ["ignore", "pipe", "ignore"]：stdin 关闭，stderr 丢弃。
	cmd.Stdin = nil
	cmd.Stderr = io.Discard
	if len(options.Env) > 0 {
		env := os.Environ()
		for key, value := range options.Env {
			env = append(env, key+"="+value)
		}
		cmd.Env = env
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false
	}
	if err := cmd.Start(); err != nil {
		return nil, false
	}

	var buf bytes.Buffer
	chunk := make([]byte, 32*1024)
	overflow := false
	for {
		n, readErr := stdout.Read(chunk)
		if n > 0 {
			if int64(buf.Len()+n) > maxBytes {
				overflow = true
				cancel()
				_ = cmd.Process.Kill()
				break
			}
			buf.Write(chunk[:n])
		}
		if readErr != nil {
			break
		}
	}

	waitErr := cmd.Wait()
	if overflow || waitErr != nil || ctx.Err() != nil {
		return nil, false
	}
	if buf.Len() == 0 {
		return []byte{}, true
	}
	return buf.Bytes(), true
}
