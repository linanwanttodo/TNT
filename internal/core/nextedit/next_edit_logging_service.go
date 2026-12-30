// 文件用途：next-edit 的接受/拒绝/中断记录服务（单例）：管理取消函数、10 秒拒绝计时与 dev-data 日志。
// 来源：core/nextEdit/NextEditLoggingService.ts
package nextedit

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/data"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// PendingCompletion 是一次尚未拿到完整 outcome 的请求摘要。
type PendingCompletion struct {
	StartTime     int64  `json:"startTime"`
	ModelName     string `json:"modelName,omitempty"`
	ModelProvider string `json:"modelProvider,omitempty"`
	Filepath      string `json:"filepath,omitempty"`
}

// LastDisplayedCompletion 是最近一次展示给用户的补全。
type LastDisplayedCompletion struct {
	ID          string `json:"id"`
	DisplayedAt int64  `json:"displayedAt"`
}

// NextEditLoggingService 是 next-edit 日志单例。
type NextEditLoggingService struct {
	mu sync.Mutex
	// 以下 map 都以 completionId 为 key。
	abortControllers        map[string]context.CancelFunc
	logRejectionTimeouts    map[string]*time.Timer
	outcomes                map[string]*NextEditOutcome
	pendingCompletions      map[string]*PendingCompletion
	LastDisplayedCompletion *LastDisplayedCompletion
}

var nextEditLoggingServiceInstance *NextEditLoggingService
var nextEditLoggingServiceOnce sync.Once

// GetNextEditLoggingServiceInstance 返回单例。
func GetNextEditLoggingServiceInstance() *NextEditLoggingService {
	nextEditLoggingServiceOnce.Do(func() {
		nextEditLoggingServiceInstance = &NextEditLoggingService{
			abortControllers:     make(map[string]context.CancelFunc),
			logRejectionTimeouts: make(map[string]*time.Timer),
			outcomes:             make(map[string]*NextEditOutcome),
			pendingCompletions:   make(map[string]*PendingCompletion),
		}
	})
	return nextEditLoggingServiceInstance
}

// CreateAbortController 为一次请求创建可取消的 context，并登记为待完成请求。
func (s *NextEditLoggingService) CreateAbortController(completionID string) context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	s.abortControllers[completionID] = cancel
	s.mu.Unlock()
	s.TrackPendingCompletion(completionID)
	return ctx
}

// DeleteAbortController 移除请求的取消函数与待完成记录。
func (s *NextEditLoggingService) DeleteAbortController(completionID string) {
	s.mu.Lock()
	delete(s.abortControllers, completionID)
	delete(s.pendingCompletions, completionID)
	s.mu.Unlock()
}

// TrackPendingCompletion 记录一次新的补全请求。
func (s *NextEditLoggingService) TrackPendingCompletion(completionID string) {
	s.mu.Lock()
	s.pendingCompletions[completionID] = &PendingCompletion{StartTime: time.Now().UnixMilli()}
	s.mu.Unlock()
}

// UpdatePendingCompletion 用已知的模型/文件信息补充待完成记录；没有记录时新建。
func (s *NextEditLoggingService) UpdatePendingCompletion(completionID, modelName, modelProvider, filepath string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	pending, ok := s.pendingCompletions[completionID]
	if !ok {
		pending = &PendingCompletion{StartTime: time.Now().UnixMilli()}
		s.pendingCompletions[completionID] = pending
	}
	if modelName != "" {
		pending.ModelName = modelName
	}
	if modelProvider != "" {
		pending.ModelProvider = modelProvider
	}
	if filepath != "" {
		pending.Filepath = filepath
	}
}

// Cancel 中断所有进行中的请求。
func (s *NextEditLoggingService) Cancel() {
	s.mu.Lock()
	ids := make([]string, 0, len(s.abortControllers))
	for id := range s.abortControllers {
		ids = append(ids, id)
	}
	s.mu.Unlock()
	for _, completionID := range ids {
		s.handleAbort(completionID)
		s.mu.Lock()
		cancel := s.abortControllers[completionID]
		s.mu.Unlock()
		if cancel != nil {
			cancel()
		}
	}
	s.mu.Lock()
	s.abortControllers = make(map[string]context.CancelFunc)
	s.mu.Unlock()
}

// Accept 标记补全被接受并记录日志。
func (s *NextEditLoggingService) Accept(completionID string) *NextEditOutcome {
	s.mu.Lock()
	delete(s.pendingCompletions, completionID)
	if timer, ok := s.logRejectionTimeouts[completionID]; ok {
		timer.Stop()
		delete(s.logRejectionTimeouts, completionID)
	}
	outcome, ok := s.outcomes[completionID]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	outcome.Accepted = boolPtr(true)
	outcome.Aborted = boolPtr(false)
	delete(s.outcomes, completionID)
	s.mu.Unlock()
	s.logNextEditOutcome(outcome)
	return outcome
}

// Reject 标记补全被拒绝并记录日志。
func (s *NextEditLoggingService) Reject(completionID string) *NextEditOutcome {
	s.mu.Lock()
	delete(s.pendingCompletions, completionID)
	if timer, ok := s.logRejectionTimeouts[completionID]; ok {
		timer.Stop()
		delete(s.logRejectionTimeouts, completionID)
	}
	outcome, ok := s.outcomes[completionID]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	outcome.Accepted = boolPtr(false)
	outcome.Aborted = boolPtr(false)
	delete(s.outcomes, completionID)
	s.mu.Unlock()
	s.logNextEditOutcome(outcome)
	return outcome
}

// CancelRejectionTimeout 取消拒绝计时并丢弃 outcome（不再记录）。
func (s *NextEditLoggingService) CancelRejectionTimeout(completionID string) {
	s.cancelRejectionTimeout(completionID)
	s.mu.Lock()
	delete(s.outcomes, completionID)
	s.mu.Unlock()
}

// CancelRejectionTimeoutButKeepCompletionID 只停掉计时器，保留 outcome 供后续记录。
func (s *NextEditLoggingService) CancelRejectionTimeoutButKeepCompletionID(completionID string) {
	s.mu.Lock()
	if timer, ok := s.logRejectionTimeouts[completionID]; ok {
		timer.Stop()
	}
	s.mu.Unlock()
}

func (s *NextEditLoggingService) cancelRejectionTimeout(completionID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if timer, ok := s.logRejectionTimeouts[completionID]; ok {
		timer.Stop()
		delete(s.logRejectionTimeouts, completionID)
	}
}

// MarkDisplayed 记录已展示的补全：等待 10 秒，仍未接受则按拒绝记录。
func (s *NextEditLoggingService) MarkDisplayed(completionID string, outcome *NextEditOutcome) {
	s.mu.Lock()
	delete(s.pendingCompletions, completionID)
	outcome.Aborted = boolPtr(false)

	logRejectionTimeout := time.AfterFunc(time.Duration(util.CountCompletionRejectedAfter)*time.Millisecond, func() {
		s.mu.Lock()
		outcome.Accepted = boolPtr(false)
		outcome.Aborted = boolPtr(false)
		delete(s.logRejectionTimeouts, completionID)
		delete(s.outcomes, completionID)
		s.mu.Unlock()
		s.logNextEditOutcome(outcome)
	})

	s.outcomes[completionID] = outcome
	s.logRejectionTimeouts[completionID] = logRejectionTimeout

	// 上一条还在等待拒绝、且本条是它的延续（首行互为前后缀）时，取消上一条的拒绝计时。
	previous := s.LastDisplayedCompletion
	now := time.Now().UnixMilli()
	if previous != nil {
		if _, waiting := s.logRejectionTimeouts[previous.ID]; waiting {
			previousOutcome := s.outcomes[previous.ID]
			c1 := ""
			if previousOutcome != nil {
				c1 = firstLine(previousOutcome.Completion)
			}
			c2 := firstLine(outcome.Completion)
			if previousOutcome != nil &&
				(strings.HasSuffix(c1, c2) || strings.HasSuffix(c2, c1) ||
					strings.HasPrefix(c1, c2) || strings.HasPrefix(c2, c1)) {
				s.cancelRejectionTimeout(previous.ID)
			} else if now-previous.DisplayedAt < 500 {
				s.cancelRejectionTimeout(previous.ID)
			}
		}
	}

	s.LastDisplayedCompletion = &LastDisplayedCompletion{ID: completionID, DisplayedAt: now}
	s.mu.Unlock()
}

// HandleAbort 中断一次补全：只有展示过的补全才会记录日志。
func (s *NextEditLoggingService) HandleAbort(completionID string) {
	s.handleAbort(completionID)
}

func (s *NextEditLoggingService) handleAbort(completionID string) {
	s.mu.Lock()
	if timer, ok := s.logRejectionTimeouts[completionID]; ok {
		timer.Stop()
		delete(s.logRejectionTimeouts, completionID)
	}
	outcome, ok := s.outcomes[completionID]
	if ok {
		outcome.Aborted = boolPtr(true)
		delete(s.outcomes, completionID)
	}
	delete(s.pendingCompletions, completionID)
	s.mu.Unlock()

	if ok {
		s.logNextEditOutcome(outcome)
	}
}

func (s *NextEditLoggingService) logNextEditOutcome(outcome *NextEditOutcome) {
	if outcome.Aborted == nil {
		outcome.Aborted = boolPtr(false)
	}
	data.GetDataLoggerInstance().LogDevData(data.DevDataLogEvent{
		Name: "nextEditOutcome",
		Data: structToMap(outcome),
	})
}

func firstLine(text string) string {
	return strings.Split(text, "\n")[0]
}

func boolPtr(v bool) *bool { return &v }

// structToMap 把 outcome 序列化成日志事件需要的 map（对应 TS 直接传对象）。
func structToMap(v any) map[string]any {
	result := map[string]any{}
	raw, err := json.Marshal(v)
	if err != nil {
		return result
	}
	_ = json.Unmarshal(raw, &result)
	return result
}
