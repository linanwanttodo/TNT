// 自动补全结果 LRU 缓存：内存最近最少使用淘汰 + SQLite 定时/关闭持久化，支持前缀最长匹配。
// 来源：core/autocomplete/util/AutocompleteLruCache.ts
package util

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	_ "modernc.org/sqlite"

	"github.com/linanwanttodo/TNT/internal/core/indexing"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	autocompleteLruDefaultCapacity      = 1000
	autocompleteLruDefaultFlushInterval = 30 * time.Second
)

// 与 TS 静态属性对应，测试可修改。
var (
	autocompleteLruCapacity      = autocompleteLruDefaultCapacity
	autocompleteLruFlushInterval = autocompleteLruDefaultFlushInterval
	autocompleteLruNow           = func() int64 { return time.Now().UnixMilli() }
	logAutocompleteCacheError    = func(err error) {
		coreutil.Logger.Error(fmt.Errorf("Error flushing cache: %w", err))
	}
	flushAutocompleteLru = func(c *AutocompleteLruCache) { c.Flush() }
)

type autocompleteCacheEntry struct {
	Value     string
	Timestamp int64
	// Seq 记录键首次插入的顺序；时间戳相同时按插入顺序淘汰（对应 JS Map 的插入序）。
	Seq uint64
}

type autocompleteCacheRow struct {
	Key       string
	Value     string
	Timestamp int64
}

// autocompleteCacheDB 是缓存持久化所需的最小数据库接口（便于测试替换）。
type autocompleteCacheDB interface {
	Run(query string, args ...any) error
	All(query string, args ...any) ([]autocompleteCacheRow, error)
	Exec(query string, args ...any) error
	Close() error
}

type sqliteAutocompleteCacheDB struct {
	db *sql.DB
}

func (s *sqliteAutocompleteCacheDB) Run(query string, args ...any) error {
	_, err := s.db.Exec(query, args...)
	return err
}

func (s *sqliteAutocompleteCacheDB) Exec(query string, args ...any) error {
	_, err := s.db.Exec(query, args...)
	return err
}

func (s *sqliteAutocompleteCacheDB) All(query string, args ...any) ([]autocompleteCacheRow, error) {
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var result []autocompleteCacheRow
	for rows.Next() {
		var row autocompleteCacheRow
		if err := rows.Scan(&row.Key, &row.Value, &row.Timestamp); err != nil {
			return nil, err
		}
		result = append(result, row)
	}
	return result, rows.Err()
}

func (s *sqliteAutocompleteCacheDB) Close() error {
	return s.db.Close()
}

func openAutocompleteCacheDB() (autocompleteCacheDB, error) {
	dbPath := coreutil.GetTabAutocompleteCacheSqlitePath()
	if dir := filepath.Dir(dbPath); dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, err
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, err
	}
	return &sqliteAutocompleteCacheDB{db: db}, nil
}

// openAutocompleteCacheDBHook 可被测试替换，避免单例测试访问真实 SQLite。
var openAutocompleteCacheDBHook = openAutocompleteCacheDB

// AutocompleteLruCache 是带 SQLite 持久化的前缀-补全缓存。
type AutocompleteLruCache struct {
	mu         sync.Mutex
	db         autocompleteCacheDB
	cache      map[string]autocompleteCacheEntry
	dirty      map[string]struct{}
	nextSeq    uint64
	flushTimer *time.Ticker
	flushDone  chan struct{}
}

// NewAutocompleteLruCache 创建缓存实例（不自动启动定时器或加载数据库）。
func NewAutocompleteLruCache(db autocompleteCacheDB) *AutocompleteLruCache {
	return &AutocompleteLruCache{
		db:    db,
		cache: map[string]autocompleteCacheEntry{},
		dirty: map[string]struct{}{},
	}
}

var (
	autocompleteLruSingletonMu sync.Mutex
	autocompleteLruInstance    *AutocompleteLruCache
)

// GetAutocompleteLruCache 返回进程级单例；首次调用打开 SQLite、建表并加载现有条目。
func GetAutocompleteLruCache() (*AutocompleteLruCache, error) {
	autocompleteLruSingletonMu.Lock()
	defer autocompleteLruSingletonMu.Unlock()
	if autocompleteLruInstance != nil {
		return autocompleteLruInstance, nil
	}

	db, err := openAutocompleteCacheDBHook()
	if err != nil {
		return nil, err
	}
	if err := db.Exec("PRAGMA busy_timeout = 3000;"); err != nil {
		return nil, err
	}
	if err := db.Run(`CREATE TABLE IF NOT EXISTS cache (
            key TEXT PRIMARY KEY,
            value TEXT NOT NULL,
            timestamp INTEGER NOT NULL
        )`); err != nil {
		return nil, err
	}

	instance := NewAutocompleteLruCache(db)
	if err := instance.loadFromDb(); err != nil {
		return nil, err
	}
	instance.startFlushTimer()
	autocompleteLruInstance = instance
	return instance, nil
}

// loadFromDb 把 SQLite 中的全部条目加载进内存。
func (c *AutocompleteLruCache) loadFromDb() error {
	rows, err := c.db.All("SELECT key, value, timestamp FROM cache")
	if err != nil {
		return err
	}
	for _, row := range rows {
		c.cache[row.Key] = autocompleteCacheEntry{Value: row.Value, Timestamp: row.Timestamp}
	}
	return nil
}

// startFlushTimer 启动周期性刷盘。
func (c *AutocompleteLruCache) startFlushTimer() {
	ticker := time.NewTicker(autocompleteLruFlushInterval)
	done := make(chan struct{})
	c.mu.Lock()
	c.flushTimer = ticker
	c.flushDone = done
	c.mu.Unlock()

	go func() {
		for {
			select {
			case <-ticker.C:
				flushAutocompleteLru(c)
			case <-done:
				return
			}
		}
	}()
}

// Get 按最长匹配前缀查找补全，返回去掉已匹配前缀后的剩余部分；ok=false 表示未命中。
func (c *AutocompleteLruCache) Get(prefix string) (string, bool) {
	truncatedPrefix := indexing.TruncateSqliteLikePattern(prefix)

	c.mu.Lock()
	defer c.mu.Unlock()

	bestKey := ""
	bestEntry := autocompleteCacheEntry{}
	hasBest := false
	for key, entry := range c.cache {
		if len(truncatedPrefix) >= len(key) && truncatedPrefix[:len(key)] == key {
			if !hasBest || len(key) > len(bestKey) {
				bestKey = key
				bestEntry = entry
				hasBest = true
			}
		}
	}

	if hasBest {
		remaining := truncatedPrefix[len(bestKey):]
		if len(bestEntry.Value) >= len(remaining) && bestEntry.Value[:len(remaining)] == remaining {
			bestEntry.Timestamp = autocompleteLruNow()
			c.cache[bestKey] = bestEntry
			c.dirty[bestKey] = struct{}{}
			return bestEntry.Value[len(remaining):], true
		}
	}
	return "", false
}

// Put 写入前缀到补全的映射；超过容量时淘汰时间戳最旧的条目。
func (c *AutocompleteLruCache) Put(prefix string, completion string) {
	c.mu.Lock()
	defer c.mu.Unlock()

	truncatedPrefix := indexing.TruncateSqliteLikePattern(prefix)
	seq := c.nextSeq
	if existing, ok := c.cache[truncatedPrefix]; ok {
		seq = existing.Seq
	} else {
		c.nextSeq++
		seq = c.nextSeq
	}
	c.cache[truncatedPrefix] = autocompleteCacheEntry{
		Value:     completion,
		Timestamp: autocompleteLruNow(),
		Seq:       seq,
	}
	c.dirty[truncatedPrefix] = struct{}{}

	if len(c.cache) > autocompleteLruCapacity {
		oldestKey := ""
		oldestTime := int64(0)
		oldestSeq := uint64(0)
		hasOldest := false
		for key, entry := range c.cache {
			if !hasOldest || entry.Timestamp < oldestTime || (entry.Timestamp == oldestTime && entry.Seq < oldestSeq) {
				oldestKey = key
				oldestTime = entry.Timestamp
				oldestSeq = entry.Seq
				hasOldest = true
			}
		}
		if hasOldest {
			delete(c.cache, oldestKey)
			c.dirty[oldestKey] = struct{}{}
		}
	}
}

// Flush 在单个事务中把脏条目 upsert、被淘汰条目 delete 到 SQLite。
func (c *AutocompleteLruCache) Flush() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.dirty) == 0 {
		return
	}
	dirtyKeys := make([]string, 0, len(c.dirty))
	for key := range c.dirty {
		dirtyKeys = append(dirtyKeys, key)
	}
	c.dirty = map[string]struct{}{}

	if err := c.db.Run("BEGIN TRANSACTION"); err != nil {
		_ = c.db.Run("ROLLBACK")
		logAutocompleteCacheError(err)
		return
	}

	for _, key := range dirtyKeys {
		entry, ok := c.cache[key]
		if ok {
			if err := c.db.Run(
				`INSERT INTO cache (key, value, timestamp) VALUES (?, ?, ?)
             ON CONFLICT(key) DO UPDATE SET value = ?, timestamp = ?`,
				key, entry.Value, entry.Timestamp, entry.Value, entry.Timestamp,
			); err != nil {
				_ = c.db.Run("ROLLBACK")
				logAutocompleteCacheError(err)
				return
			}
		} else {
			if err := c.db.Run("DELETE FROM cache WHERE key = ?", key); err != nil {
				_ = c.db.Run("ROLLBACK")
				logAutocompleteCacheError(err)
				return
			}
		}
	}

	if err := c.db.Run("COMMIT"); err != nil {
		_ = c.db.Run("ROLLBACK")
		logAutocompleteCacheError(err)
	}
}

// Close 停掉定时刷盘、刷出剩余改动、关闭数据库并清空单例。
func (c *AutocompleteLruCache) Close() error {
	c.mu.Lock()
	if c.flushTimer != nil {
		c.flushTimer.Stop()
		c.flushTimer = nil
	}
	done := c.flushDone
	c.flushDone = nil
	c.mu.Unlock()
	if done != nil {
		close(done)
	}
	c.Flush()
	err := c.db.Close()

	autocompleteLruSingletonMu.Lock()
	if autocompleteLruInstance == c {
		autocompleteLruInstance = nil
	}
	autocompleteLruSingletonMu.Unlock()
	return err
}
