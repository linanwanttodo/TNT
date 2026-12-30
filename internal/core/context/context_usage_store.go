// 按会话 id 保存最近一次请求的上下文拆分，所有界面读同一份记录。
//
// 来源：core/context/contextUsageStore.ts
package context

import (
	"container/list"
	"sync"
)

const maxContextSnapshots = 64

var (
	contextUsageMu   sync.Mutex
	contextSnapshots = map[string]ContextUsage{}
	contextUsageLRU  = list.New()
)

// RecordContextUsage 记录某会话的最近请求报告；容量满时淘汰最久未读的会话。
func RecordContextUsage(key *string, input ContextUsageInput) ContextUsage {
	usage := BuildContextUsage(input)
	if key == nil || *key == "" {
		return usage
	}
	contextUsageMu.Lock()
	defer contextUsageMu.Unlock()
	if element, ok := contextSnapshots[*key]; ok {
		contextSnapshots[*key] = usage
		_ = element
		// 重新插入受触达的 key，保证淘汰的是最久未读的会话。
		for e := contextUsageLRU.Front(); e != nil; e = e.Next() {
			if e.Value.(string) == *key {
				contextUsageLRU.MoveToBack(e)
				break
			}
		}
		return usage
	}
	if len(contextSnapshots) >= maxContextSnapshots {
		if oldest := contextUsageLRU.Front(); oldest != nil {
			contextUsageLRU.Remove(oldest)
			delete(contextSnapshots, oldest.Value.(string))
		}
	}
	contextSnapshots[*key] = usage
	contextUsageLRU.PushBack(*key)
	return usage
}

// GetContextUsage 读取某会话的最近请求报告，并标记为最近读取。
func GetContextUsage(key *string) *ContextUsage {
	if key == nil || *key == "" {
		return nil
	}
	contextUsageMu.Lock()
	defer contextUsageMu.Unlock()
	usage, ok := contextSnapshots[*key]
	if !ok {
		return nil
	}
	for e := contextUsageLRU.Front(); e != nil; e = e.Next() {
		if e.Value.(string) == *key {
			contextUsageLRU.MoveToBack(e)
			break
		}
	}
	copied := usage
	return &copied
}

// ClearContextUsage 清空所有会话快照。
func ClearContextUsage() {
	contextUsageMu.Lock()
	defer contextUsageMu.Unlock()
	contextSnapshots = map[string]ContextUsage{}
	contextUsageLRU.Init()
}
