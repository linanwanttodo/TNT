// TUI 输出守卫：渲染期间把写到 stderr 的依赖输出收进日志，避免打乱当前帧，
// 并让渲染耗时进入流式节流采样。
// 来源：extensions/cli/src/ui/utils/tuiOutput.ts
package utils

import (
	"bufio"
	"io"
	"os"
	"strings"
	"sync"
	"unicode"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RenderMetrics 是一次渲染的指标（对应 Ink 传给 onRender 的 metrics）。
type RenderMetrics struct {
	// RenderTimeMs 是本次渲染耗时（毫秒）。
	RenderTimeMs float64
}

// TuiRenderOptions 是交给渲染器的选项（对应 Ink RenderOptions 中 TNT 用到的部分）。
type TuiRenderOptions struct {
	// Stderr 是渲染器可安全使用的 stderr（不经过日志重定向）。
	Stderr   io.Writer
	OnRender func(metrics RenderMetrics)
}

// TuiRenderFunc 启动 TUI 并返回卸载函数；Go 侧没有 Ink 的 render()，
// 实际的 Bubble Tea program 构造由调用方注入。
type TuiRenderFunc func(options TuiRenderOptions) (unmount func(), err error)

// RenderGuardedTui 在输出守卫的保护下渲染 TUI：
// 渲染期间依赖写向 stderr 的内容被记入日志，渲染耗时记入节流采样；
// 卸载或启动失败时恢复输出通道。
func RenderGuardedTui(render TuiRenderFunc, options ...TuiRenderOptions) (func(), error) {
	guard := GuardTuiOutput()
	opts := TuiRenderOptions{}
	if len(options) > 0 {
		opts = options[0]
	}
	userOnRender := opts.OnRender
	opts.Stderr = guard.Stderr
	opts.OnRender = func(metrics RenderMetrics) {
		RecordRenderTime(metrics.RenderTimeMs)
		if userOnRender != nil {
			userOnRender(metrics)
		}
	}

	unmountInner, err := render(opts)
	if err != nil {
		guard.Restore()
		return nil, err
	}

	var once sync.Once
	return func() {
		once.Do(func() {
			defer guard.Restore()
			if unmountInner != nil {
				unmountInner()
			}
		})
	}, nil
}

// TuiOutputGuard 是 GuardTuiOutput 返回的守卫句柄。
type TuiOutputGuard struct {
	// Stderr 是渲染器应使用的原始 stderr 写入器。
	Stderr  io.Writer
	once    sync.Once
	restore func()
}

// Restore 恢复被重定向的 stderr 与日志通道；重复调用安全。
func (g *TuiOutputGuard) Restore() {
	g.once.Do(func() {
		if g.restore != nil {
			g.restore()
		}
	})
}

// recordTuiOutput 把渲染期间来自依赖的 stderr 文本写进会话日志。
func recordTuiOutput(text string, isError bool) {
	trimmed := strings.TrimRightFunc(text, unicode.IsSpace)
	if trimmed == "" {
		return
	}
	if isError {
		util.SessionLog.Warn(trimmed)
	} else {
		util.SessionLog.Info(trimmed)
	}
}

// GuardTuiOutput 开始守卫 TUI 输出：重定向进程级 stderr 到日志，
// 同时返回一个直通原始 stderr 的写入器给渲染器（Ink/Bubble Tea 需要保留原始 stderr，
// 否则依赖写入会移动停住的光标或让终端缓冲里上一帧失效）。
func GuardTuiOutput() *TuiOutputGuard {
	originalStderr := os.Stderr
	reader, writer, err := os.Pipe()
	if err != nil {
		// 拿不到管道时不做重定向，只把原始 stderr 交给渲染器。
		return &TuiOutputGuard{Stderr: originalStderr}
	}

	done := make(chan struct{})
	os.Stderr = writer
	go func() {
		defer close(done)
		buffered := bufio.NewReader(reader)
		for {
			line, readErr := buffered.ReadString('\n')
			if line != "" {
				recordTuiOutput(line, true)
			}
			if readErr != nil {
				return
			}
		}
	}()

	var once sync.Once
	return &TuiOutputGuard{
		Stderr: originalStderr,
		restore: func() {
			once.Do(func() {
				os.Stderr = originalStderr
				_ = writer.Close()
				<-done
				_ = reader.Close()
			})
		},
	}
}
