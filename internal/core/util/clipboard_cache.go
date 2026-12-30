// 剪贴板图片/文本的有界缓存（最多 30 条），按最近添加顺序保存。
//
// 来源：core/util/clipboardCache.ts
package util

import "sync"

const clipboardCacheMaxSize = 30

// ClipboardCacheItem 是缓存中的一条记录。
type ClipboardCacheItem struct {
	ID      string
	Content string
}

// ClipboardCache 保存最近的剪贴板内容；同内容已在缓存时不重复保存。
type ClipboardCache struct {
	mu      sync.Mutex
	cache   map[string]string
	order   []string
	byValue map[string]string
}

// NewClipboardCache 创建空缓存。
func NewClipboardCache() *ClipboardCache {
	return &ClipboardCache{
		cache:   make(map[string]string),
		byValue: make(map[string]string),
	}
}

// Add 添加一条内容；内容为空或与已有内容重复时返回 false。
// 重复内容会删掉原记录（与 TS 一致，不会把它换到新 id 下）。
func (c *ClipboardCache) Add(id, content string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if content == "" {
		return false
	}
	if existingID, ok := c.byValue[content]; ok {
		delete(c.cache, existingID)
		delete(c.byValue, content)
		for i, itemID := range c.order {
			if itemID == existingID {
				c.order = append(c.order[:i], c.order[i+1:]...)
				break
			}
		}
		return false
	}

	if len(c.order) >= clipboardCacheMaxSize {
		oldest := c.order[len(c.order)-1]
		c.order = c.order[:len(c.order)-1]
		if content, ok := c.cache[oldest]; ok {
			delete(c.byValue, content)
		}
		delete(c.cache, oldest)
	}

	c.cache[id] = content
	c.byValue[content] = id
	c.order = append([]string{id}, c.order...)
	return true
}

// GetNItems 返回最近的前 count 条记录。
func (c *ClipboardCache) GetNItems(count int) []ClipboardCacheItem {
	c.mu.Lock()
	defer c.mu.Unlock()
	if count > len(c.order) {
		count = len(c.order)
	}
	if count < 0 {
		count = 0
	}
	items := make([]ClipboardCacheItem, 0, count)
	for _, id := range c.order[:count] {
		items = append(items, ClipboardCacheItem{ID: id, Content: c.cache[id]})
	}
	return items
}

// Get 读取指定 id 的内容。
func (c *ClipboardCache) Get(id string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	content, ok := c.cache[id]
	return content, ok
}

// Select 把指定 id 移到最前（最近使用）。
func (c *ClipboardCache) Select(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, itemID := range c.order {
		if itemID == id {
			c.order = append(c.order[:i], c.order[i+1:]...)
			c.order = append([]string{id}, c.order...)
			return
		}
	}
}

// Clear 清空缓存。
func (c *ClipboardCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cache = make(map[string]string)
	c.byValue = make(map[string]string)
	c.order = nil
}

// ClipboardCacheStore 是进程级共享缓存（TS 导出 clipboardCache）。
var ClipboardCacheStore = NewClipboardCache()
