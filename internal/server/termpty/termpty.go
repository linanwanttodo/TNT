// 文件说明：封装终端伪终端（PTY）的启动、读写与窗口尺寸调整，
// 供桌面宿主与服务器共用；在 PTY 不可用的平台回退到普通管道。
package termpty

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/creack/pty"
)

// ShellCommand 根据操作系统选择默认 shell 及其启动参数。
func ShellCommand() (string, []string) {
	// Windows 使用 COMSPEC 指定的命令解释器，默认 cmd.exe。
	if runtime.GOOS == "windows" {
		shell := os.Getenv("COMSPEC")
		if shell == "" {
			shell = "cmd.exe"
		}
		return shell, []string{"/Q"}
	}
	// Unix 平台优先使用 SHELL 环境变量，缺省回退到 /bin/sh。
	if shell := os.Getenv("SHELL"); shell != "" {
		return shell, nil
	}
	return "/bin/sh", nil
}

// Session 表示一个运行中的 shell 会话，统一封装 PTY 与管道回退实现。
type Session struct {
	Cmd    *exec.Cmd
	Shell  string
	pty    *os.File
	stdin  io.WriteCloser
	output io.ReadCloser
	// resize 在 PTY 模式下调整窗口大小，管道模式为空操作。
	resize func(cols, rows uint16) error
	// closePTY 释放 PTY 主端文件描述符。
	closePTY func() error
}

// Start 在指定目录启动交互式 shell，并按传入尺寸初始化终端窗口。
func Start(cwd string, cols, rows uint16) (*Session, error) {
	shell, args := ShellCommand()
	cmd := exec.Command(shell, args...)
	if cwd != "" {
		cmd.Dir = cwd
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color", "COLORTERM=truecolor")
	if cols == 0 {
		cols = 80
	}
	if rows == 0 {
		rows = 24
	}
	// 优先使用 PTY，让 shell 以交互模式运行并支持全屏程序。
	ptmx, err := pty.StartWithSize(cmd, &pty.Winsize{Cols: cols, Rows: rows})
	if err == nil {
		return &Session{
			Cmd:      cmd,
			Shell:    shell,
			pty:      ptmx,
			output:   ptmx,
			stdin:    ptmx,
			resize:   func(c, r uint16) error { return pty.Setsize(ptmx, &pty.Winsize{Cols: c, Rows: r}) },
			closePTY: func() error { return ptmx.Close() },
		}, nil
	}
	// 平台不支持 PTY（如 Windows）时回退到标准管道，保持基本交互可用。
	if !errors.Is(err, pty.ErrUnsupported) {
		return nil, err
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	pr, pw, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	cmd.Stdout = pw
	cmd.Stderr = pw
	if err := cmd.Start(); err != nil {
		_ = pr.Close()
		_ = pw.Close()
		return nil, err
	}
	_ = pw.Close()
	return &Session{
		Cmd:    cmd,
		Shell:  shell,
		stdin:  stdin,
		output: pr,
		resize: func(uint16, uint16) error { return nil },
		closePTY: func() error {
			_ = pr.Close()
			return nil
		},
	}, nil
}

// Pid 返回 shell 进程号。
func (s *Session) Pid() int {
	if s == nil || s.Cmd == nil || s.Cmd.Process == nil {
		return 0
	}
	return s.Cmd.Process.Pid
}

// Read 读取终端输出。
func (s *Session) Read(p []byte) (int, error) {
	return s.output.Read(p)
}

// Write 将输入写入终端。
func (s *Session) Write(p []byte) (int, error) {
	return s.stdin.Write(p)
}

// Resize 调整终端行列数。
func (s *Session) Resize(cols, rows uint16) error {
	if s == nil || s.resize == nil {
		return nil
	}
	if cols == 0 || rows == 0 {
		return nil
	}
	return s.resize(cols, rows)
}

// Close 关闭终端输入输出并终止 shell 进程。
func (s *Session) Close() error {
	if s == nil {
		return nil
	}
	if s.stdin != nil {
		_ = s.stdin.Close()
	}
	if s.closePTY != nil {
		_ = s.closePTY()
	}
	if s.Cmd != nil && s.Cmd.Process != nil {
		_ = s.Cmd.Process.Kill()
	}
	return nil
}

// ShellName 返回 shell 可执行文件的基础名称，用于状态展示。
func ShellName(path string) string {
	name := strings.TrimSpace(path)
	if i := strings.LastIndexAny(name, `/\\`); i >= 0 {
		name = name[i+1:]
	}
	return name
}
