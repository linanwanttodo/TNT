// 问答服务：把待答问题集交给界面并解析每个问题的回答；保留单问题字符串契约。
//
// 来源：core/services/QuizService.ts
package services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// QuizQuestion 是一道待答问题。
type QuizQuestion struct {
	Question      string   `json:"question"`
	Options       []string `json:"options,omitempty"`
	DefaultAnswer string   `json:"defaultAnswer,omitempty"`
	MultiSelect   bool     `json:"multiSelect,omitempty"`
	FreeText      bool     `json:"freeText,omitempty"`
	Header        string   `json:"header,omitempty"`
}

// QuizItemAnswer 是单个问题的回答。
type QuizItemAnswer struct {
	Question       string   `json:"question"`
	Answer         string   `json:"answer"`
	IsCustomAnswer bool     `json:"isCustomAnswer"`
	Selected       []string `json:"selected,omitempty"`
}

// PendingQuestion 是等待回答的问题集。
type PendingQuestion struct {
	RequestID string         `json:"requestId"`
	Questions []QuizQuestion `json:"questions"`
	Timestamp int64          `json:"timestamp"`
}

// QuizAnswer 是一组问题的回答。
type QuizAnswer struct {
	RequestID      string           `json:"requestId"`
	Answer         string           `json:"answer"`
	IsCustomAnswer bool             `json:"isCustomAnswer"`
	Answers        []QuizItemAnswer `json:"answers"`
}

// QuizServiceState 是问答服务状态。
type QuizServiceState struct {
	PendingQuestion *PendingQuestion `json:"pendingQuestion"`
}

// QuestionRequestedEvent 是问题被提出的事件。
type QuestionRequestedEvent struct {
	RequestID string         `json:"requestId"`
	Question  QuizQuestion   `json:"question"`
	Questions []QuizQuestion `json:"questions"`
}

// QuestionCancelledEvent 是问题被取消的事件。
type QuestionCancelledEvent struct {
	RequestID string `json:"requestId"`
}

// QuestionAnsweredEvent 是问题被回答的事件。
type QuestionAnsweredEvent struct {
	RequestID      string           `json:"requestId"`
	Answer         string           `json:"answer"`
	IsCustomAnswer bool             `json:"isCustomAnswer"`
	Answers        []QuizItemAnswer `json:"answers"`
}

// FormatQuizAnswer 把逐题答案折叠成调用方一直消费的字符串契约。
func FormatQuizAnswer(questions []QuizQuestion, answers []QuizItemAnswer) string {
	if len(questions) == 1 {
		if len(answers) > 0 {
			return answers[0].Answer
		}
		return ""
	}
	result := ""
	for index, question := range questions {
		answer := ""
		if index < len(answers) {
			answer = answers[index].Answer
		}
		if index > 0 {
			result += "\n\n"
		}
		result += fmt.Sprintf("Q: %s\nA: %s", question.Question, answer)
	}
	return result
}

type quizPending struct {
	questions []QuizQuestion
	result    chan quizResult
}

type quizResult struct {
	answer QuizAnswer
	err    error
}

// QuizService 管理待答问题。
type QuizService struct {
	BaseService[QuizServiceState]
	mu       sync.Mutex
	pending  map[string]*quizPending
	sequence int
}

// NewQuizService 创建问答服务。
func NewQuizService() *QuizService {
	service := &QuizService{pending: map[string]*quizPending{}}
	service.InitBase("QuizService", QuizServiceState{PendingQuestion: nil})
	return service
}

// AskQuestion 提出单个问题并返回纯文本答案。
func (s *QuizService) AskQuestion(question QuizQuestion, ctx context.Context) (string, error) {
	answer, err := s.AskQuestions([]QuizQuestion{question}, ctx)
	if err != nil {
		return "", err
	}
	return answer.Answer, nil
}

// AskQuestions 提出问题集并等待逐题答案。
func (s *QuizService) AskQuestions(questions []QuizQuestion, ctx context.Context) (*QuizAnswer, error) {
	if len(questions) == 0 {
		return nil, errors.New("askQuestions needs at least one question")
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}

	s.mu.Lock()
	s.sequence++
	requestID := fmt.Sprintf("quiz-%d-%d", time.Now().UnixMilli(), s.sequence)
	requested := make([]QuizQuestion, len(questions))
	copy(requested, questions)
	entry := &quizPending{questions: requested, result: make(chan quizResult, 1)}
	s.pending[requestID] = entry
	pendingQuestion := &PendingQuestion{RequestID: requestID, Questions: requested, Timestamp: time.Now().UnixMilli()}
	s.SetCurrentState(QuizServiceState{PendingQuestion: pendingQuestion})
	event := QuestionRequestedEvent{RequestID: requestID, Question: requested[0], Questions: requested}
	s.mu.Unlock()
	s.Emit("questionRequested", event)

	if ctx != nil && ctx.Done() != nil {
		go func() {
			<-ctx.Done()
			s.mu.Lock()
			removed := false
			if _, ok := s.pending[requestID]; ok {
				delete(s.pending, requestID)
				removed = true
				state := s.CurrentState()
				if state.PendingQuestion != nil && state.PendingQuestion.RequestID == requestID {
					s.SetCurrentState(QuizServiceState{PendingQuestion: nil})
				}
			}
			s.mu.Unlock()
			if removed {
				s.Emit("questionCancelled", QuestionCancelledEvent{RequestID: requestID})
				entry.result <- quizResult{err: ctx.Err()}
			}
		}()
	}
	result := <-entry.result
	if result.err != nil {
		return nil, result.err
	}
	answer := result.answer
	return &answer, nil
}

// AnswerQuestion 回答待处理请求；answers 携带逐题细节，缺省时把 answer 赋给第一题。
func (s *QuizService) AnswerQuestion(requestID, answer string, isCustomAnswer bool, answers []QuizItemAnswer) bool {
	s.mu.Lock()
	entry, ok := s.pending[requestID]
	if !ok {
		s.mu.Unlock()
		return false
	}
	delete(s.pending, requestID)
	s.SetCurrentState(QuizServiceState{PendingQuestion: nil})
	perQuestion := s.normalizeAnswers(entry.questions, answer, isCustomAnswer, answers)
	custom := isCustomAnswer
	if answers != nil {
		custom = false
		for _, item := range perQuestion {
			if item.IsCustomAnswer {
				custom = true
				break
			}
		}
	}
	resolved := QuizAnswer{
		RequestID:      requestID,
		Answer:         FormatQuizAnswer(entry.questions, perQuestion),
		IsCustomAnswer: custom,
		Answers:        perQuestion,
	}
	event := QuestionAnsweredEvent{
		RequestID:      requestID,
		Answer:         resolved.Answer,
		IsCustomAnswer: resolved.IsCustomAnswer,
		Answers:        perQuestion,
	}
	s.mu.Unlock()
	s.Emit("questionAnswered", event)
	entry.result <- quizResult{answer: resolved}
	return true
}

// Initialize 重置待答状态。
func (s *QuizService) Initialize() QuizServiceState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pending = map[string]*quizPending{}
	s.SetCurrentState(QuizServiceState{PendingQuestion: nil})
	return s.GetState()
}

// GetState 返回当前状态。
func (s *QuizService) GetState() QuizServiceState {
	return s.CurrentState()
}

func (s *QuizService) normalizeAnswers(questions []QuizQuestion, answer string, isCustomAnswer bool, answers []QuizItemAnswer) []QuizItemAnswer {
	result := make([]QuizItemAnswer, 0, len(questions))
	for index, question := range questions {
		if answers != nil && index < len(answers) {
			provided := answers[index]
			item := QuizItemAnswer{
				Question:       question.Question,
				Answer:         provided.Answer,
				IsCustomAnswer: provided.IsCustomAnswer,
			}
			if len(provided.Selected) > 0 {
				item.Selected = append([]string(nil), provided.Selected...)
			}
			result = append(result, item)
			continue
		}
		item := QuizItemAnswer{Question: question.Question}
		if index == 0 {
			item.Answer = answer
			item.IsCustomAnswer = isCustomAnswer
		}
		result = append(result, item)
	}
	return result
}

// QuizServiceInstance 是全局单例。
var QuizServiceInstance = NewQuizService()
