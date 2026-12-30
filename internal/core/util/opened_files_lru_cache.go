// 打开文件 LRU 缓存：记录 IDE 中当前打开的文件（按查看顺序），最多 20 个。
//
// 来源：core/util/openedFilesLruCache.ts
package util

import (
	"container/list"
	"sync"
)

// maxOpenContextFiles 是缓存文件数量上限。
const maxOpenContextFiles = 20

// openedFilesLruEntry 是 LRU 节点。
type openedFilesLruEntry struct {
	key   string
	value string
}

// OpenedFilesLruCache 是容量固定的字符串 LRU 缓存（对应 quick-lru 的用法）。
type OpenedFilesLruCache struct {
	mu      sync.Mutex
	maxSize int
	order   *list.List
	entries map[string]*list.Element
}

// NewOpenedFilesLruCache 创建容量为 maxSize 的缓存。
func NewOpenedFilesLruCache(maxSize int) *OpenedFilesLruCache {
	return &OpenedFilesLruCache{
		maxSize: maxSize,
		order:   list.New(),
		entries: make(map[string]*list.Element),
	}
}

// Set 写入或更新条目，并把该条目标为最近使用；超限时淘汰最久未用条目。
func (c *OpenedFilesLruCache) Set(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		element.Value.(*openedFilesLruEntry).value = value
		c.order.MoveToBack(element)
		return
	}
	element := c.order.PushBack(&openedFilesLruEntry{key: key, value: value})
	c.entries[key] = element
	for c.order.Len() > c.maxSize {
		oldest := c.order.Front()
		if oldest == nil {
			break
		}
		c.order.Remove(oldest)
		delete(c.entries, oldest.Value.(*openedFilesLruEntry).key)
	}
}

// Get 读取条目并把它标为最近使用。
func (c *OpenedFilesLruCache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		c.order.MoveToBack(element)
		return element.Value.(*openedFilesLruEntry).value, true
	}
	return "", false
}

// Has 报告 key 是否存在（不改变顺序）。
func (c *OpenedFilesLruCache) Has(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.entries[key]
	return ok
}

// Delete 删除条目。
func (c *OpenedFilesLruCache) Delete(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		c.order.Remove(element)
		delete(c.entries, key)
	}
}

// Keys 按最旧到最新顺序返回全部 key。
func (c *OpenedFilesLruCache) Keys() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	keys := make([]string, 0, c.order.Len())
	for element := c.order.Front(); element != nil; element = element.Next() {
		keys = append(keys, element.Value.(*openedFilesLruEntry).key)
	}
	return keys
}

// EntriesDescending 按最新到最旧顺序返回 [key, value] 对，对应 quick-lru 的 entriesDescending。
func (c *OpenedFilesLruCache) EntriesDescending() [][2]string {
	c.mu.Lock()
	defer c.mu.Unlock()
	entries := make([][2]string, 0, c.order.Len())
	for element := c.order.Back(); element != nil; element = element.Prev() {
		entry := element.Value.(*openedFilesLruEntry)
		entries = append(entries, [2]string{entry.key, entry.value})
	}
	return entries
}

// Len 返回当前条目数。
func (c *OpenedFilesLruCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.order.Len()
}

// OpenedFilesLruCacheStore 是进程级打开文件缓存（TS 导出的 openedFilesLruCache）。
var OpenedFilesLruCacheStore = NewOpenedFilesLruCache(maxOpenContextFiles)

// PrevFilepaths 记录上一次打开文件列表，供 core.ts 处理缓存删除。
var PrevFilepaths = struct {
	Filepaths []string
}{}
