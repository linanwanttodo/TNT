// 文件用途：预取队列单例：把一次整文件 diff 拆出的编辑位置排队，逐条生成待用 outcome。
// 来源：core/nextEdit/NextEditPrefetchQueue.ts
package nextedit

import (
	"context"
	"fmt"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core"
)

// ProcessedItem 是已生成 outcome 的预取项。
type ProcessedItem struct {
	Location core.RangeInFile `json:"location"`
	Outcome  NextEditOutcome  `json:"outcome"`
}

// PrefetchQueue 是预取队列单例（普通队列，但因需要唯一数据源而做成单例）。
type PrefetchQueue struct {
	mu               sync.Mutex
	unprocessedQueue []core.RangeInFile
	processedQueue   []ProcessedItem
	prefetchLimit    int
	cancel           context.CancelFunc
	ctx              context.Context

	usingFullFileDiff bool
}

var prefetchQueueInstance *PrefetchQueue
var prefetchQueueOnce sync.Once

// GetPrefetchQueueInstance 返回单例；prefetchLimit 只在首次创建时生效。
func GetPrefetchQueueInstance(prefetchLimit int) *PrefetchQueue {
	if prefetchLimit <= 0 {
		prefetchLimit = 3
	}
	prefetchQueueOnce.Do(func() {
		ctx, cancel := context.WithCancel(context.Background())
		prefetchQueueInstance = &PrefetchQueue{
			prefetchLimit:     prefetchLimit,
			cancel:            cancel,
			ctx:               ctx,
			usingFullFileDiff: true,
		}
	})
	return prefetchQueueInstance
}

// Initialize 设置是否使用整文件 diff。
func (q *PrefetchQueue) Initialize(usingFullFileDiff bool) {
	q.mu.Lock()
	q.usingFullFileDiff = usingFullFileDiff
	q.mu.Unlock()
}

// EnqueueUnprocessed 压入一个待处理位置。
func (q *PrefetchQueue) EnqueueUnprocessed(location core.RangeInFile) {
	q.mu.Lock()
	q.unprocessedQueue = append(q.unprocessedQueue, location)
	q.mu.Unlock()
}

func (q *PrefetchQueue) dequeueUnprocessed() *core.RangeInFile {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.unprocessedQueue) == 0 {
		return nil
	}
	location := q.unprocessedQueue[0]
	q.unprocessedQueue = q.unprocessedQueue[1:]
	return &location
}

// EnqueueProcessed 压入一个已完成的预取项。
func (q *PrefetchQueue) EnqueueProcessed(item ProcessedItem) {
	q.mu.Lock()
	q.processedQueue = append(q.processedQueue, item)
	q.mu.Unlock()
}

// DequeueProcessed 取出最早完成的预取项。
func (q *PrefetchQueue) DequeueProcessed() *ProcessedItem {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.processedQueue) == 0 {
		return nil
	}
	item := q.processedQueue[0]
	q.processedQueue = q.processedQueue[1:]
	return &item
}

// Process 处理未处理队列，直到队列空、达到预取上限或被中断。
func (q *PrefetchQueue) Process(chainCtx ChainInputContext) {
	for {
		q.mu.Lock()
		done := len(q.unprocessedQueue) == 0 || len(q.processedQueue) >= q.prefetchLimit || q.ctx.Err() != nil
		usingFullFileDiff := q.usingFullFileDiff
		q.mu.Unlock()
		if done {
			return
		}

		location := q.dequeueUnprocessed()
		if location == nil {
			return
		}

		outcome, err := GetNextEditProviderInstance().ProvideInlineCompletionItemsWithChain(q.ctx, chainCtx, *location, usingFullFileDiff)
		if err != nil {
			if q.ctx.Err() == nil {
				fmt.Printf("Error processing item: %v\n", err)
			}
			return
		}
		if outcome == nil {
			continue
		}
		q.EnqueueProcessed(ProcessedItem{Location: *location, Outcome: *outcome})
	}
}

// Abort 中断所有正在进行的预处理并清空队列，然后准备新的取消上下文。
func (q *PrefetchQueue) Abort() {
	q.mu.Lock()
	cancel := q.cancel
	q.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	q.Clear()

	ctx, newCancel := context.WithCancel(context.Background())
	q.mu.Lock()
	q.ctx = ctx
	q.cancel = newCancel
	q.mu.Unlock()
}

// Clear 清空两个队列。
func (q *PrefetchQueue) Clear() {
	q.mu.Lock()
	q.unprocessedQueue = nil
	q.processedQueue = nil
	q.mu.Unlock()
}

// UnprocessedCount 返回未处理队列长度。
func (q *PrefetchQueue) UnprocessedCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.unprocessedQueue)
}

// ProcessedCount 返回已处理队列长度。
func (q *PrefetchQueue) ProcessedCount() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.processedQueue)
}

// PeekProcessed 返回队首的已处理项。
func (q *PrefetchQueue) PeekProcessed() *ProcessedItem {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.processedQueue) == 0 {
		return nil
	}
	item := q.processedQueue[0]
	return &item
}

// PeekThreeProcessed 打印最多前 3 个已处理项的行号（调试用）。
func (q *PrefetchQueue) PeekThreeProcessed() {
	q.mu.Lock()
	defer q.mu.Unlock()
	count := 3
	if len(q.processedQueue) < count {
		count = len(q.processedQueue)
	}
	for index, item := range q.processedQueue[:count] {
		fmt.Printf("Item %d: %d to %d\n", index+1, item.Location.Range.Start.Line, item.Location.Range.End.Line)
	}
}

// SetPrefetchLimit 调整预取上限（保留 TS 拼写 setPreetchLimit 的语义）。
func (q *PrefetchQueue) SetPrefetchLimit(limit int) {
	q.mu.Lock()
	q.prefetchLimit = limit
	q.mu.Unlock()
}
