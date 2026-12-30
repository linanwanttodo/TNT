// 排队等待当前轮次结束的输入消息：队列是顺序与身份的权威，视图只订阅事件并
// 从 GetAllMessages 重绘，避免删除或编辑后留下陈旧行。
//
// 来源：extensions/cli/src/stream/messageQueue.ts
package stream

import (
	"strconv"
	"sync"
	"time"

	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// QueuedMessage 是一条等待处理的输入。
type QueuedMessage struct {
	// ID 是界面更新用的稳定标识；正文本身不唯一。
	ID        string              `json:"id"`
	Message   string              `json:"message"`
	ImageMap  map[string][]byte   `json:"-"`
	Timestamp int64               `json:"timestamp"`
	History   *utils.InputHistory `json:"-"`
	// Origin 标明是谁排进来的：停止当前轮次会丢掉读者在当前轮期间敲的内容，
	// 但定时任务触发进队列的条目不能因无关轮次被中断而取消，只有 `/loop off` 才停。
	Origin       string `json:"origin,omitempty"`
	AutomationID string `json:"automationId,omitempty"`
}

// EnqueueOptions 是 EnqueueMessage 的可选来源信息。
type EnqueueOptions struct {
	Origin       string
	AutomationID string
}

// ClearOptions 是 ClearMessages 的选项。
type ClearOptions struct {
	PreserveScheduled bool
}

// MessageEventFunc 是队列事件的监听器；payload 为 *QueuedMessage。
type MessageEventFunc func(payload any)

// MessageQueue 保存等待中的消息并按事件通知视图。
type MessageQueue struct {
	mu         sync.Mutex
	queue      []*QueuedMessage
	nextID     int
	listeners  map[string]map[uint64]MessageEventFunc
	nextListen uint64
}

// NewMessageQueue 创建空队列。
func NewMessageQueue() *MessageQueue {
	return &MessageQueue{
		nextID:    1,
		listeners: map[string]map[uint64]MessageEventFunc{},
	}
}

// On 订阅队列事件，返回取消订阅函数（对应 TS 的 emit 监听器成对注销）。
func (q *MessageQueue) On(event string, handler MessageEventFunc) func() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.nextListen++
	id := q.nextListen
	if q.listeners[event] == nil {
		q.listeners[event] = map[uint64]MessageEventFunc{}
	}
	q.listeners[event][id] = handler
	return func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		delete(q.listeners[event], id)
	}
}

// emit 在锁外调用监听器快照，避免监听器重入队列时死锁。
func (q *MessageQueue) emit(event string, payload any) {
	q.mu.Lock()
	handlers := make([]MessageEventFunc, 0, len(q.listeners[event]))
	for _, handler := range q.listeners[event] {
		handlers = append(handlers, handler)
	}
	q.mu.Unlock()
	for _, handler := range handlers {
		handler(payload)
	}
}

// EnqueueMessage 把一条消息排到队尾并广播 messageQueued。
func (q *MessageQueue) EnqueueMessage(message string, imageMap map[string][]byte, history *utils.InputHistory, options ...EnqueueOptions) bool {
	var opts EnqueueOptions
	if len(options) > 0 {
		opts = options[0]
	}
	origin := opts.Origin
	if origin == "" {
		origin = "user"
	}
	q.mu.Lock()
	queued := &QueuedMessage{
		ID:           "queued-" + strconv.Itoa(q.nextID),
		Message:      message,
		ImageMap:     imageMap,
		Timestamp:    time.Now().UnixMilli(),
		History:      history,
		Origin:       origin,
		AutomationID: opts.AutomationID,
	}
	q.nextID++
	q.queue = append(q.queue, queued)
	length := len(q.queue)
	q.mu.Unlock()

	coreutil.SessionLog.Debug("MessageQueue: Message queued", map[string]any{"queueLength": length})
	q.emit("messageQueued", queued)
	return true
}

// PeekNextMessage 返回最旧的等待条目但不移除；需要先判断能否取走的调用方先 peek 再 dequeue。
func (q *MessageQueue) PeekNextMessage() *QueuedMessage {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.queue) == 0 {
		return nil
	}
	return q.queue[0]
}

// GetNextMessage 按 FIFO 取出下一条并广播 messageDequeued，视图据此只删一行。
func (q *MessageQueue) GetNextMessage() *QueuedMessage {
	q.mu.Lock()
	if len(q.queue) == 0 {
		q.mu.Unlock()
		return nil
	}
	next := q.queue[0]
	q.queue = q.queue[1:]
	q.mu.Unlock()
	q.emit("messageDequeued", next)
	return next
}

// RemoveMessage 按 id 删除一条，供视图的删除操作使用。
func (q *MessageQueue) RemoveMessage(id string) *QueuedMessage {
	q.mu.Lock()
	index := -1
	for i, entry := range q.queue {
		if entry.ID == id {
			index = i
			break
		}
	}
	if index == -1 {
		q.mu.Unlock()
		return nil
	}
	removed := q.queue[index]
	q.queue = append(q.queue[:index], q.queue[index+1:]...)
	q.mu.Unlock()
	q.emit("messageRemoved", removed)
	return removed
}

// UpdateMessage 替换一条的正文且保持位置不变；没有变化时返回 false。
func (q *MessageQueue) UpdateMessage(id string, message string) bool {
	q.mu.Lock()
	var entry *QueuedMessage
	for _, candidate := range q.queue {
		if candidate.ID == id {
			entry = candidate
			break
		}
	}
	if entry == nil || entry.Message == message {
		q.mu.Unlock()
		return false
	}
	entry.Message = message
	q.mu.Unlock()
	q.emit("messageUpdated", entry)
	return true
}

// ClearMessages 丢弃等待条目：reset 清空全部；中断传 preserveScheduled 以保留定时任务条目。
// 返回剩余条数。
func (q *MessageQueue) ClearMessages(options ...ClearOptions) int {
	var opts ClearOptions
	if len(options) > 0 {
		opts = options[0]
	}
	q.mu.Lock()
	if len(q.queue) == 0 {
		q.mu.Unlock()
		return 0
	}
	removed := make([]*QueuedMessage, 0, len(q.queue))
	kept := make([]*QueuedMessage, 0, len(q.queue))
	for _, entry := range q.queue {
		if opts.PreserveScheduled && entry.Origin == "scheduled" {
			kept = append(kept, entry)
			continue
		}
		removed = append(removed, entry)
	}
	if !opts.PreserveScheduled {
		kept = []*QueuedMessage{}
	}
	q.queue = kept
	q.mu.Unlock()

	// 清空事件重置视图；定时条目存活时逐条报告删除，让这些行留在屏幕上。
	if len(kept) == 0 {
		q.emit("messageCleared", nil)
	} else {
		for _, entry := range removed {
			q.emit("messageRemoved", entry)
		}
	}
	return len(kept)
}

// GetAllMessages 返回队列快照，供刚挂载或需要重新同步的视图使用。
func (q *MessageQueue) GetAllMessages() []*QueuedMessage {
	q.mu.Lock()
	defer q.mu.Unlock()
	snapshot := make([]*QueuedMessage, len(q.queue))
	copy(snapshot, q.queue)
	return snapshot
}

// GetQueueLength 返回当前等待条数。
func (q *MessageQueue) GetQueueLength() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.queue)
}

// MessageQueueInstance 是进程级的消息队列单例（TS 的 messageQueue）。
var MessageQueueInstance = NewMessageQueue()
