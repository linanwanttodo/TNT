// 问答服务的单元测试（翻译自 core/services/QuizService.vitest.ts）。
package services

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

type quizCallResult struct {
	answer *QuizAnswer
	err    error
}

func waitQuiz(t *testing.T, ch <-chan quizCallResult) quizCallResult {
	t.Helper()
	select {
	case result := <-ch:
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for quiz answer")
		return quizCallResult{}
	}
}

func TestQuizKeepsLegacySingleQuestionStringContract(t *testing.T) {
	service := NewQuizService()
	asked := make(chan quizCallResult, 1)
	go func() {
		answer, err := service.AskQuestion(QuizQuestion{Question: "Proceed?", Options: []string{"yes", "no"}}, nil)
		asked <- quizCallResult{answer: &QuizAnswer{Answer: answer}, err: err}
	}()
	var pending *PendingQuestion
	for i := 0; i < 1000; i++ {
		pending = service.GetState().PendingQuestion
		if pending != nil {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if pending == nil {
		t.Fatal("expected pending question")
	}
	if len(pending.Questions) != 1 || pending.Questions[0].Question != "Proceed?" || !reflect.DeepEqual(pending.Questions[0].Options, []string{"yes", "no"}) {
		t.Fatalf("unexpected pending questions: %+v", pending.Questions)
	}
	if !service.AnswerQuestion(pending.RequestID, "yes", false, nil) {
		t.Fatal("expected answerQuestion true")
	}
	result := waitQuiz(t, asked)
	if result.err != nil || result.answer.Answer != "yes" {
		t.Fatalf("expected yes, got %+v", result)
	}
}

func TestQuizAsksSetAndResolvesOneAnswerPerQuestion(t *testing.T) {
	service := NewQuizService()
	requested := make(chan QuestionRequestedEvent, 4)
	answered := make(chan QuestionAnsweredEvent, 4)
	service.On("questionRequested", func(args ...any) { requested <- args[0].(QuestionRequestedEvent) })
	service.On("questionAnswered", func(args ...any) { answered <- args[0].(QuestionAnsweredEvent) })

	asked := make(chan quizCallResult, 1)
	go func() {
		result, err := service.AskQuestions([]QuizQuestion{
			{Question: "Which model?", Options: []string{"a", "b"}, Header: "Model"},
			{Question: "Which extras?", Options: []string{"x", "y"}, MultiSelect: true, Header: "Extras"},
		}, nil)
		asked <- quizCallResult{answer: result, err: err}
	}()
	event := <-requested
	if event.Question.Question != event.Questions[0].Question || len(event.Questions) != 2 {
		t.Fatalf("unexpected requested event: %+v", event)
	}
	requestID := service.GetState().PendingQuestion.RequestID
	if event.RequestID != requestID {
		t.Fatalf("event id %s != state id %s", event.RequestID, requestID)
	}

	answers := []QuizItemAnswer{
		{Question: "Which model?", Answer: "b", IsCustomAnswer: false},
		{Question: "Which extras?", Answer: "x, y", IsCustomAnswer: false, Selected: []string{"x", "y"}},
	}
	if !service.AnswerQuestion(requestID, "ignored", false, answers) {
		t.Fatal("expected answerQuestion true")
	}
	result := waitQuiz(t, asked)
	if result.err != nil {
		t.Fatal(result.err)
	}
	if !reflect.DeepEqual(result.answer.Answers, answers) {
		t.Fatalf("answers mismatch: %+v", result.answer.Answers)
	}
	expected := "Q: Which model?\nA: b\n\nQ: Which extras?\nA: x, y"
	if result.answer.Answer != expected {
		t.Fatalf("expected %q, got %q", expected, result.answer.Answer)
	}
	if result.answer.IsCustomAnswer {
		t.Fatal("expected non-custom answer")
	}
	answeredEvent := <-answered
	if answeredEvent.RequestID != requestID || answeredEvent.Answer != result.answer.Answer {
		t.Fatalf("unexpected answered event: %+v", answeredEvent)
	}
	if service.AnswerQuestion(requestID, "late", false, nil) {
		t.Fatal("late answer must not resolve")
	}
}

func TestQuizMarksSetCustomWhenAnyQuestionIs(t *testing.T) {
	service := NewQuizService()
	asked := make(chan quizCallResult, 1)
	go func() {
		result, err := service.AskQuestions([]QuizQuestion{
			{Question: "First", Options: []string{"a"}},
			{Question: "Second", Options: []string{"b"}},
		}, nil)
		asked <- quizCallResult{answer: result, err: err}
	}()
	var requestID string
	for i := 0; i < 1000; i++ {
		if pending := service.GetState().PendingQuestion; pending != nil {
			requestID = pending.RequestID
			break
		}
		time.Sleep(time.Millisecond)
	}
	service.AnswerQuestion(requestID, "ignored", false, []QuizItemAnswer{
		{Question: "First", Answer: "a", IsCustomAnswer: false},
		{Question: "Second", Answer: "typed", IsCustomAnswer: true},
	})
	result := waitQuiz(t, asked)
	if !result.answer.IsCustomAnswer {
		t.Fatal("expected custom answer set")
	}
	if result.answer.Answer != "Q: First\nA: a\n\nQ: Second\nA: typed" {
		t.Fatalf("unexpected answer: %q", result.answer.Answer)
	}
}

func TestQuizRefusesEmptySet(t *testing.T) {
	_, err := NewQuizService().AskQuestions(nil, nil)
	if err == nil || !strings.Contains(err.Error(), "askQuestions needs at least one question") {
		t.Fatalf("expected empty-set error, got %v", err)
	}
}

func TestQuizRejectsAndClearsPendingQuestionOnAbort(t *testing.T) {
	service := NewQuizService()
	cancelled := make(chan QuestionCancelledEvent, 4)
	service.On("questionCancelled", func(args ...any) { cancelled <- args[0].(QuestionCancelledEvent) })
	ctx, cancel := context.WithCancel(context.Background())
	asked := make(chan quizCallResult, 1)
	go func() {
		result, err := service.AskQuestions([]QuizQuestion{{Question: "Proceed?", Options: []string{"yes", "no"}}}, ctx)
		asked <- quizCallResult{answer: result, err: err}
	}()
	var requestID string
	for i := 0; i < 1000; i++ {
		if pending := service.GetState().PendingQuestion; pending != nil {
			requestID = pending.RequestID
			break
		}
		time.Sleep(time.Millisecond)
	}
	if requestID == "" {
		t.Fatal("expected pending question")
	}
	cancel()
	result := waitQuiz(t, asked)
	if result.err == nil {
		t.Fatal("expected abort error")
	}
	if service.GetState().PendingQuestion != nil {
		t.Fatal("expected pending question cleared")
	}
	event := <-cancelled
	if event.RequestID != requestID {
		t.Fatalf("cancelled event id mismatch: %s", event.RequestID)
	}
	if service.AnswerQuestion(requestID, "yes", false, nil) {
		t.Fatal("late answer for cancelled question must resolve nothing")
	}
}

func TestQuizPostsNoQuestionForAlreadyAbortedCaller(t *testing.T) {
	service := NewQuizService()
	requested := make(chan QuestionRequestedEvent, 4)
	service.On("questionRequested", func(args ...any) { requested <- args[0].(QuestionRequestedEvent) })
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := service.AskQuestions([]QuizQuestion{{Question: "Proceed?"}}, ctx)
	if err == nil {
		t.Fatal("expected abort error")
	}
	if len(requested) != 0 {
		t.Fatal("no question may be posted for an already-aborted caller")
	}
	if service.GetState().PendingQuestion != nil {
		t.Fatal("expected no pending question")
	}
}
