// 补全结果的接受/拒绝记录与日志上报：按 completionID 管理取消句柄与拒绝超时。
// 来源：core/autocomplete/util/AutocompleteLoggingService.ts
package util

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/data"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

// DisplayedCompletion 记录最近一次展示的补全。
type DisplayedCompletion struct {
	ID          string
	DisplayedAt int64 // Unix 毫秒
}

// AutocompleteLoggingService 管理每次补全的取消句柄、拒绝超时与 outcome；零值可用。
type AutocompleteLoggingService struct {
	mu                      sync.Mutex
	abortControllers        map[string]context.CancelFunc
	logRejectionTimeouts    map[string]*time.Timer
	outcomes                map[string]*AutocompleteOutcome
	LastDisplayedCompletion *DisplayedCompletion
}

func (s *AutocompleteLoggingService) ensureMapsLocked() {
	if s.abortControllers == nil {
		s.abortControllers = map[string]context.CancelFunc{}
	}
	if s.logRejectionTimeouts == nil {
		s.logRejectionTimeouts = map[string]*time.Timer{}
	}
	if s.outcomes == nil {
		s.outcomes = map[string]*AutocompleteOutcome{}
	}
}

// CreateAbortController 为一次补全创建可取消的 context，并按 completionID 记录。
func (s *AutocompleteLoggingService) CreateAbortController(completionID string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.ensureMapsLocked()
	s.abortControllers[completionID] = cancel
	s.mu.Unlock()
	return ctx, cancel
}

// DeleteAbortController 移除指定补全的句柄（不主动取消，与 TS 一致）。
func (s *AutocompleteLoggingService) DeleteAbortController(completionID string) {
	s.mu.Lock()
	delete(s.abortControllers, completionID)
	s.mu.Unlock()
}

// Cancel 取消所有进行中的补全。
func (s *AutocompleteLoggingService) Cancel() {
	s.mu.Lock()
	cancels := make([]context.CancelFunc, 0, len(s.abortControllers))
	for _, cancel := range s.abortControllers {
		cancels = append(cancels, cancel)
	}
	s.abortControllers = map[string]context.CancelFunc{}
	s.mu.Unlock()
	for _, cancel := range cancels {
		if cancel != nil {
			cancel()
		}
	}
}

// Accept 标记补全被接受并上报结果；不存在时返回 nil。
func (s *AutocompleteLoggingService) Accept(completionID string) *AutocompleteOutcome {
	s.mu.Lock()
	if timer, ok := s.logRejectionTimeouts[completionID]; ok {
		timer.Stop()
		delete(s.logRejectionTimeouts, completionID)
	}
	outcome, ok := s.outcomes[completionID]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	accepted := true
	outcome.Accepted = &accepted
	delete(s.outcomes, completionID)
	s.mu.Unlock()

	s.logAutocompleteOutcome(outcome)
	return outcome
}

func (s *AutocompleteLoggingService) cancelRejectionTimeoutLocked(completionID string) {
	if timer, ok := s.logRejectionTimeouts[completionID]; ok {
		timer.Stop()
		delete(s.logRejectionTimeouts, completionID)
	}
	delete(s.outcomes, completionID)
}

// CancelRejectionTimeout 取消某次补全的拒绝超时并删除其 outcome。
func (s *AutocompleteLoggingService) CancelRejectionTimeout(completionID string) {
	s.mu.Lock()
	s.cancelRejectionTimeoutLocked(completionID)
	s.mu.Unlock()
}

// MarkDisplayed 记录补全已展示；若 COUNT_COMPLETION_REJECTED_AFTER 后未被接受则按拒绝上报。
func (s *AutocompleteLoggingService) MarkDisplayed(completionID string, outcome *AutocompleteOutcome) {
	s.mu.Lock()
	s.ensureMapsLocked()

	logRejectionTimeout := time.AfterFunc(time.Duration(coreutil.CountCompletionRejectedAfter)*time.Millisecond, func() {
		rejected := false
		outcome.Accepted = &rejected
		s.logAutocompleteOutcome(outcome)
		s.mu.Lock()
		delete(s.logRejectionTimeouts, completionID)
		s.mu.Unlock()
	})
	s.outcomes[completionID] = outcome
	s.logRejectionTimeouts[completionID] = logRejectionTimeout

	// 若上一次展示的补全仍在等待拒绝确认，且本次是它的延续（首行互为前后缀），
	// 或两次展示间隔不足 500ms，则取消上一次的拒绝超时。
	previous := s.LastDisplayedCompletion
	now := time.Now().UnixMilli()
	if previous != nil {
		if _, hasTimeout := s.logRejectionTimeouts[previous.ID]; hasTimeout {
			previousOutcome := s.outcomes[previous.ID]
			c1 := ""
			if previousOutcome != nil {
				c1 = firstLine(previousOutcome.Completion)
			}
			c2 := firstLine(outcome.Completion)
			if previousOutcome != nil &&
				(strings.HasSuffix(c1, c2) ||
					strings.HasSuffix(c2, c1) ||
					strings.HasPrefix(c1, c2) ||
					strings.HasPrefix(c2, c1)) {
				s.cancelRejectionTimeoutLocked(previous.ID)
			} else if now-previous.DisplayedAt < 500 {
				s.cancelRejectionTimeoutLocked(previous.ID)
			}
		}
	}

	s.LastDisplayedCompletion = &DisplayedCompletion{
		ID:          completionID,
		DisplayedAt: now,
	}
	s.mu.Unlock()
}

func firstLine(text string) string {
	if idx := strings.IndexByte(text, '\n'); idx >= 0 {
		return text[:idx]
	}
	return text
}

func (s *AutocompleteLoggingService) logAutocompleteOutcome(outcome *AutocompleteOutcome) {
	eventData := map[string]any{
		"useFileSuffix": true, // 旧 schema 遗留字段
	}
	if raw, err := json.Marshal(outcome); err == nil {
		_ = json.Unmarshal(raw, &eventData)
		eventData["useFileSuffix"] = true
	}
	data.GetDataLoggerInstance().LogDevData(data.DevDataLogEvent{
		Name: "autocomplete",
		Data: eventData,
	})
}
