// 交互式表面回答引擎两类请求（工具审批与问答）的统一入口：
// TUI 与非交互表面只更换 broker，响应通路相同。
// 来源：extensions/cli/src/permissions/interactionBroker.ts
package permissions

import (
	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/services"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// InteractionBroker 是表面回答引擎请求的接口。
type InteractionBroker interface {
	Approve(requestID string, remember bool) bool
	Reject(requestID string) bool
	// Answer 用统一决策词表回答（once/session/always/deny/denyStop）。
	Answer(requestID string, decision coreperm.PermissionDecision) bool
	AnswerQuestion(requestID string, answer string, isCustomAnswer bool, answers []services.QuizItemAnswer) bool
}

// 可替换的转发钩子：单测注入假实现，生产转发到进程级权限管理器与问答服务。
var (
	brokerApproveRequest = func(requestID string, remember bool) bool {
		return coreperm.ToolPermissionManagerInstance.ApproveRequest(requestID, remember)
	}
	brokerRejectRequest = func(requestID string) bool {
		return coreperm.ToolPermissionManagerInstance.RejectRequest(requestID, false)
	}
	brokerAnswerRequest = func(requestID string, decision coreperm.PermissionDecision) bool {
		return coreperm.ToolPermissionManagerInstance.AnswerRequest(requestID, decision)
	}
	brokerAnswerQuestion = func(requestID, answer string, isCustomAnswer bool, answers []services.QuizItemAnswer) bool {
		return coreservices.QuizServiceInstance.AnswerQuestion(requestID, answer, isCustomAnswer, answers)
	}
)

type defaultInteractionBroker struct{}

func (defaultInteractionBroker) Approve(requestID string, remember bool) bool {
	return brokerApproveRequest(requestID, remember)
}

func (defaultInteractionBroker) Reject(requestID string) bool {
	return brokerRejectRequest(requestID)
}

func (defaultInteractionBroker) Answer(requestID string, decision coreperm.PermissionDecision) bool {
	return brokerAnswerRequest(requestID, decision)
}

func (defaultInteractionBroker) AnswerQuestion(requestID string, answer string, isCustomAnswer bool, answers []services.QuizItemAnswer) bool {
	return brokerAnswerQuestion(requestID, answer, isCustomAnswer, answers)
}

// DefaultInteractionBroker 是进程级默认 broker。
var DefaultInteractionBroker InteractionBroker = defaultInteractionBroker{}

type nonInteractiveBroker struct{}

// Approve 在无人可问时拒绝，而不是发明同意。
func (nonInteractiveBroker) Approve(string, bool) bool { return false }

func (nonInteractiveBroker) Reject(string) bool { return false }

func (nonInteractiveBroker) Answer(string, coreperm.PermissionDecision) bool { return false }

func (nonInteractiveBroker) AnswerQuestion(string, string, bool, []services.QuizItemAnswer) bool {
	return false
}

// CreateNonInteractiveBroker 返回 print/daemon 表面使用的 broker：一律拒绝。
func CreateNonInteractiveBroker() InteractionBroker {
	return nonInteractiveBroker{}
}
