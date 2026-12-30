// Fetch 缓存：记录 Fetch 工具已读过的页面，分页重读同一页不再走网络。
// 进程内、容量小是有意的：CLI 是一次会话，抓取最多几分钟旧，一次运行的缓存
// 不应替下一次运行作答。
//
// 来源：core/tools/fetchCache.ts
package tools

import (
	"container/list"
	"sync"
	"time"
)

// FetchCacheTTLMs 是缓存条目的有效期（十分钟）。
const FetchCacheTTLMs int64 = 10 * 60_000

// maxFetchEntries 限制条目数，避免遍历多个 URL 的循环把缓存撑大。
const maxFetchEntries = 50

type fetchCacheEntry struct {
	url  string
	text string
	at   int64
}

var (
	fetchCacheMu sync.Mutex
	// 最久未使用的条目在前（对应 JS Map 的插入顺序）。
	fetchCacheOrder = list.New()
	fetchCacheIndex = map[string]*list.Element{}
)

// CachedFetch 返回缓存里的页面文本；未命中或已过期返回空串（对应 TS 的 undefined）。
// now 缺省取当前时间（毫秒）。
func CachedFetch(url string, now ...int64) string {
	current := nowMillis(now)
	fetchCacheMu.Lock()
	defer fetchCacheMu.Unlock()
	element, ok := fetchCacheIndex[url]
	if !ok {
		return ""
	}
	entry := element.Value.(*fetchCacheEntry)
	if current-entry.at >= FetchCacheTTLMs {
		delete(fetchCacheIndex, url)
		fetchCacheOrder.Remove(element)
		return ""
	}
	// 重新插入到队尾，保持最久未使用在前。
	fetchCacheOrder.MoveToBack(element)
	return entry.text
}

// RememberFetch 记录一次成功的抓取；超过上限时丢弃最久未使用的条目。
func RememberFetch(url, text string, now ...int64) {
	current := nowMillis(now)
	fetchCacheMu.Lock()
	defer fetchCacheMu.Unlock()
	if element, ok := fetchCacheIndex[url]; ok {
		element.Value.(*fetchCacheEntry).text = text
		element.Value.(*fetchCacheEntry).at = current
		fetchCacheOrder.MoveToBack(element)
	} else {
		element := fetchCacheOrder.PushBack(&fetchCacheEntry{url: url, text: text, at: current})
		fetchCacheIndex[url] = element
	}
	for fetchCacheOrder.Len() > maxFetchEntries {
		oldest := fetchCacheOrder.Front()
		if oldest == nil {
			break
		}
		entry := oldest.Value.(*fetchCacheEntry)
		delete(fetchCacheIndex, entry.url)
		fetchCacheOrder.Remove(oldest)
	}
}

// ClearFetchCache 清空缓存。
func ClearFetchCache() {
	fetchCacheMu.Lock()
	defer fetchCacheMu.Unlock()
	fetchCacheOrder.Init()
	fetchCacheIndex = map[string]*list.Element{}
}

// nowMillis 取调用方给定的毫秒时间戳；未给出时取当前时间（对应 TS 的 Date.now()）。
func nowMillis(now []int64) int64 {
	if len(now) > 0 {
		return now[0]
	}
	return time.Now().UnixMilli()
}
