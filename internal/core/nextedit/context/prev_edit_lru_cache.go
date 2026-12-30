// 文件用途：最近编辑（带 unified diff）的 LRU 缓存，固定保留最近 5 次编辑。
// 来源：core/nextEdit/context/prevEditLruCache.ts
package context

import (
	"math/rand"
	"strconv"
	"sync"
)

// PrevEdit 是一次编辑的摘要。
type PrevEdit struct {
	Unidiff      string `json:"unidiff"`
	FileUri      string `json:"fileUri"`
	WorkspaceUri string `json:"workspaceUri"`
	Timestamp    int64  `json:"timestamp"`
}

// maxPrevEdits 是缓存容量（与 TS 的 maxPrevEdits 一致）。
const maxPrevEdits = 5

type prevEditEntry struct {
	key  string
	edit PrevEdit
}

// PrevEditLruCache 是按最近使用顺序维护的固定容量缓存（等价 quick-lru）。
type PrevEditLruCache struct {
	mu      sync.Mutex
	maxSize int
	// entries 按最近使用在前排列（下标 0 最新）。
	entries []prevEditEntry
}

// NewPrevEditLruCache 创建容量为 maxSize 的缓存。
func NewPrevEditLruCache(maxSize int) *PrevEditLruCache {
	return &PrevEditLruCache{maxSize: maxSize}
}

// Set 写入或刷新 key，并把该条移到最前；超出容量时淘汰最旧的一条。
func (c *PrevEditLruCache) Set(key string, edit PrevEdit) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for i, entry := range c.entries {
		if entry.key == key {
			c.entries = append(c.entries[:i], c.entries[i+1:]...)
			break
		}
	}
	c.entries = append([]prevEditEntry{{key: key, edit: edit}}, c.entries...)
	if len(c.entries) > c.maxSize {
		c.entries = c.entries[:c.maxSize]
	}
}

// EntriesDescending 按从新到旧的顺序返回缓存里的编辑。
func (c *PrevEditLruCache) EntriesDescending() []PrevEdit {
	c.mu.Lock()
	defer c.mu.Unlock()
	edits := make([]PrevEdit, 0, len(c.entries))
	for _, entry := range c.entries {
		edits = append(edits, entry.edit)
	}
	return edits
}

// Clear 清空缓存。
func (c *PrevEditLruCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries = nil
}

// PrevEditCache 是全局单例缓存（对应 TS 的 prevEditLruCache）。
var PrevEditCache = NewPrevEditLruCache(maxPrevEdits)

// SetPrevEdit 以 fileUri:timestamp:随机后缀 为 key 写入一次编辑。
func SetPrevEdit(edit PrevEdit) {
	key := edit.FileUri + ":" + strconv.FormatInt(edit.Timestamp, 10) + ":" + randomSuffix()
	PrevEditCache.Set(key, edit)
}

// GetPrevEditsDescending 返回最近的编辑（最新在前）。
func GetPrevEditsDescending() []PrevEdit {
	edits := PrevEditCache.EntriesDescending()
	if len(edits) > maxPrevEdits {
		edits = edits[:maxPrevEdits]
	}
	return edits
}

// randomSuffix 对应 Math.random().toString(36).substring(2, 8)：6 位 base36 随机串。
func randomSuffix() string {
	const chars = "0123456789abcdefghijklmnopqrstuvwxyz"
	buf := make([]byte, 6)
	for i := range buf {
		buf[i] = chars[rand.Intn(len(chars))]
	}
	return string(buf)
}
