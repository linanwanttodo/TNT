// 文件用途：把命令的交互提示（密码/确认/输入）交给宿主输入端口；
// 所有失败都被分类：取消停止命令，无人值守时报告不可用而不是挂起。
//
// 来源：core/tools/commandInput.ts
package tools

import (
	"context"
	"errors"

	"github.com/linanwanttodo/TNT/internal/core/engine"
)

// CommandInputOutcome 是一次交互输入询问的结果。
type CommandInputOutcome struct {
	Status string // "answered" | "cancelled" | "unavailable"
	Value  string
}

// CommandInputRequest 是发给宿主的输入请求。
type CommandInputRequest struct {
	Prompt  string
	Masked  bool
	Command string
}

// CommandInputPort 是宿主等待用户输入的端口。
type CommandInputPort interface {
	RequestInput(request CommandInputRequest, signal context.Context) (string, error)
}

// CommandInputErrorKind 区分不可用与取消。
type CommandInputErrorKind string

const (
	CommandInputUnavailable CommandInputErrorKind = "unavailable"
	CommandInputCancelled   CommandInputErrorKind = "cancelled"
)

// CommandInputError 是输入端口的分类错误。
type CommandInputError struct {
	Kind    CommandInputErrorKind
	Message string
}

func (e *CommandInputError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return string(e.Kind)
}

// commandInputPortHook 是没有引擎服务时的输入端口注入点。
// shortcut: core/services/CommandInputService.ts 未落盘前默认为空（报告不可用）。
var commandInputPortHook func() CommandInputPort

func commandInputPort(ctx context.Context) CommandInputPort {
	if services, ok := engine.TryEngineServices(ctx); ok && services != nil {
		if port, ok := services.CommandInput.(CommandInputPort); ok && port != nil {
			return port
		}
	}
	if commandInputPortHook != nil {
		if port := commandInputPortHook(); port != nil {
			return port
		}
	}
	return nil
}

// RequestCommandInput 向界面询问命令提示的答案。
func RequestCommandInput(prompt InteractivePrompt, command string, signal context.Context) CommandInputOutcome {
	port := commandInputPort(signal)
	if port == nil {
		return CommandInputOutcome{Status: "unavailable"}
	}
	value, err := port.RequestInput(CommandInputRequest{
		Prompt:  prompt.Prompt,
		Masked:  prompt.Masked,
		Command: command,
	}, signal)
	if err != nil {
		var classified *CommandInputError
		if errors.As(err, &classified) && classified.Kind == CommandInputUnavailable {
			return CommandInputOutcome{Status: "unavailable"}
		}
		return CommandInputOutcome{Status: "cancelled"}
	}
	return CommandInputOutcome{Status: "answered", Value: value}
}

func init() {
	// shellSession 通过钩子调用本文件的交互询问（同包直接函数依赖在 TS 侧也是这样）。
	SetShellCommandInputHook(func(prompt InteractivePrompt, command string, signal context.Context) (shellInputOutcome, error) {
		outcome := RequestCommandInput(prompt, command, signal)
		return shellInputOutcome{Status: outcome.Status, Value: outcome.Value}, nil
	})
}
