// Package terminal 定义终端命令执行器的全局注册点，供工具层按会话替换实现。
// 来源：core/terminal/runner.ts
package terminal

import (
	"context"
	"sync"
)

// TerminalRunOptions 是一次终端命令执行的参数。
type TerminalRunOptions struct {
	Shell     string
	Args      []string
	Cwd       string
	TimeoutMs int64
	// SessionId 标识命令所属会话；宿主可以给每个会话分配独立终端。
	SessionId string
}

// TerminalRunResult 是终端命令执行结果。
type TerminalRunResult struct {
	Output   string
	ExitCode *int
	Signal   *string
	TimedOut bool
	// BackgroundJobId 在客户端终端没有被杀而是继续运行时设置。
	BackgroundJobId string
}

// TerminalRunner 是终端执行器接口。TS 的 AbortSignal 参数在 Go 中改为 context.Context。
type TerminalRunner interface {
	Run(ctx context.Context, options TerminalRunOptions) (TerminalRunResult, error)
}

// TerminalRunnerDisposer 是可选能力：释放客户端终端里活过命令的作业。
// 对应 TS 的可选方法 dispose?()。
type TerminalRunnerDisposer interface {
	Dispose(ctx context.Context) error
}

var (
	mu     sync.RWMutex
	active TerminalRunner
)

// SetTerminalRunner 替换全局终端执行器；传 nil 表示清空。
func SetTerminalRunner(runner TerminalRunner) {
	mu.Lock()
	active = runner
	mu.Unlock()
}

// GetTerminalRunner 返回当前全局终端执行器，没有时返回 nil。
func GetTerminalRunner() TerminalRunner {
	mu.RLock()
	defer mu.RUnlock()
	return active
}
