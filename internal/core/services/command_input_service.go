// 命令输入服务：命令等待标准输入时，把提示送到界面，并把答案直接交还命令的
// stdin；答案不保存在请求、事件或对话历史里。无界面时立即拒绝。
//
// 来源：core/services/CommandInputService.ts
package services

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// CommandInputRequest 是等待标准输入的命令请求。
type CommandInputRequest struct {
	RequestID string `json:"requestId"`
	Prompt    string `json:"prompt"`
	Masked    bool   `json:"masked"`
	Command   string `json:"command,omitempty"`
}

// CommandInputRequestedEvent 与请求同形。
type CommandInputRequestedEvent = CommandInputRequest

// CommandInputSettledEvent 是输入完成/取消事件。
type CommandInputSettledEvent struct {
	RequestID string `json:"requestId"`
}

// CommandInputServiceState 是待输入状态。
type CommandInputServiceState struct {
	PendingInput *CommandInputRequest `json:"pendingInput"`
}

// CommandInputPort 是宿主可替换的输入端口。
type CommandInputPort interface {
	RequestInput(request CommandInputRequestInput, ctx context.Context) (string, error)
}

// CommandInputRequestInput 是请求输入时的入参（无 requestId）。
type CommandInputRequestInput struct {
	Prompt  string
	Masked  bool
	Command string
}

// CommandInputUnavailableError 表示没有可回答提示的界面。
type CommandInputUnavailableError struct{}

func (e *CommandInputUnavailableError) Error() string {
	return "No interactive surface is available to answer a command prompt."
}

func (e *CommandInputUnavailableError) Name() string { return "CommandInputUnavailableError" }

// CommandInputCancelledError 表示用户取消或回合被停止。
type CommandInputCancelledError struct{ Reason string }

func (e *CommandInputCancelledError) Error() string {
	if e.Reason != "" {
		return e.Reason
	}
	return "The command prompt was cancelled."
}

func (e *CommandInputCancelledError) Name() string { return "CommandInputCancelledError" }

type pendingInput struct {
	request CommandInputRequest
	result  chan inputResult
}

type inputResult struct {
	value string
	err   error
}

// CommandInputService 管理待输入请求与队列。
type CommandInputService struct {
	BaseService[CommandInputServiceState]
	mu       sync.Mutex
	pending  map[string]*pendingInput
	queue    []string
	sequence int
}

// NewCommandInputService 创建命令输入服务。
func NewCommandInputService() *CommandInputService {
	service := &CommandInputService{pending: map[string]*pendingInput{}}
	service.InitBase("CommandInputService", CommandInputServiceState{PendingInput: nil})
	return service
}

// RequestInput 向已连接的界面请求一行输入。
func (s *CommandInputService) RequestInput(request CommandInputRequestInput, ctx context.Context) (string, error) {
	if ctx != nil && ctx.Err() != nil {
		return "", &CommandInputCancelledError{}
	}
	if s.ListenerCount("inputRequested") == 0 {
		return "", &CommandInputUnavailableError{}
	}

	s.mu.Lock()
	s.sequence++
	requestID := fmt.Sprintf("input-%d-%d", time.Now().UnixMilli(), s.sequence)
	pendingRequest := CommandInputRequest{
		RequestID: requestID,
		Prompt:    request.Prompt,
		Masked:    request.Masked,
	}
	if request.Command != "" {
		pendingRequest.Command = request.Command
	}
	entry := &pendingInput{request: pendingRequest, result: make(chan inputResult, 1)}
	s.pending[requestID] = entry
	state := s.CurrentState()
	if state.PendingInput == nil {
		s.raiseLocked(requestID)
	} else {
		s.queue = append(s.queue, requestID)
	}
	s.mu.Unlock()

	if ctx != nil && ctx.Done() != nil {
		go func() {
			<-ctx.Done()
			s.cancelInput(requestID, "")
		}()
	}
	result := <-entry.result
	return result.value, result.err
}

// AnswerInput 把用户答案交给等待的调用方；答案不出现在事件里。
func (s *CommandInputService) AnswerInput(requestID, value string) bool {
	s.mu.Lock()
	entry, ok := s.pending[requestID]
	state := s.CurrentState()
	if !ok || state.PendingInput == nil || state.PendingInput.RequestID != requestID {
		s.mu.Unlock()
		return false
	}
	delete(s.pending, requestID)
	if state.PendingInput != nil && state.PendingInput.RequestID == requestID {
		next := state
		next.PendingInput = nil
		s.SetCurrentState(next)
	}
	s.emitSettled("inputAnswered", requestID)
	entry.result <- inputResult{value: value}
	s.raiseNextLocked()
	s.mu.Unlock()
	return true
}

// CancelInput 以取消错误拒绝等待的调用方。
func (s *CommandInputService) CancelInput(requestID, reason string) bool {
	return s.cancelInput(requestID, reason)
}

func (s *CommandInputService) cancelInput(requestID, reason string) bool {
	s.mu.Lock()
	entry, ok := s.pending[requestID]
	if !ok {
		s.mu.Unlock()
		return false
	}
	delete(s.pending, requestID)
	state := s.CurrentState()
	wasCurrent := state.PendingInput != nil && state.PendingInput.RequestID == requestID
	if wasCurrent {
		next := state
		next.PendingInput = nil
		s.SetCurrentState(next)
	} else {
		filtered := make([]string, 0, len(s.queue))
		for _, queued := range s.queue {
			if queued != requestID {
				filtered = append(filtered, queued)
			}
		}
		s.queue = filtered
	}
	s.emitSettled("inputCancelled", requestID)
	entry.result <- inputResult{err: &CommandInputCancelledError{Reason: reason}}
	if wasCurrent {
		s.raiseNextLocked()
	}
	s.mu.Unlock()
	return true
}

// CancelAll 拒绝所有待处理提示（例如回合中断）。
func (s *CommandInputService) CancelAll(reason string) {
	s.mu.Lock()
	ids := make([]string, 0, len(s.pending))
	for id := range s.pending {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, id := range ids {
		s.cancelInput(id, reason)
	}
}

// GetState 返回当前状态。
func (s *CommandInputService) GetState() CommandInputServiceState {
	return s.CurrentState()
}

func (s *CommandInputService) raiseLocked(requestID string) {
	entry, ok := s.pending[requestID]
	if !ok {
		return
	}
	request := entry.request
	s.SetCurrentState(CommandInputServiceState{PendingInput: &request})
	s.Emit("inputRequested", CommandInputRequestedEvent(request))
}

func (s *CommandInputService) raiseNextLocked() {
	if s.CurrentState().PendingInput != nil {
		return
	}
	if len(s.queue) == 0 {
		return
	}
	next := s.queue[0]
	s.queue = s.queue[1:]
	s.raiseLocked(next)
}

func (s *CommandInputService) emitSettled(event, requestID string) {
	s.Emit(event, CommandInputSettledEvent{RequestID: requestID})
}

// CommandInputServiceInstance 是 CLI 单例。
var CommandInputServiceInstance = NewCommandInputService()
