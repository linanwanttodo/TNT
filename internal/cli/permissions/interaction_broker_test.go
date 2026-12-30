// 交互 broker：审批与问答都转发给各自的所有者；无人可问时不发明同意。
// 来源：extensions/cli/src/permissions/interactionBroker.test.ts
package permissions

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/services"
)

func TestInteractionBrokerForwardsApprovalsAndQuestions(t *testing.T) {
	originalApprove, originalReject, originalQuestion := brokerApproveRequest, brokerRejectRequest, brokerAnswerQuestion
	defer func() {
		brokerApproveRequest, brokerRejectRequest, brokerAnswerQuestion = originalApprove, originalReject, originalQuestion
	}()

	var (
		approveID  string
		remember   bool
		rejectID   string
		questionID string
		answerText string
		custom     bool
	)
	brokerApproveRequest = func(requestID string, remembered bool) bool {
		approveID, remember = requestID, remembered
		return true
	}
	brokerRejectRequest = func(requestID string) bool {
		rejectID = requestID
		return true
	}
	brokerAnswerQuestion = func(requestID, answer string, isCustomAnswer bool, _ []services.QuizItemAnswer) bool {
		questionID, answerText, custom = requestID, answer, isCustomAnswer
		return true
	}

	if !DefaultInteractionBroker.Approve("req-1", true) {
		t.Fatal("approve should return true")
	}
	if approveID != "req-1" || !remember {
		t.Errorf("approve forwarded (%q, %v), want (req-1, true)", approveID, remember)
	}

	if !DefaultInteractionBroker.Reject("req-2") {
		t.Fatal("reject should return true")
	}
	if rejectID != "req-2" {
		t.Errorf("reject forwarded %q, want req-2", rejectID)
	}

	if !DefaultInteractionBroker.AnswerQuestion("q-1", "yes", true, nil) {
		t.Fatal("answerQuestion should return true")
	}
	if questionID != "q-1" || answerText != "yes" || !custom {
		t.Errorf("answerQuestion forwarded (%q, %q, %v), want (q-1, yes, true)", questionID, answerText, custom)
	}
}

func TestNonInteractiveBrokerNeverInventsConsent(t *testing.T) {
	broker := CreateNonInteractiveBroker()
	if broker.Approve("req", false) {
		t.Error("approve must be false")
	}
	if broker.Reject("req") {
		t.Error("reject must be false")
	}
	if broker.Answer("req", "once") {
		t.Error("answer must be false")
	}
	if broker.AnswerQuestion("q", "answer", false, nil) {
		t.Error("answerQuestion must be false")
	}
}
