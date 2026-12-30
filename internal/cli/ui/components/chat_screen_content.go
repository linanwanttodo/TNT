// 聊天屏内容：按优先级在问答提示、命令输入提示、权限选择器与正常输入区之间切换。
//
// 来源：extensions/cli/src/ui/components/ChatScreenContent.tsx
package components

import (
	"strings"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// ActivePermissionRequest 是一次等待审批的工具权限请求（镜像 useChat.types）。
type ActivePermissionRequest struct {
	ToolName             string
	ToolArgs             any
	RequestID            string
	ToolCallPreview      []any
	HasDynamicEvaluation bool
}

// ActiveQuizQuestion 是一次等待回答的问题集（镜像 QuestionRequestedEvent）。
type ActiveQuizQuestion struct {
	RequestID string
	Question  coreservices.QuizQuestion
	Questions []coreservices.QuizQuestion
}

// ActiveCommandInput 是等待标准输入的命令请求。
type ActiveCommandInput = coreservices.CommandInputRequest

// SubagentView 标记当前打开的是委派转录。
type SubagentView struct {
	ParentSessionID string
	SubagentType    string
}

// ChatScreenContentProps 是聊天屏内容的属性。
type ChatScreenContentProps struct {
	ContextReadout               string
	ActivePermissionRequest      *ActivePermissionRequest
	ActiveQuizQuestion           *ActiveQuizQuestion
	ActiveCommandInput           *ActiveCommandInput
	HandleToolPermissionResponse func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)
	HandleQuizAnswer             func(requestID string, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer)
	HandleCommandInputAnswer     func(requestID string, value string)
	HandleCommandInputCancel     func(requestID string)
	HandleUserMessage            func(message string)
	IsWaitingForResponse         bool
	IsCompacting                 bool
	InputMode                    bool
	HandleInterrupt              func()
	Assistant                    any
	WasInterrupted               bool
	HandleFileAttached           func(filePath, content string)
	IsInputDisabled              bool
	IsRemoteMode                 bool
	OnShowEditSelector           func()
	OnOpenPalette                func()
	OnShowSubagents              func()
	OnShowStatusMessage          func(message string)
	SubagentView                 *SubagentView
	// 渲染钩子：对应 TS 里被订阅/渲染的兄弟组件；未注入时用最小默认输出。
	RenderUserInput          func() string
	RenderPermissionSelector func() string
	RenderSubagentBreadcrumb func(view SubagentView) string
}

// ChatScreenContent 是聊天屏内容模型。
type ChatScreenContent struct {
	Props               ChatScreenContentProps
	CommandInputPrompt  *CommandInputPrompt
	QuizPrompt          *QuizPrompt
	quizQuestionAnswers []coreservices.QuizItemAnswer
}

// NewChatScreenContent 按当前等待中的提示构建子模型。
func NewChatScreenContent(props ChatScreenContentProps) *ChatScreenContent {
	content := &ChatScreenContent{Props: props}
	if props.ActiveCommandInput != nil {
		request := *props.ActiveCommandInput
		content.CommandInputPrompt = NewCommandInputPrompt(CommandInputPromptProps{
			Request:  request,
			OnAnswer: props.HandleCommandInputAnswer,
			OnCancel: props.HandleCommandInputCancel,
		})
	}
	if props.ActiveQuizQuestion != nil {
		questions := make([]QuizPromptQuestion, 0, len(props.ActiveQuizQuestion.Questions))
		for _, question := range props.ActiveQuizQuestion.Questions {
			questions = append(questions, QuizPromptQuestion{
				Question:      question.Question,
				Options:       question.Options,
				DefaultAnswer: question.DefaultAnswer,
				MultiSelect:   question.MultiSelect,
				FreeText:      question.FreeText,
				Header:        question.Header,
			})
		}
		content.QuizPrompt = NewQuizPrompt(QuizPromptProps{
			Questions: questions,
			RequestID: props.ActiveQuizQuestion.RequestID,
			OnAnswer:  props.HandleQuizAnswer,
			OnCancel:  props.HandleCommandInputCancel,
		})
	}
	return content
}

// Render 渲染当前等待中的提示或正常输入区。
func (c *ChatScreenContent) Render() string {
	props := c.Props
	if props.ActiveQuizQuestion != nil && c.QuizPrompt != nil {
		return c.QuizPrompt.Render()
	}
	if props.ActiveCommandInput != nil && c.CommandInputPrompt != nil {
		return c.CommandInputPrompt.Render()
	}
	if props.ActivePermissionRequest != nil {
		if props.RenderPermissionSelector != nil {
			return props.RenderPermissionSelector()
		}
		return ""
	}
	out := ""
	if props.SubagentView != nil {
		if props.RenderSubagentBreadcrumb != nil {
			out = props.RenderSubagentBreadcrumb(*props.SubagentView)
		} else {
			out = strings.Join(RenderSubagentBreadcrumb(props.SubagentView.SubagentType, props.SubagentView.ParentSessionID), "\n")
		}
	}
	if props.RenderUserInput != nil {
		input := props.RenderUserInput()
		if out != "" && input != "" {
			return out + "\n" + input
		}
		if out != "" {
			return out
		}
		return input
	}
	return out
}

// HandleKey 把按键交给当前激活的提示；返回是否消费。
func (c *ChatScreenContent) HandleKey(input string, key Key) bool {
	props := c.Props
	if props.ActiveQuizQuestion != nil && c.QuizPrompt != nil {
		c.QuizPrompt.HandleKey(input, key)
		return true
	}
	if props.ActiveCommandInput != nil && c.CommandInputPrompt != nil {
		c.CommandInputPrompt.HandleKey(input, key)
		return true
	}
	return false
}
