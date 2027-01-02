package engine

import (
	"context"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	coreengine "github.com/linanwanttodo/TNT/internal/core/engine"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestQuizPortAnswersAskQuestionThroughQuizService(t *testing.T) {
	services.Services.Quiz = coreservices.NewQuizService()
	port := buildDefaultEngineServices().Quiz
	if port == nil {
		t.Fatal("default engine services must attach the interactive quiz port")
	}
	done := make(chan error, 1)
	var answer coreengine.QuizAnswer
	go func() {
		result, err := port.AskQuestions(context.Background(), []coreengine.QuizQuestion{{
			ID:       "q1",
			Question: "Pick one",
			Options:  []string{"A", "B"},
			Header:   "Q1",
		}}, "call-1", context.Background())
		answer = result
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		state := services.Services.Quiz.GetState()
		if state.PendingQuestion != nil {
			if got := state.PendingQuestion.Questions[0].Question; got != "Pick one" {
				t.Fatalf("question = %q", got)
			}
			services.Services.Quiz.AnswerQuestion(state.PendingQuestion.RequestID, "A", false, []coreservices.QuizItemAnswer{{
				Question: "Pick one", Answer: "A", Selected: []string{"A"},
			}})
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("quiz prompt never surfaced to the service")
		}
		time.Sleep(5 * time.Millisecond)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("AskQuestions: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("AskQuestions did not return after the answer")
	}
	if answer["answer"] != "A" {
		t.Fatalf("answer = %#v", answer)
	}
}
