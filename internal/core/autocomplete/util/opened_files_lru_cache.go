// 打开文件 LRU 缓存的兼容导入路径：共享实现位于 internal/core/util。
// 来源：core/autocomplete/util/openedFilesLruCache.ts
package util

import coreutil "github.com/linanwanttodo/TNT/internal/core/util"

// OpenedFilesLruCache 是共享 LRU 缓存类型。
type OpenedFilesLruCache = coreutil.OpenedFilesLruCache

// NewOpenedFilesLruCache 创建容量为 maxSize 的缓存。
var NewOpenedFilesLruCache = coreutil.NewOpenedFilesLruCache

// OpenedFilesLruCacheStore 是进程级打开文件缓存（TS 的 openedFilesLruCache）。
var OpenedFilesLruCacheStore = coreutil.OpenedFilesLruCacheStore
