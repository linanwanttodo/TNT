// AskQuestion 工具测试：旧单问题/新问题集两种形态、多选与自由文本、宿主 Quiz 端口与取消传递。
//
// 来源：extensions/cli/src/tools/askQuestion.test.ts
package tools

import (
	"context"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/engine"
	coretools "github.com/linanwanttodo/TNT/internal/core/tools"
)

type askQuestionFakeQuiz struct {
	calls  []askQuestionFakeCall
	answer engine.QuizAnswer
	err    error
	onAsk  func(ctx context.Context, questions []engine.QuizQuestion, toolCallID string, signal context.Context) (engine.QuizAnswer, error)
}

type askQuestionFakeCall struct {
	questions  []engine.QuizQuestion
	toolCallID string
}

func (q *askQuestionFakeQuiz) AskQuestions(ctx context.Context, questions []engine.QuizQuestion, toolCallID string, signal context.Context) (engine.QuizAnswer, error) {
	q.calls = append(q.calls, askQuestionFakeCall{questions: questions, toolCallID: toolCallID})
	if q.onAsk != nil {
		return q.onAsk(ctx, questions, toolCallID, signal)
	}
	return q.answer, q.err
}

func askQuestionRun(t *testing.T, quiz *askQuestionFakeQuiz, args map[string]any, runCtx *coretools.ToolRunContext) (string, error) {
	t.Helper()
	// Go 版 AskQuestion 从 runCtx.Signal（即回合取消 ctx）取宿主服务；把 Quiz 端口挂在这个 ctx 上。
	signalCtx := context.Background()
	if runCtx != nil && runCtx.Signal != nil {
		signalCtx = runCtx.Signal
	}
	if runCtx == nil {
		runCtx = &coretools.ToolRunContext{}
	}
	copied := *runCtx
	copied.Signal = engine.WithEngineServices(signalCtx, &engine.EngineServices{Quiz: quiz})
	runResult, err := coretools.AskQuestionTool.Run(args, &copied)
	if err != nil {
		return "", err
	}
	return coretools.ToolResultContent(runResult), nil
}

func TestAskQuestionTool(t *testing.T) {
	t.Run("accepts the legacy single question and keeps its result wording", func(t *testing.T) {
		quiz := &askQuestionFakeQuiz{answer: engine.QuizAnswer{
			"requestId":      "quiz-1",
			"answer":         "Beta",
			"isCustomAnswer": false,
			"answers": []any{map[string]any{
				"question": "Pick", "answer": "Beta", "isCustomAnswer": false,
			}},
		}}
		result, err := askQuestionRun(t, quiz, map[string]any{"question": "Pick", "options": []any{"Alpha", "Beta"}}, nil)
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if result != `User selected option 2: "Beta"` {
			t.Fatalf("result = %q", result)
		}
		if len(quiz.calls) != 1 || quiz.calls[0].toolCallID != "" {
			t.Fatalf("calls = %+v", quiz.calls)
		}
		question := quiz.calls[0].questions
		if len(question) != 1 || question[0].Question != "Pick" || !equalStringSlices(question[0].Options, []string{"Alpha", "Beta"}) {
			t.Fatalf("questions = %+v", question)
		}
	})

	t.Run("accepts a validated question set with multi-select and free text", func(t *testing.T) {
		quiz := &askQuestionFakeQuiz{answer: engine.QuizAnswer{
			"requestId":      "quiz-1",
			"answer":         "Q: First\nA: b\n\nQ: Second\nA: typed",
			"isCustomAnswer": true,
			"answers": []any{
				map[string]any{"question": "First", "answer": "b", "isCustomAnswer": false},
				map[string]any{"question": "Second", "answer": "typed", "isCustomAnswer": true},
			},
		}}
		result, err := askQuestionRun(t, quiz, map[string]any{"questions": []any{
			map[string]any{"question": "First", "options": []any{"a", "b"}, "header": "One"},
			map[string]any{"question": "Second", "freeText": true, "header": "Two"},
		}}, nil)
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if result != "User answered:\nQ: First\nA: b\n\nQ: Second\nA: typed" {
			t.Fatalf("result = %q", result)
		}
		questions := quiz.calls[0].questions
		if len(questions) != 2 {
			t.Fatalf("questions = %+v", questions)
		}
		if questions[0].Question != "First" || !equalStringSlices(questions[0].Options, []string{"a", "b"}) || questions[0].Header != "One" {
			t.Fatalf("questions[0] = %+v", questions[0])
		}
		if questions[1].Question != "Second" || !questions[1].AllowOther || questions[1].Header != "Two" {
			t.Fatalf("questions[1] = %+v", questions[1])
		}
	})

	t.Run("names the selected labels of a multi-select question", func(t *testing.T) {
		quiz := &askQuestionFakeQuiz{answer: engine.QuizAnswer{
			"requestId": "quiz-1",
			"answer":    "a, c",
			"answers": []any{map[string]any{
				"question": "Pick many", "answer": "a, c", "isCustomAnswer": false, "selected": []any{"a", "c"},
			}},
		}}
		result, err := askQuestionRun(t, quiz, map[string]any{"questions": []any{
			map[string]any{"question": "Pick many", "options": []any{"a", "b", "c"}, "multiSelect": true},
		}}, nil)
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if result != `User selected options: "a", "c"` {
			t.Fatalf("result = %q", result)
		}
	})

	t.Run("asks through the host's injected quiz port, not the CLI singleton", func(t *testing.T) {
		quiz := &askQuestionFakeQuiz{answer: engine.QuizAnswer{
			"requestId": "quiz-1",
			"answer":    "Hosted",
			"answers": []any{map[string]any{
				"question": "Pick", "answer": "Hosted", "isCustomAnswer": true,
			}},
		}}
		result, err := askQuestionRun(t, quiz, map[string]any{"question": "Pick", "options": []any{"Alpha", "Beta"}}, &coretools.ToolRunContext{
			ToolCallID: "call-1", ParallelToolCallCount: 1,
		})
		if err != nil {
			t.Fatalf("run failed: %v", err)
		}
		if result != `User provided custom answer: "Hosted"` {
			t.Fatalf("result = %q", result)
		}
		if len(quiz.calls) != 1 || quiz.calls[0].toolCallID != "call-1" {
			t.Fatalf("calls = %+v", quiz.calls)
		}
	})

	t.Run("refuses an empty question set", func(t *testing.T) {
		quiz := &askQuestionFakeQuiz{}
		_, err := askQuestionRun(t, quiz, map[string]any{"questions": []any{}}, nil)
		if err == nil || !strings.Contains(err.Error(), "questions must be a non-empty array") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("caps a question set at eight", func(t *testing.T) {
		questions := make([]any, 0, 9)
		for i := 0; i < 9; i++ {
			questions = append(questions, map[string]any{"question": "Question " + itoaTiny(i+1)})
		}
		quiz := &askQuestionFakeQuiz{}
		_, err := askQuestionRun(t, quiz, map[string]any{"questions": questions}, nil)
		if err == nil || !strings.Contains(err.Error(), "AskQuestion accepts at most 8 questions") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("refuses a call with neither form", func(t *testing.T) {
		quiz := &askQuestionFakeQuiz{}
		_, err := askQuestionRun(t, quiz, map[string]any{}, nil)
		if err == nil || !strings.Contains(err.Error(), "question must be a non-empty string") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("names the bad field inside a question", func(t *testing.T) {
		quiz := &askQuestionFakeQuiz{}
		_, err := askQuestionRun(t, quiz, map[string]any{"questions": []any{map[string]any{"options": []any{"a"}}}}, nil)
		if err == nil || !strings.Contains(err.Error(), "questions[0].question must be a non-empty string") {
			t.Fatalf("err = %v", err)
		}
		_, err = askQuestionRun(t, quiz, map[string]any{"questions": []any{
			map[string]any{"question": "Pick", "options": []any{"a", 2}},
		}}, nil)
		if err == nil || !strings.Contains(err.Error(), "questions[0].options[1] must be a non-empty string") {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("hands the turn signal to the quiz wait so a stop ends it", func(t *testing.T) {
		turnCtx, cancel := context.WithCancel(context.Background())
		var observedSignal context.Context
		quiz := &askQuestionFakeQuiz{onAsk: func(ctx context.Context, _ []engine.QuizQuestion, _ string, signal context.Context) (engine.QuizAnswer, error) {
			observedSignal = signal
			<-signal.Done()
			return nil, signal.Err()
		}}
		done := make(chan error, 1)
		go func() {
			_, err := askQuestionRun(t, quiz, map[string]any{"question": "Pick", "options": []any{"Alpha", "Beta"}}, &coretools.ToolRunContext{
				ToolCallID: "call-1", ParallelToolCallCount: 1, Signal: turnCtx,
			})
			done <- err
		}()
		cancel()
		err := <-done
		if err == nil {
			t.Fatal("run succeeded after abort")
		}
		if len(quiz.calls) != 1 {
			t.Fatalf("calls = %d, want 1", len(quiz.calls))
		}
		if observedSignal == nil || observedSignal.Err() == nil {
			t.Fatal("signal was not handed to the quiz wait")
		}
	})
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func itoaTiny(value int) string {
	if value == 0 {
		return "0"
	}
	digits := ""
	for value > 0 {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
	}
	return digits
}
