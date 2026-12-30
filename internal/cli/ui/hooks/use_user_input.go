// composer 的控制键处理：Ctrl+C/D/P/L/B/O 与排队消息的 Ctrl+X/Ctrl+R。
//
// 来源：extensions/cli/src/ui/hooks/useUserInput.ts
package hooks

import (
	"os"
	"strings"

	"github.com/linanwanttodo/TNT/internal/cli/stream"
	"github.com/linanwanttodo/TNT/internal/cli/ui"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// ControlKeysOptions 是控制键处理的输入。
type ControlKeysOptions struct {
	Key        Key
	Exit       func()
	ClearInput func()
	// QueueActionsEnabled 为 false 时（补全弹窗占用 Ctrl+R 或 composer 被禁用）
	// 排队消息快捷键交给聚焦的控件。
	QueueActionsEnabled *bool
	// OnOpenPalette 打开命令面板；调用方没有面板时为 nil。
	OnOpenPalette func()
}

// EscapePresses 返回一次按键事件携带的 escape 次数。gemini 解析器对每个 ESC 字节
// 发一个事件，偶尔终端会把字节合并到一次读取，所以按序列计数。
func EscapePresses(key Key) int {
	if key.Name != "escape" {
		return 0
	}
	escapes := strings.Count(key.Sequence, "\x1b")
	if escapes < 1 {
		return 1
	}
	return escapes
}

// HandleControlKeys 处理控制键；命中返回 true。
func HandleControlKeys(options ControlKeysOptions) bool {
	key := options.Key
	queueEnabled := options.QueueActionsEnabled == nil || *options.QueueActionsEnabled

	// Ctrl+C 两阶段退出；Ctrl+D 立即退出。
	if key.Ctrl && key.Name == "c" {
		if options.ClearInput != nil {
			options.ClearInput()
		}
		// 交给主进程的 SIGINT 处理器决定 Ctrl+C 的语义。
		if process, err := os.FindProcess(os.Getpid()); err == nil {
			_ = process.Signal(os.Interrupt)
		}
		return true
	}

	if key.Ctrl && key.Name == "d" {
		if options.Exit != nil {
			options.Exit()
		}
		go coreutils.GracefulExit(0)
		return true
	}

	// Ctrl+P 打开命令列表：人们尝试命令面板时最常用的键。
	if key.Ctrl && key.Name == "p" && options.OnOpenPalette != nil {
		options.OnOpenPalette()
		return true
	}

	// Ctrl+L 刷新屏幕（清掉终端残留）。
	if key.Ctrl && key.Name == "l" {
		_, _ = os.Stdout.WriteString("\x1b[2J\x1b[H")
		return true
	}

	// Ctrl+B 把当前工具执行转到后台。
	if key.Ctrl && key.Name == "b" {
		coreutils.BackgroundSignal.SignalBackground()
		return true
	}

	// Ctrl+O 在首行与完整思考之间切换推理行；工具输出预览在同一键上折叠。
	if key.Ctrl && key.Name == "o" {
		ui.ToggleReasoningExpanded()
		ui.ToggleToolOutputExpanded()
		return true
	}

	// 排队消息操作作用于最新一条：读者刚加入、最可能想取回的那条。
	if queueEnabled && key.Ctrl && (key.Name == "x" || key.Name == "r") {
		queued := stream.MessageQueueInstance.GetAllMessages()
		if len(queued) > 0 {
			newest := queued[len(queued)-1]
			stream.MessageQueueInstance.RemoveMessage(newest.ID)
			if key.Name == "r" {
				ui.RequestComposerDraft(newest.Message)
			}
		}
		return true
	}

	return false
}
