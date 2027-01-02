// 把权限选择器、问答提示与命令输入提示适配成 TUI 的交互弹窗。
// ui 包不能反向依赖 components（会成环），由 wire 在启动时调用 RegisterChatModals 注入工厂。
//
// 来源：extensions/cli/src/ui/components/ChatScreenContent.tsx
package ui

import (
	"strings"

	"github.com/linanwanttodo/TNT/internal/core"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
)

// RegisterChatModals 把三个交互组件注册为 TUIChat 的弹窗工厂。
func RegisterChatModals() {
	NewPermissionModal = func(req *PermissionRequestView, respond func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)) ChatModal {
		selector := NewToolPermissionSelector(req.ToolName, permissionArgs(req.ToolArgs), req.RequestID, permissionPreviews(req.ToolCallPreview), req.HasDynamicEvaluation)
		return &permissionModal{selector: selector, respond: respond}
	}
	NewQuizModal = func(req *QuizRequestView, onAnswer func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer), onCancel func(requestID string)) ChatModal {
		questions := make([]QuizPromptQuestion, 0, len(req.Questions))
		for _, question := range req.Questions {
			questions = append(questions, QuizPromptQuestion{
				Question:      question.Question,
				Options:       question.Options,
				DefaultAnswer: question.DefaultAnswer,
				MultiSelect:   question.MultiSelect,
				FreeText:      question.FreeText,
				Header:        question.Header,
			})
		}
		prompt := NewQuizPrompt(QuizPromptProps{
			Questions: questions,
			RequestID: req.RequestID,
			OnAnswer:  onAnswer,
			OnCancel:  onCancel,
		})
		return &quizModal{prompt: prompt}
	}
	NewCommandInputModal = func(req coreservices.CommandInputRequest, onAnswer func(requestID, value string), onCancel func(requestID string)) ChatModal {
		prompt := NewCommandInputPrompt(CommandInputPromptProps{
			Request:  req,
			OnAnswer: onAnswer,
			OnCancel: onCancel,
		})
		return &commandInputModal{prompt: prompt}
	}
}

func permissionArgs(value any) map[string]any {
	if args, ok := value.(map[string]any); ok {
		return args
	}
	return map[string]any{}
}

func permissionPreviews(items []core.PermissionPreview) []coretools.ToolCallPreview {
	if len(items) == 0 {
		return nil
	}
	out := make([]coretools.ToolCallPreview, 0, len(items))
	for _, item := range items {
		preview := coretools.ToolCallPreview{Type: item.Type, Content: item.Content, Color: item.Color}
		if item.PaddingLeft != 0 {
			padding := item.PaddingLeft
			preview.PaddingLeft = &padding
		}
		out = append(out, preview)
	}
	return out
}

type permissionModal struct {
	selector *ToolPermissionSelector
	respond  func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)
}

func (m *permissionModal) Render() string {
	return strings.Join(m.selector.Render(), "\n")
}

func (m *permissionModal) HandleKey(input string, key KeyState) {
	response := m.selector.HandleKey(PermissionKey{
		Input:  input,
		Return: key.Return,
		Tab:    key.Tab,
		Shift:  key.ShiftTab,
		Escape: key.Escape,
		Ctrl:   key.Ctrl,
		Up:     key.UpArrow,
		Down:   key.DownArrow,
	})
	if response == nil || m.respond == nil {
		return
	}
	createPolicy, stopStream, forSession := response.CreatePolicy, response.StopStream, response.ForSession
	m.respond(response.RequestID, response.Approved, &createPolicy, &stopStream, &forSession)
}

type quizModal struct {
	prompt *QuizPrompt
}

func (m *quizModal) Render() string { return m.prompt.Render() }

func (m *quizModal) HandleKey(input string, key KeyState) {
	m.prompt.HandleKey(input, modalKey(key))
}

func (m *quizModal) HandleMouse(row, col int, kind string) bool {
	return m.prompt.HandleMouse(row, col, kind)
}

type commandInputModal struct {
	prompt *CommandInputPrompt
}

func (m *commandInputModal) Render() string { return m.prompt.Render() }

func (m *commandInputModal) HandleKey(input string, key KeyState) {
	m.prompt.HandleKey(input, modalKey(key))
}

func modalKey(key KeyState) Key {
	return Key{
		Escape:     key.Escape,
		Ctrl:       key.Ctrl,
		Meta:       key.Meta,
		Return:     key.Return,
		Backspace:  key.Backspace,
		Delete:     key.Delete,
		UpArrow:    key.UpArrow,
		DownArrow:  key.DownArrow,
		LeftArrow:  key.LeftArrow,
		RightArrow: key.RightArrow,
		Tab:        key.Tab,
		ShiftTab:   key.ShiftTab,
		Shift:      key.Shift,
	}
}
