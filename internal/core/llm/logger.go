// 文件用途：LLM 交互日志记录器与单次交互日志（生成 interactionId、时间戳并广播给监听器）。
// 来源：core/llm/logger.ts
package llm

import (
	"strconv"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
)

// LLMLogItemFunc 是日志项监听回调。
type LLMLogItemFunc func(item core.LLMInteractionItem)

// LLMLogger 创建交互日志并向外广播日志项。
type LLMLogger struct {
	mu        sync.Mutex
	nextID    int
	listeners []LLMLogItemFunc
}

// CreateInteractionLog 开启一次新的交互日志（interactionId 为自增十进制字符串）。
func (l *LLMLogger) CreateInteractionLog() core.ILLMInteractionLog {
	l.mu.Lock()
	id := strconv.Itoa(l.nextID)
	l.nextID++
	l.mu.Unlock()
	return &LLMInteractionLog{logger: l, InteractionID: id}
}

// OnLogItem 注册日志项监听器。
func (l *LLMLogger) OnLogItem(listener LLMLogItemFunc) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.listeners = append(l.listeners, listener)
}

// LogItem 向所有监听器广播一条日志项（对应 TS 的 _logItem）。
func (l *LLMLogger) LogItem(item core.LLMInteractionItem) {
	l.mu.Lock()
	listeners := append([]LLMLogItemFunc(nil), l.listeners...)
	l.mu.Unlock()
	for _, listener := range listeners {
		listener(item)
	}
}

// LLMInteractionLog 记录单个交互的事件并补齐 interactionId/timestamp。
type LLMInteractionLog struct {
	logger        *LLMLogger
	InteractionID string
}

// LogItem 填充 interactionId 与当前毫秒时间戳后交给 logger 广播。
func (l *LLMInteractionLog) LogItem(item core.LLMInteractionItemDetails) {
	item.InteractionID = l.InteractionID
	item.Timestamp = time.Now().UnixMilli()
	l.logger.LogItem(item)
}
