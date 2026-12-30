// 预计算 LRU 缓存：按需计算值并缓存最近使用的 N 个 key。
//
// 来源：core/util/LruCache.ts
package util

import (
	"container/list"
	"sync"
)

type lruEntry[V any] struct {
	key   string
	value V
}

// PrecalculatedLruCache 是容量为 N 的 LRU 缓存，值通过回调预计算。
type PrecalculatedLruCache[V any] struct {
	mu             sync.Mutex
	calculateValue func(key string) (*V, error)
	n              int
	order          *list.List
	entries        map[string]*list.Element
}

// NewPrecalculatedLruCache 创建缓存；calculateValue 返回 nil 表示不缓存该 key。
func NewPrecalculatedLruCache[V any](calculateValue func(key string) (*V, error), n int) *PrecalculatedLruCache[V] {
	return &PrecalculatedLruCache[V]{
		calculateValue: calculateValue,
		n:              n,
		order:          list.New(),
		entries:        make(map[string]*list.Element),
	}
}

// InitKey 确保 key 已缓存：未命中就计算，命中则把它标记为最近使用。
// 计算错误原样返回且不缓存；持有锁计算可避免同 key 并发重复计算。
func (c *PrecalculatedLruCache[V]) InitKey(key string) error {
	c.mu.Lock()
	defer c.mu.Unlock()

	if element, ok := c.entries[key]; ok {
		c.order.MoveToBack(element)
		return nil
	}
	value, err := c.calculateValue(key)
	if err != nil {
		return err
	}
	if value == nil {
		return nil
	}
	c.entries[key] = c.order.PushBack(lruEntry[V]{key: key, value: *value})
	if c.order.Len() > c.n {
		if oldest := c.order.Front(); oldest != nil {
			c.order.Remove(oldest)
			delete(c.entries, oldest.Value.(lruEntry[V]).key)
		}
	}
	return nil
}

// Get 读取已缓存的值，不会改变 LRU 顺序（与 TS 一致，只有 InitKey 会触达顺序）。
func (c *PrecalculatedLruCache[V]) Get(key string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if element, ok := c.entries[key]; ok {
		return element.Value.(lruEntry[V]).value, true
	}
	var zero V
	return zero, false
}
