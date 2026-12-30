// Composer 回调的稳定包装：每个流式增量都会重绘终端根，每渲染一次就新建的
// 闭包会把输入行拽回同一条路径，按键就会排在帧工作之后。Go 版没有 hook 身份
// 问题，这里仍是薄包装，调用时读取当前 handlers。
//
// 来源：extensions/cli/src/ui/hooks/useComposerCallbacks.ts
package hooks

import coreservices "github.com/linanwanttodo/TNT/internal/core/services"

// ComposerHandlers 是包装器每次调用时读取的处理函数集合。
type ComposerHandlers struct {
	HandleUserMessage            func(message string, imageMap map[string][]byte)
	HandleInterrupt              func()
	HandleFileAttached           func(filePath, content string)
	HandleEditMessage            func(messageIndex int, newContent string)
	HandleTreeEntry              func(entryID string, mode string)
	HandleToolPermissionResponse func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)
	HandleQuizAnswer             func(requestID string, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer)
	HandleCommandInputAnswer     func(requestID, value string)
	HandleCommandInputCancel     func(requestID string)
	HandleReload                 func()
	NavigateTo                   func(screen string)
	JumpToBottom                 func()
}

// ComposerCallbacks 是交给 Composer 的稳定回调集合。
type ComposerCallbacks struct {
	Submit             func(message string, imageMap map[string][]byte)
	Interrupt          func()
	FileAttached       func(filePath, content string)
	EditMessage        func(messageIndex int, newContent string)
	TreeEntry          func(entryID string, mode string)
	ToolPermission     func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)
	QuizAnswer         func(requestID string, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer)
	CommandInputAnswer func(requestID, value string)
	CommandInputCancel func(requestID string)
	Reload             func()
	OpenEditSelector   func()
	OpenAddModel       func()
	OpenPalette        func()
	OpenJobs           func()
}

// UseComposerCallbacks 创建 Composer 回调包装器。
func UseComposerCallbacks(handlers ComposerHandlers) ComposerCallbacks {
	return ComposerCallbacks{
		Submit: func(message string, imageMap map[string][]byte) {
			// 发送总是回到实时尾部：用户说话时恢复跟随。
			if handlers.JumpToBottom != nil {
				handlers.JumpToBottom()
			}
			if handlers.HandleUserMessage != nil {
				go handlers.HandleUserMessage(message, imageMap)
			}
		},
		Interrupt: func() {
			if handlers.HandleInterrupt != nil {
				handlers.HandleInterrupt()
			}
		},
		FileAttached: func(filePath, content string) {
			if handlers.HandleFileAttached != nil {
				handlers.HandleFileAttached(filePath, content)
			}
		},
		EditMessage: func(messageIndex int, newContent string) {
			if handlers.HandleEditMessage != nil {
				go handlers.HandleEditMessage(messageIndex, newContent)
			}
		},
		TreeEntry: func(entryID, mode string) {
			if handlers.HandleTreeEntry != nil {
				go handlers.HandleTreeEntry(entryID, mode)
			}
		},
		ToolPermission: func(requestID string, approved bool, createPolicy, stopStream, forSession *bool) {
			if handlers.HandleToolPermissionResponse != nil {
				handlers.HandleToolPermissionResponse(requestID, approved, createPolicy, stopStream, forSession)
			}
		},
		QuizAnswer: func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer) {
			if handlers.HandleQuizAnswer != nil {
				handlers.HandleQuizAnswer(requestID, answer, isCustomAnswer, answers)
			}
		},
		CommandInputAnswer: func(requestID, value string) {
			if handlers.HandleCommandInputAnswer != nil {
				handlers.HandleCommandInputAnswer(requestID, value)
			}
		},
		CommandInputCancel: func(requestID string) {
			if handlers.HandleCommandInputCancel != nil {
				handlers.HandleCommandInputCancel(requestID)
			}
		},
		Reload: func() {
			if handlers.HandleReload != nil {
				handlers.HandleReload()
			}
		},
		OpenEditSelector: func() {
			if handlers.NavigateTo != nil {
				handlers.NavigateTo("edit")
			}
		},
		OpenAddModel: func() {
			if handlers.NavigateTo != nil {
				handlers.NavigateTo("addModel")
			}
		},
		OpenPalette: func() {
			if handlers.NavigateTo != nil {
				handlers.NavigateTo("palette")
			}
		},
		OpenJobs: func() {
			if handlers.NavigateTo != nil {
				handlers.NavigateTo("jobs")
			}
		},
	}
}
