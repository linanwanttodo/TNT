// 交互弹窗（权限确认 / 问答 / 命令输入）在 TUI 模型里的类型与工厂注入点。
// 对应 TS ChatScreenContent 里按优先级替换输入区的三个组件。
// Go 侧 components 包依赖 ui 包，ui 不能反向 import components，因此工厂由 wire 注入。
//
// 来源：extensions/cli/src/ui/components/ChatScreenContent.tsx
package ui

import (
	"github.com/linanwanttodo/TNT/internal/core"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// KeyState 是弹窗组件读取的按键快照（与 lo18Key 同形）。
type KeyState = lo18Key

// ChatModal 是覆盖输入区的交互弹窗，激活期间吃掉全部按键。
type ChatModal interface {
	Render() string
	HandleKey(input string, key KeyState)
}

// MouseModal 是支持鼠标点击的弹窗（问答提示的问题标签/选项/自定义行/提交行）。
type MouseModal interface {
	HandleMouse(row, col int, kind string) bool
}

// PermissionRequestView 是等待审批的工具权限请求（对应 useChat 的 ActivePermissionRequest）。
type PermissionRequestView struct {
	ToolName             string
	ToolArgs             any
	RequestID            string
	ToolCallPreview      []core.PermissionPreview
	HasDynamicEvaluation bool
}

// QuizRequestView 是等待回答的问答请求（对应 QuestionRequestedEvent）。
type QuizRequestView struct {
	RequestID string
	Questions []coreservices.QuizQuestion
}

// 弹窗工厂由 components 包实现并在 wire 启动时注入。
var (
	NewPermissionModal   func(req *PermissionRequestView, respond func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)) ChatModal
	NewQuizModal         func(req *QuizRequestView, onAnswer func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer), onCancel func(requestID string)) ChatModal
	NewCommandInputModal func(req coreservices.CommandInputRequest, onAnswer func(requestID, value string), onCancel func(requestID string)) ChatModal
)
