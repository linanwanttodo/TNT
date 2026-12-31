// TUIChat 交互弹窗模型测试：优先级、按键路由、回答后清理与恢复输入区。
package ui

import (
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type fakeChatModal struct {
	rendered string
	lastKey  string
	onKey    func(input string, key KeyState)
}

func (m *fakeChatModal) Render() string { return m.rendered }

func (m *fakeChatModal) HandleKey(input string, key KeyState) {
	m.lastKey = input
	if m.onKey != nil {
		m.onKey(input, key)
	}
}

func stubModalFactories(t *testing.T, instances *[]*fakeChatModal) {
	t.Helper()
	oldPermission, oldQuiz, oldInput := NewPermissionModal, NewQuizModal, NewCommandInputModal
	t.Cleanup(func() {
		NewPermissionModal, NewQuizModal, NewCommandInputModal = oldPermission, oldQuiz, oldInput
	})
	record := func(label string) *fakeChatModal {
		modal := &fakeChatModal{rendered: label + " 弹窗"}
		*instances = append(*instances, modal)
		return modal
	}
	NewPermissionModal = func(req *PermissionRequestView, respond func(requestID string, approved bool, createPolicy, stopStream, forSession *bool)) ChatModal {
		modal := record("permission")
		modal.onKey = func(_ string, key KeyState) {
			if key.Return {
				respond(req.RequestID, true, nil, nil, nil)
			}
		}
		return modal
	}
	NewQuizModal = func(req *QuizRequestView, onAnswer func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer), _ func(requestID string)) ChatModal {
		modal := record("quiz")
		modal.onKey = func(_ string, key KeyState) {
			if key.Return {
				onAnswer(req.RequestID, "Q1", false, nil)
			}
		}
		return modal
	}
	NewCommandInputModal = func(req coreservices.CommandInputRequest, onAnswer func(requestID, value string), onCancel func(requestID string)) ChatModal {
		modal := record("command")
		modal.onKey = func(input string, key KeyState) {
			if key.Return {
				onAnswer(req.RequestID, "typed")
			}
			if key.Escape {
				onCancel(req.RequestID)
			}
		}
		return modal
	}
}

func TestSetActiveModalsPriorityAndKeyRouting(t *testing.T) {
	var instances []*fakeChatModal
	stubModalFactories(t, &instances)

	chat := NewTUIChat(TUIChatProps{Columns: 80, Rows: 24})
	permission := &PermissionRequestView{ToolName: "Bash", RequestID: "perm-1"}
	quiz := &QuizRequestView{RequestID: "quiz-1"}
	command := &coreservices.CommandInputRequest{RequestID: "cmd-1", Prompt: "Name:"}

	chat.SetActiveModals(permission, quiz, command)
	if len(instances) != 1 || !strings.Contains(instances[0].rendered, "quiz") {
		t.Fatalf("问答应优先构建弹窗，got %d", len(instances))
	}
	if !strings.Contains(chat.View(), "quiz 弹窗") {
		t.Fatalf("视图应显示问答弹窗:\n%s", chat.View())
	}
	if strings.Contains(chat.View(), "> "+i18n.T("composer.placeholder", nil)) {
		t.Fatalf("弹窗激活时不应渲染输入框:\n%s", chat.View())
	}

	// 按键交给弹窗，不写入输入框。
	chat.HandleKey("a", KeyState{Input: "a"})
	if chat.InputBuffer != "" {
		t.Fatalf("弹窗激活时输入框不应变化，got %q", chat.InputBuffer)
	}
	if instances[0].lastKey != "a" {
		t.Fatalf("弹窗未收到按键，got %q", instances[0].lastKey)
	}

	// 同一请求重复同步不应重建组件。
	chat.SetActiveModals(permission, quiz, command)
	if len(instances) != 1 {
		t.Fatalf("相同请求不应重建弹窗，got %d", len(instances))
	}

	// 新请求重建弹窗。
	nextQuiz := &QuizRequestView{RequestID: "quiz-2"}
	chat.SetActiveModals(permission, nextQuiz, command)
	if len(instances) != 2 {
		t.Fatalf("新请求应重建弹窗，got %d", len(instances))
	}
}

func TestModalCallbacksAndCleanup(t *testing.T) {
	var instances []*fakeChatModal
	stubModalFactories(t, &instances)

	chat := NewTUIChat(TUIChatProps{Columns: 80, Rows: 24})
	var answeredQuiz, answeredInput, cancelledInput, answeredPermission string
	chat.OnPermissionResponse = func(requestID string, approved bool, createPolicy, stopStream, forSession *bool) {
		answeredPermission = requestID
	}
	chat.OnQuizAnswer = func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer) {
		answeredQuiz = requestID + ":" + answer
	}
	chat.OnCommandInputAnswer = func(requestID, value string) {
		answeredInput = requestID + ":" + value
	}
	chat.OnCommandInputCancel = func(requestID string) {
		cancelledInput = requestID
	}

	chat.SetActiveModals(nil, &QuizRequestView{RequestID: "quiz-1"}, nil)
	chat.HandleKey("", KeyState{Return: true})
	if answeredQuiz != "quiz-1:Q1" {
		t.Fatalf("OnQuizAnswer = %q", answeredQuiz)
	}
	if chat.modal != nil || chat.ActiveQuiz != nil {
		t.Fatalf("回答后应清理弹窗与请求")
	}
	if !strings.Contains(chat.View(), i18n.T("composer.placeholder", nil)) || !strings.Contains(chat.View(), ">") {
		t.Fatalf("弹窗关闭后应恢复输入框:\n%s", chat.View())
	}

	chat.SetActiveModals(nil, nil, &coreservices.CommandInputRequest{RequestID: "cmd-1"})
	chat.HandleKey("", KeyState{Return: true})
	if answeredInput != "cmd-1:typed" {
		t.Fatalf("OnCommandInputAnswer = %q", answeredInput)
	}

	chat.SetActiveModals(nil, nil, &coreservices.CommandInputRequest{RequestID: "cmd-2"})
	chat.HandleKey("", KeyState{Escape: true})
	if cancelledInput != "cmd-2" {
		t.Fatalf("OnCommandInputCancel = %q", cancelledInput)
	}

	chat.SetActiveModals(&PermissionRequestView{RequestID: "perm-1"}, nil, nil)
	chat.HandleKey("", KeyState{Return: true})
	if answeredPermission != "perm-1" {
		t.Fatalf("OnPermissionResponse = %q", answeredPermission)
	}
}

func TestModalNilFactoryFallsBackToComposer(t *testing.T) {
	oldPermission, oldQuiz, oldInput := NewPermissionModal, NewQuizModal, NewCommandInputModal
	t.Cleanup(func() {
		NewPermissionModal, NewQuizModal, NewCommandInputModal = oldPermission, oldQuiz, oldInput
	})
	NewPermissionModal, NewQuizModal, NewCommandInputModal = nil, nil, nil

	chat := NewTUIChat(TUIChatProps{Columns: 80, Rows: 24})
	chat.SetActiveModals(&PermissionRequestView{RequestID: "perm-1"}, nil, nil)
	if chat.modal != nil {
		t.Fatalf("未注入工厂时不应有弹窗")
	}
	if !strings.Contains(chat.View(), i18n.T("composer.placeholder", nil)) || !strings.Contains(chat.View(), ">") {
		t.Fatalf("未注入工厂时应保留输入框:\n%s", chat.View())
	}
}
