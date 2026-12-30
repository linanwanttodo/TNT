// 文件用途：工具运行的取消信号工具：ToolAbortError、取消检查与信号合并。
//
// 来源：core/tools/abort.ts
package tools

import (
	"context"
	"errors"
)

// ToolAbortError 表示工具因运行被取消而中止。
// 对应 TS 的 ToolAbortError：消息按 reason 形态回退到 "Tool run aborted"。
type ToolAbortError struct {
	Message string
}

// NewToolAbortError 根据 reason 构造取消错误：error 取 message，非空字符串直接使用，否则回退默认文案。
func NewToolAbortError(reason any) *ToolAbortError {
	message := "Tool run aborted"
	switch value := reason.(type) {
	case error:
		if value != nil {
			message = value.Error()
		}
	case string:
		if value != "" {
			message = value
		}
	case *ToolAbortError:
		if value != nil {
			message = value.Message
		}
	}
	return &ToolAbortError{Message: message}
}

// Error 实现 error 接口。
func (e *ToolAbortError) Error() string { return e.Message }

// Name 返回错误名，与 TS 的 error.name 一致。
func (e *ToolAbortError) Name() string { return "ToolAbortError" }

// IsToolAbortError 判断错误链中是否包含工具取消错误。
func IsToolAbortError(err error) bool {
	var target *ToolAbortError
	return errors.As(err, &target)
}

// ThrowIfAborted 在 context 已取消时返回 ToolAbortError。
func ThrowIfAborted(ctx context.Context) error {
	if ctx != nil && ctx.Err() != nil {
		return NewToolAbortError(context.Cause(ctx))
	}
	return nil
}

// CombineAbortSignals 合并运行取消信号与工具本地超时信号；任一取消即取消。
// 对应 TS 的 AbortSignal.any([run, local])。
func CombineAbortSignals(run, local context.Context) context.Context {
	if run == nil {
		return local
	}
	if local == nil {
		return run
	}
	combined, cancel := context.WithCancelCause(context.Background())
	stopRun := context.AfterFunc(run, func() {
		cancel(context.Cause(run))
	})
	stopLocal := context.AfterFunc(local, func() {
		cancel(context.Cause(local))
	})
	// 两个源都结束后停止观察，避免 goroutine 泄漏。
	context.AfterFunc(combined, func() {
		stopRun()
		stopLocal()
	})
	return combined
}
