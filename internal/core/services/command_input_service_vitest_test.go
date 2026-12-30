// 命令输入服务的单元测试（翻译自 core/services/CommandInputService.vitest.ts）。
package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func newTestCommandInputService(t *testing.T) *CommandInputService {
	t.Helper()
	service := NewCommandInputService()
	t.Cleanup(func() {
		service.CancelAll("")
		service.RemoveAllListeners()
	})
	return service
}

func waitForPendingInput(t *testing.T, service *CommandInputService) *CommandInputRequest {
	t.Helper()
	for i := 0; i < 2000; i++ {
		if state := service.GetState(); state.PendingInput != nil {
			return state.PendingInput
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out waiting for pending input")
	return nil
}

func waitResult(t *testing.T, ch <-chan struct {
	value string
	err   error
}) (string, error) {
	t.Helper()
	select {
	case result := <-ch:
		return result.value, result.err
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for command input result")
		return "", nil
	}
}

func TestCommandInputRefusesImmediatelyWhenNoSurfaceListens(t *testing.T) {
	service := newTestCommandInputService(t)
	_, err := service.RequestInput(CommandInputRequestInput{Prompt: "Password:", Masked: true}, nil)
	var unavailable *CommandInputUnavailableError
	if !errors.As(err, &unavailable) {
		t.Fatalf("expected CommandInputUnavailableError, got %v", err)
	}
}

func TestCommandInputRaisesRequestAndResolvesTypedAnswer(t *testing.T) {
	service := newTestCommandInputService(t)
	requests := make(chan CommandInputRequestedEvent, 4)
	answered := make(chan string, 4)
	service.On("inputRequested", func(args ...any) {
		requests <- args[0].(CommandInputRequestedEvent)
	})
	service.On("inputAnswered", func(args ...any) {
		answered <- args[0].(CommandInputSettledEvent).RequestID
	})

	type result struct {
		value string
		err   error
	}
	resultCh := make(chan result, 1)
	go func() {
		value, err := service.RequestInput(CommandInputRequestInput{
			Prompt:  "[sudo] password for lin:",
			Masked:  true,
			Command: "sudo apt upgrade",
		}, nil)
		resultCh <- result{value: value, err: err}
	}()
	request := <-requests
	if request.Prompt != "[sudo] password for lin:" || !request.Masked || request.Command != "sudo apt upgrade" {
		t.Fatalf("unexpected request: %+v", request)
	}
	if state := service.GetState(); state.PendingInput == nil || state.PendingInput.RequestID != request.RequestID {
		t.Fatalf("pending input mismatch: %+v", state.PendingInput)
	}

	if !service.AnswerInput(request.RequestID, "s3cret") {
		t.Fatal("expected answerInput to return true")
	}
	select {
	case got := <-resultCh:
		if got.err != nil || got.value != "s3cret" {
			t.Fatalf("expected s3cret, got %+v", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for answer")
	}
	if got := <-answered; got != request.RequestID {
		t.Fatalf("answered event id mismatch: %s", got)
	}
	if state := service.GetState(); state.PendingInput != nil {
		t.Fatalf("expected pending input cleared, got %+v", state.PendingInput)
	}
	if service.AnswerInput(request.RequestID, "again") {
		t.Fatal("second answer must not resolve a settled request")
	}
}

func TestCommandInputNeverExposesAnswerInEventsOrState(t *testing.T) {
	service := newTestCommandInputService(t)
	seen := []string{}
	record := func(args ...any) {
		encoded, _ := json.Marshal(args[0])
		seen = append(seen, string(encoded))
	}
	service.On("inputRequested", record)
	service.On("inputAnswered", record)
	service.On("inputCancelled", record)

	done := make(chan error, 1)
	go func() {
		_, err := service.RequestInput(CommandInputRequestInput{Prompt: "Password:", Masked: true}, nil)
		done <- err
	}()
	request := waitForPendingInput(t, service)
	service.AnswerInput(request.RequestID, "hunter2")
	<-done

	joined := strings.Join(seen, "\n")
	if strings.Contains(joined, "hunter2") {
		t.Fatalf("events exposed the answer: %s", joined)
	}
	stateJSON, _ := json.Marshal(service.GetState())
	if strings.Contains(string(stateJSON), "hunter2") {
		t.Fatalf("state exposed the answer: %s", stateJSON)
	}
}

func TestCommandInputCancelRejectsAndClearsState(t *testing.T) {
	service := newTestCommandInputService(t)
	cancelled := make(chan string, 4)
	service.On("inputRequested", func(args ...any) {})
	service.On("inputCancelled", func(args ...any) {
		cancelled <- args[0].(CommandInputSettledEvent).RequestID
	})
	resultCh := make(chan resultOfInput, 1)
	go func() {
		value, err := service.RequestInput(CommandInputRequestInput{Prompt: "Proceed?", Masked: false}, nil)
		resultCh <- resultOfInput{value: value, err: err}
	}()
	request := waitForPendingInput(t, service)
	if !service.CancelInput(request.RequestID, "") {
		t.Fatal("expected cancelInput true")
	}
	select {
	case got := <-resultCh:
		var cancelledErr *CommandInputCancelledError
		if !errors.As(got.err, &cancelledErr) {
			t.Fatalf("expected CommandInputCancelledError, got %v", got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for cancellation")
	}
	if got := <-cancelled; got != request.RequestID {
		t.Fatalf("cancelled event mismatch: %s", got)
	}
	if service.GetState().PendingInput != nil {
		t.Fatal("expected pending input cleared")
	}
	if service.CancelInput(request.RequestID, "") {
		t.Fatal("second cancel must return false")
	}
}

type resultOfInput struct {
	value string
	err   error
}

func TestCommandInputAbortedSignalRejectsPendingPrompt(t *testing.T) {
	service := newTestCommandInputService(t)
	service.On("inputRequested", func(args ...any) {})
	ctx, cancel := context.WithCancel(context.Background())
	resultCh := make(chan resultOfInput, 1)
	go func() {
		value, err := service.RequestInput(CommandInputRequestInput{Prompt: "Password:", Masked: true}, ctx)
		resultCh <- resultOfInput{value: value, err: err}
	}()
	// 确保请求已挂起再取消。
	for service.GetState().PendingInput == nil {
		time.Sleep(time.Millisecond)
	}
	cancel()
	select {
	case got := <-resultCh:
		var cancelledErr *CommandInputCancelledError
		if !errors.As(got.err, &cancelledErr) {
			t.Fatalf("expected CommandInputCancelledError, got %v", got.err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for abort rejection")
	}
}

func TestCommandInputShowsSecondPromptOnlyAfterFirstSettles(t *testing.T) {
	service := newTestCommandInputService(t)
	requested := make(chan string, 4)
	service.On("inputRequested", func(args ...any) {
		requested <- args[0].(CommandInputRequestedEvent).RequestID
	})
	firstCh := make(chan resultOfInput, 1)
	secondCh := make(chan resultOfInput, 1)
	go func() {
		value, err := service.RequestInput(CommandInputRequestInput{Prompt: "First:", Masked: false}, nil)
		firstCh <- resultOfInput{value: value, err: err}
	}()
	firstID := <-requested
	go func() {
		value, err := service.RequestInput(CommandInputRequestInput{Prompt: "Second:", Masked: false}, nil)
		secondCh <- resultOfInput{value: value, err: err}
	}()
	// 第二个请求入队后不会立即上报。
	time.Sleep(20 * time.Millisecond)
	if len(requested) != 0 {
		t.Fatal("second prompt must wait for the first to settle")
	}
	if state := service.GetState(); state.PendingInput == nil || state.PendingInput.Prompt != "First:" {
		t.Fatalf("expected First pending, got %+v", state.PendingInput)
	}
	service.AnswerInput(firstID, "one")
	if got := <-firstCh; got.value != "one" {
		t.Fatalf("expected one, got %+v", got)
	}
	secondID := <-requested
	if state := service.GetState(); state.PendingInput == nil || state.PendingInput.Prompt != "Second:" {
		t.Fatalf("expected Second pending, got %+v", state.PendingInput)
	}
	service.AnswerInput(secondID, "two")
	if got := <-secondCh; got.value != "two" {
		t.Fatalf("expected two, got %+v", got)
	}
	if service.GetState().PendingInput != nil {
		t.Fatal("expected no pending input after both settled")
	}
}

func TestCommandInputCancelAllRejectsEveryPendingPrompt(t *testing.T) {
	service := newTestCommandInputService(t)
	service.On("inputRequested", func(args ...any) {})
	firstCh := make(chan resultOfInput, 1)
	secondCh := make(chan resultOfInput, 1)
	go func() {
		value, err := service.RequestInput(CommandInputRequestInput{Prompt: "Proceed?", Masked: false}, nil)
		firstCh <- resultOfInput{value: value, err: err}
	}()
	for service.GetState().PendingInput == nil {
		time.Sleep(time.Millisecond)
	}
	go func() {
		value, err := service.RequestInput(CommandInputRequestInput{Prompt: "Name:", Masked: false}, nil)
		secondCh <- resultOfInput{value: value, err: err}
	}()
	time.Sleep(20 * time.Millisecond)
	service.CancelAll("")
	for _, ch := range []chan resultOfInput{firstCh, secondCh} {
		select {
		case got := <-ch:
			var cancelledErr *CommandInputCancelledError
			if !errors.As(got.err, &cancelledErr) {
				t.Fatalf("expected CommandInputCancelledError, got %v", got.err)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for cancelAll")
		}
	}
}
