// QuizPrompt 测试：单选/多选/自定义回答、问题切换、取消与折叠答案。
//
// 来源：extensions/cli/src/ui/components/QuizPrompt.test.tsx
package ui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type quizAnswerCapture struct {
	request string
	answer  string
	answers []coreservices.QuizItemAnswer
	called  bool
	custom  bool
}

func newQuizPromptForTest(props QuizPromptProps) (*QuizPrompt, *quizAnswerCapture, *string) {
	capture := &quizAnswerCapture{}
	cancelled := ""
	if props.RequestID == "" {
		props.RequestID = "req-1"
	}
	props.OnAnswer = func(requestID, answer string, isCustomAnswer bool, answers []coreservices.QuizItemAnswer) {
		capture.called = true
		capture.request = requestID
		capture.answer = answer
		capture.custom = isCustomAnswer
		capture.answers = answers
	}
	if props.OnCancel != nil {
		onCancel := props.OnCancel
		props.OnCancel = func(requestID string) {
			cancelled = requestID
			onCancel(requestID)
		}
	}
	return NewQuizPrompt(props), capture, &cancelled
}

func TestQuizPrompt(t *testing.T) {
	t191SetLocaleEn(t)

	renderQuiz := func() (*QuizPrompt, *quizAnswerCapture) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Question: "Pick one",
			Options:  []string{"Alpha", "Beta"},
		})
		return prompt, capture
	}
	press := func(prompt *QuizPrompt, input string, key Key) { prompt.HandleKey(input, key) }

	t.Run("keeps the single-question answer contract and hint", func(t *testing.T) {
		prompt, capture := renderQuiz()
		if got := i18n.T("quiz.hint", nil); got != "Enter to select · Up/Down to navigate · Tab to switch questions · Esc to cancel" {
			t.Fatalf("quiz.hint = %q", got)
		}
		frame := prompt.Render()
		if !strings.Contains(frame, "Enter to select") || !strings.Contains(frame, "Esc to cancel") {
			t.Fatalf("frame missing hint: %q", frame)
		}
		press(prompt, "", Key{DownArrow: true})
		press(prompt, "", Key{Return: true})
		if !capture.called || capture.request != "req-1" || capture.answer != "Beta" || capture.custom {
			t.Fatalf("captured = %+v", capture)
		}
		want := []coreservices.QuizItemAnswer{{Question: "Pick one", Answer: "Beta"}}
		if !reflect.DeepEqual(capture.answers, want) {
			t.Fatalf("answers = %+v, want %+v", capture.answers, want)
		}
	})

	t.Run("does not replace a highlighted option when letters are typed", func(t *testing.T) {
		prompt, capture := renderQuiz()
		press(prompt, "zzz", Key{})
		if strings.Contains(prompt.Render(), "zzz") {
			t.Fatalf("typing replaced option: %q", prompt.Render())
		}
		press(prompt, "", Key{Return: true})
		if !capture.called || capture.answer != "Alpha" {
			t.Fatalf("captured = %+v", capture)
		}
	})

	t.Run("switches questions with Tab, Shift+Tab and the arrow keys", func(t *testing.T) {
		prompt, _, _ := newQuizPromptForTest(QuizPromptProps{
			Questions: []QuizPromptQuestion{
				{Question: "First question?", Options: []string{"One", "Two"}},
				{Question: "Second question?", Options: []string{"Three", "Four"}},
			},
		})
		if !strings.Contains(prompt.Render(), "First question?") {
			t.Fatalf("frame = %q", prompt.Render())
		}
		press(prompt, "", Key{Tab: true})
		if !strings.Contains(prompt.Render(), "Second question?") || strings.Contains(prompt.Render(), "First question?") {
			t.Fatalf("tab did not switch question: %q", prompt.Render())
		}
		press(prompt, "", Key{Tab: true, Shift: true})
		if !strings.Contains(prompt.Render(), "First question?") {
			t.Fatalf("shift+tab did not switch back: %q", prompt.Render())
		}
		press(prompt, "", Key{RightArrow: true})
		if !strings.Contains(prompt.Render(), "Second question?") {
			t.Fatalf("right arrow did not switch question: %q", prompt.Render())
		}
		press(prompt, "", Key{LeftArrow: true})
		if !strings.Contains(prompt.Render(), "First question?") {
			t.Fatalf("left arrow did not switch question: %q", prompt.Render())
		}
	})

	t.Run("marks answered tabs and folds the set into one answer", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Questions: []QuizPromptQuestion{
				{Question: "First question?", Options: []string{"A1", "A2"}},
				{Question: "Second question?", Options: []string{"B1"}},
			},
		})
		frame := prompt.Render()
		if !strings.Contains(frame, "Q1") || !strings.Contains(frame, "Q2") {
			t.Fatalf("frame missing unanswered tabs: %q", frame)
		}
		press(prompt, "", Key{Return: true})
		if !strings.Contains(prompt.Render(), "Second question?") {
			t.Fatalf("frame missing next question: %q", prompt.Render())
		}
		press(prompt, "", Key{Return: true})
		if !capture.called {
			t.Fatal("answer was not submitted")
		}
		if capture.answer != "Q: First question?\nA: A1\n\nQ: Second question?\nA: B1" {
			t.Fatalf("folded answer = %q", capture.answer)
		}
		want := []coreservices.QuizItemAnswer{
			{Question: "First question?", Answer: "A1"},
			{Question: "Second question?", Answer: "B1"},
		}
		if !reflect.DeepEqual(capture.answers, want) {
			t.Fatalf("answers = %+v, want %+v", capture.answers, want)
		}
	})

	t.Run("toggles a multi-select set with Space and submits it with Enter", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Question: "Pick many",
			Questions: []QuizPromptQuestion{{
				Question:    "Pick many",
				Options:     []string{"One", "Two", "Three"},
				MultiSelect: true,
			}},
		})
		if got := i18n.T("quiz.hintMulti", nil); got != "Space to toggle · Enter to submit · Up/Down to navigate · Tab to switch questions · Esc to cancel" {
			t.Fatalf("quiz.hintMulti = %q", got)
		}
		frame := prompt.Render()
		if !strings.Contains(frame, "Space to toggle") || !strings.Contains(frame, "Enter to submit") {
			t.Fatalf("frame missing multi hint: %q", frame)
		}
		press(prompt, " ", Key{})
		if !strings.Contains(prompt.Render(), "["+compSymbols().Check+"] One") {
			t.Fatalf("frame missing checked option: %q", prompt.Render())
		}
		press(prompt, "", Key{DownArrow: true})
		press(prompt, " ", Key{})
		press(prompt, "", Key{Return: true})
		if !capture.called || capture.answer != "One, Two" || capture.custom {
			t.Fatalf("captured = %+v", capture)
		}
		want := []coreservices.QuizItemAnswer{{
			Question: "Pick many",
			Answer:   "One, Two",
			Selected: []string{"One", "Two"},
		}}
		if !reflect.DeepEqual(capture.answers, want) {
			t.Fatalf("answers = %+v, want %+v", capture.answers, want)
		}
	})

	t.Run("renders headers and folds a per-question multi-select set", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Questions: []QuizPromptQuestion{
				{Question: "First?", Options: []string{"A1", "A2"}, Header: "Scope"},
				{Question: "Second?", Options: []string{"B1", "B2"}, MultiSelect: true, Header: "Extras"},
			},
		})
		frame := prompt.Render()
		if !strings.Contains(frame, "Scope") || !strings.Contains(frame, "Extras") {
			t.Fatalf("frame missing headers: %q", frame)
		}
		press(prompt, "", Key{Return: true})
		if !strings.Contains(prompt.Render(), "Second?") {
			t.Fatalf("frame missing second question: %q", prompt.Render())
		}
		press(prompt, " ", Key{})
		press(prompt, "", Key{DownArrow: true})
		press(prompt, " ", Key{})
		press(prompt, "", Key{Return: true})
		if !capture.called || capture.answer != "Q: First?\nA: A1\n\nQ: Second?\nA: B1, B2" {
			t.Fatalf("captured = %+v", capture)
		}
		want := []coreservices.QuizItemAnswer{
			{Question: "First?", Answer: "A1"},
			{Question: "Second?", Answer: "B1, B2", Selected: []string{"B1", "B2"}},
		}
		if !reflect.DeepEqual(capture.answers, want) {
			t.Fatalf("answers = %+v, want %+v", capture.answers, want)
		}
	})

	t.Run("requires at least one marked option before submitting", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Question: "Pick many",
			Questions: []QuizPromptQuestion{{
				Question:    "Pick many",
				Options:     []string{"One", "Two"},
				MultiSelect: true,
			}},
		})
		press(prompt, "", Key{Return: true})
		if capture.called {
			t.Fatal("multi-select should not submit with no marked options")
		}
		if !strings.Contains(prompt.Render(), "Select at least one option") {
			t.Fatalf("frame = %q", prompt.Render())
		}
	})

	t.Run("turns the Other row into free text and submits it as custom", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Question: "Pick one",
			Options:  []string{"Alpha"},
		})
		press(prompt, "", Key{DownArrow: true})
		press(prompt, "custom", Key{})
		press(prompt, "", Key{Return: true})
		if !capture.called || capture.answer != "custom" || !capture.custom {
			t.Fatalf("captured = %+v", capture)
		}
		want := []coreservices.QuizItemAnswer{{Question: "Pick one", Answer: "custom", IsCustomAnswer: true}}
		if !reflect.DeepEqual(capture.answers, want) {
			t.Fatalf("answers = %+v, want %+v", capture.answers, want)
		}
	})

	t.Run("adds typed Other text to a multi-select set", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Question: "Pick many",
			Questions: []QuizPromptQuestion{{
				Question:    "Pick many",
				Options:     []string{"One", "Two"},
				MultiSelect: true,
			}},
		})
		press(prompt, "", Key{DownArrow: true})
		press(prompt, "", Key{DownArrow: true})
		press(prompt, "custom", Key{})
		if !strings.Contains(prompt.Render(), "custom") {
			t.Fatalf("frame missing typed text: %q", prompt.Render())
		}
		press(prompt, "", Key{Return: true})
		press(prompt, "", Key{Return: true})
		if !capture.called || capture.answer != "custom" || !capture.custom {
			t.Fatalf("captured = %+v", capture)
		}
		want := []coreservices.QuizItemAnswer{{
			Question:       "Pick many",
			Answer:         "custom",
			IsCustomAnswer: true,
			Selected:       []string{"custom"},
		}}
		if !reflect.DeepEqual(capture.answers, want) {
			t.Fatalf("answers = %+v, want %+v", capture.answers, want)
		}
	})

	t.Run("accepts a free-text question without options", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{Question: "Describe the change"})
		press(prompt, "hello", Key{})
		press(prompt, "", Key{Return: true})
		if !capture.called || capture.answer != "hello" || !capture.custom {
			t.Fatalf("captured = %+v", capture)
		}
		want := []coreservices.QuizItemAnswer{{Question: "Describe the change", Answer: "hello", IsCustomAnswer: true}}
		if !reflect.DeepEqual(capture.answers, want) {
			t.Fatalf("answers = %+v, want %+v", capture.answers, want)
		}
	})

	t.Run("cancels with a clear answer on Escape", func(t *testing.T) {
		prompt, capture := renderQuiz()
		press(prompt, "", Key{Escape: true})
		cancelled := i18n.T("quiz.cancelled", nil)
		if !capture.called || capture.answer != cancelled || !capture.custom {
			t.Fatalf("captured = %+v", capture)
		}
		want := []coreservices.QuizItemAnswer{{Question: "Pick one", Answer: cancelled, IsCustomAnswer: true}}
		if !reflect.DeepEqual(capture.answers, want) {
			t.Fatalf("answers = %+v, want %+v", capture.answers, want)
		}
	})

	t.Run("gives a cancel handler the request instead of an answer", func(t *testing.T) {
		onCancelCalled := false
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Question: "Pick one",
			Options:  []string{"Alpha"},
			OnCancel: func(requestID string) { onCancelCalled = true },
		})
		press(prompt, "", Key{Escape: true})
		if !onCancelCalled {
			t.Fatal("cancel handler was not called")
		}
		if capture.called {
			t.Fatal("answer should not be called when a cancel handler exists")
		}
	})
}

func TestQuizPromptCustomAnswerAndMouse(t *testing.T) {
	t191SetLocaleEn(t)
	press := func(prompt *QuizPrompt, input string, key Key) { prompt.HandleKey(input, key) }

	t.Run("offers a blank custom answer row and submits blank unanswered questions", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Questions: []QuizPromptQuestion{
				{Question: "First?", Options: []string{"A1", "A2"}},
				{Question: "Second?", Options: []string{"B1"}},
			},
		})
		frame := prompt.Render()
		if !strings.Contains(frame, i18n.T("quiz.customAnswer", nil)) || !strings.Contains(frame, i18n.T("quiz.submitTab", nil)) {
			t.Fatalf("frame missing custom answer or submit tab:\n%s", frame)
		}
		press(prompt, "", Key{RightArrow: true})
		press(prompt, "", Key{RightArrow: true})
		if !strings.Contains(prompt.Render(), i18n.T("quiz.submit", nil)) {
			t.Fatalf("frame missing submit page:\n%s", prompt.Render())
		}
		if !prompt.HandleMouse(5, 4, "press") {
			t.Fatalf("submit row click not handled")
		}
		if !capture.called {
			t.Fatal("submit row did not submit")
		}
		if capture.answer != "Q: First?\nA: \n\nQ: Second?\nA: " {
			t.Fatalf("blank answers = %q", capture.answer)
		}
	})

	t.Run("clicks a question tab, a custom answer row and the submit row", func(t *testing.T) {
		prompt, capture, _ := newQuizPromptForTest(QuizPromptProps{
			Questions: []QuizPromptQuestion{
				{Question: "First?", Options: []string{"A1"}, Header: "One"},
				{Question: "Second?", Options: []string{"B1"}, Header: "Two"},
			},
		})
		prompt.Render()
		if !prompt.HandleMouse(0, 15, "press") {
			t.Fatal("tab click not handled")
		}
		if !strings.Contains(prompt.Render(), "Second?") {
			t.Fatalf("tab click did not switch question: %q", prompt.Render())
		}
		if !prompt.HandleMouse(4, 4, "press") {
			t.Fatal("custom row click not handled")
		}
		press(prompt, "my own", Key{})
		press(prompt, "", Key{Return: true})
		// First? is still unanswered; switch to the Submit tab and click submit.
		if !capture.called {
			for prompt.ActiveIndex() != len(prompt.Questions()) {
				press(prompt, "", Key{RightArrow: true})
			}
			prompt.Render()
			if !prompt.HandleMouse(5, 4, "press") {
				t.Fatal("submit row click not handled")
			}
		}
		if !capture.called {
			t.Fatal("answers were not submitted")
		}
		found := false
		for _, answer := range capture.answers {
			if answer.Question == "Second?" && answer.Answer == "my own" && answer.IsCustomAnswer {
				found = true
			}
			if answer.Question == "First?" && answer.Answer != "" {
				t.Fatalf("first answer = %q, want blank", answer.Answer)
			}
		}
		if !found {
			t.Fatalf("custom answer missing: %+v", capture.answers)
		}
	})
}
