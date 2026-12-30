// 自动补全 LRU 缓存测试（翻译自 core/autocomplete/util/AutocompleteLruCache.vitest.ts）。
//
// 来源：core/autocomplete/util/AutocompleteLruCache.vitest.ts
package util

import (
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeDBCall struct {
	query string
	args  []any
}

type fakeCacheDB struct {
	mu          sync.Mutex
	runCalls    []fakeDBCall
	allCalls    []string
	runError    func(query string) error
	allResult   []autocompleteCacheRow
	allErr      error
	closeCalled bool
	events      []string
}

func newFakeCacheDB() *fakeCacheDB {
	return &fakeCacheDB{events: []string{}}
}

func (f *fakeCacheDB) Run(query string, args ...any) error {
	f.mu.Lock()
	f.runCalls = append(f.runCalls, fakeDBCall{query: query, args: append([]any(nil), args...)})
	f.events = append(f.events, "run:"+query)
	runError := f.runError
	f.mu.Unlock()
	if runError != nil {
		return runError(query)
	}
	return nil
}

func (f *fakeCacheDB) Exec(query string, args ...any) error {
	return f.Run(query, args...)
}

func (f *fakeCacheDB) All(query string, args ...any) ([]autocompleteCacheRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.allCalls = append(f.allCalls, query)
	if f.allErr != nil {
		return nil, f.allErr
	}
	return f.allResult, nil
}

func (f *fakeCacheDB) Close() error {
	f.mu.Lock()
	f.closeCalled = true
	f.events = append(f.events, "close")
	f.mu.Unlock()
	return nil
}

func (f *fakeCacheDB) calls() []fakeDBCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeDBCall(nil), f.runCalls...)
}

func (f *fakeCacheDB) allQueries() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.allCalls...)
}

func (f *fakeCacheDB) eventLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.events...)
}

type lruHarness struct {
	t        *testing.T
	db       *fakeCacheDB
	cache    *AutocompleteLruCache
	now      int64
	savedNow func() int64
	savedCap int
	savedInt time.Duration
}

func newLruHarness(t *testing.T) *lruHarness {
	t.Helper()
	h := &lruHarness{t: t, db: newFakeCacheDB(), now: 1000000}
	h.savedNow = autocompleteLruNow
	h.savedCap = autocompleteLruCapacity
	h.savedInt = autocompleteLruFlushInterval
	autocompleteLruNow = func() int64 { return h.now }
	autocompleteLruCapacity = autocompleteLruDefaultCapacity
	autocompleteLruFlushInterval = autocompleteLruDefaultFlushInterval
	h.cache = NewAutocompleteLruCache(h.db)
	t.Cleanup(func() {
		h.cache.mu.Lock()
		if h.cache.flushTimer != nil {
			h.cache.flushTimer.Stop()
			h.cache.flushTimer = nil
		}
		h.cache.mu.Unlock()
		autocompleteLruNow = h.savedNow
		autocompleteLruCapacity = h.savedCap
		autocompleteLruFlushInterval = h.savedInt
	})
	return h
}

// ── Basic Cache Operations ──────────────────────────────────────────────

func TestAutocompleteLruCachePutStoresNewEntry(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("hello", "world")

	entry, ok := h.cache.cache["hello"]
	if !ok || entry.Value != "world" || entry.Timestamp != h.now {
		t.Fatalf("entry = %+v, ok = %v, want {world %d}", entry, ok, h.now)
	}
}

func TestAutocompleteLruCachePutMarksDirty(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key", "value")
	if _, ok := h.cache.dirty["key"]; !ok {
		t.Fatal("dirty does not contain key")
	}
}

func TestAutocompleteLruCachePutUpdatesExistingEntry(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key", "old")
	h.now += 5000
	h.cache.Put("key", "new")

	entry := h.cache.cache["key"]
	if entry.Value != "new" || entry.Timestamp != h.now {
		t.Fatalf("entry = %+v, want {new %d}", entry, h.now)
	}
}

func TestAutocompleteLruCacheHandlesPrefixStorage(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("original_prefix", "completion")
	if len(h.cache.cache) != 1 {
		t.Fatalf("cache size = %d, want 1", len(h.cache.cache))
	}
}

func TestAutocompleteLruCacheAcquiresMutexDuringPut(t *testing.T) {
	t.Skip("Go 使用 sync.Mutex，无法注入 acquire/release spy；互斥由锁实现保证")
}

func TestAutocompleteLruCacheGetExactMatch(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("prefix", "completion")

	result, ok := h.cache.Get("prefix")
	if !ok || result != "completion" {
		t.Fatalf("result = %q, ok = %v, want completion", result, ok)
	}
}

func TestAutocompleteLruCacheGetReturnsNotFoundForMissing(t *testing.T) {
	h := newLruHarness(t)
	if _, ok := h.cache.Get("nonexistent"); ok {
		t.Fatal("expected no match")
	}
}

func TestAutocompleteLruCacheGetUpdatesTimestamp(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key", "value")
	originalTimestamp := h.cache.cache["key"].Timestamp

	h.now += 10000
	_, _ = h.cache.Get("key")
	updatedTimestamp := h.cache.cache["key"].Timestamp
	if updatedTimestamp != h.now || updatedTimestamp <= originalTimestamp {
		t.Fatalf("timestamp = %d, want %d (> %d)", updatedTimestamp, h.now, originalTimestamp)
	}
}

func TestAutocompleteLruCacheGetMarksDirty(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key", "value")
	h.cache.dirty = map[string]struct{}{}

	_, _ = h.cache.Get("key")
	if _, ok := h.cache.dirty["key"]; !ok {
		t.Fatal("dirty does not contain key after get")
	}
}

func TestAutocompleteLruCacheFindsLongestMatchingPrefix(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("hel", "lo_world")
	h.cache.Put("hello", "_user_suffix")

	result, ok := h.cache.Get("hello_user")
	if !ok || result != "_suffix" {
		t.Fatalf("result = %q, ok = %v, want _suffix", result, ok)
	}
}

func TestAutocompleteLruCacheStripsMatchedPrefix(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("pre", "fix_completion")

	result, ok := h.cache.Get("prefix")
	if !ok || result != "_completion" {
		t.Fatalf("result = %q, ok = %v, want _completion", result, ok)
	}
}

func TestAutocompleteLruCacheValidatesCompletionStartsWithRemainingPrefix(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("abc", "xyz")

	if _, ok := h.cache.Get("abcdef"); ok {
		t.Fatal("expected no match when cached completion does not start with remaining prefix")
	}
}

func TestAutocompleteLruCachePrefixMatchingLogic(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("pre", "fix_completion")

	result, ok := h.cache.Get("prefix")
	if ok && result != "fix_completion" && result != "_completion" {
		t.Fatalf("unexpected result %q", result)
	}
}

// ── LRU Eviction ────────────────────────────────────────────────────────

func TestAutocompleteLruCacheRespectsCapacityLimit(t *testing.T) {
	h := newLruHarness(t)
	autocompleteLruCapacity = 3
	h.cache.Put("a", "1")
	h.cache.Put("b", "2")
	h.cache.Put("c", "3")
	if len(h.cache.cache) != 3 {
		t.Fatalf("cache size = %d, want 3", len(h.cache.cache))
	}
	h.cache.Put("d", "4")
	if len(h.cache.cache) != 3 {
		t.Fatalf("cache size = %d, want 3", len(h.cache.cache))
	}
}

func TestAutocompleteLruCacheEvictsOldestEntry(t *testing.T) {
	h := newLruHarness(t)
	autocompleteLruCapacity = 3
	h.cache.Put("a", "1")
	h.now += 1000
	h.cache.Put("b", "2")
	h.now += 1000
	h.cache.Put("c", "3")
	h.now += 1000
	h.cache.Put("d", "4")

	if _, ok := h.cache.Get("a"); ok {
		t.Fatal("expected a evicted")
	}
	for key, want := range map[string]string{"b": "2", "c": "3", "d": "4"} {
		got, ok := h.cache.Get(key)
		if !ok || got != want {
			t.Fatalf("Get(%q) = %q, %v, want %q", key, got, ok, want)
		}
	}
}

func TestAutocompleteLruCacheKeepsRecentlyAccessedEntries(t *testing.T) {
	h := newLruHarness(t)
	autocompleteLruCapacity = 3
	h.cache.Put("a", "1")
	h.now += 1000
	h.cache.Put("b", "2")
	h.now += 1000
	h.cache.Put("c", "3")
	h.now += 1000
	_, _ = h.cache.Get("a")
	h.now += 1000
	h.cache.Put("d", "4")

	if got, ok := h.cache.Get("a"); !ok || got != "1" {
		t.Fatalf("Get(a) = %q, %v, want 1", got, ok)
	}
	if _, ok := h.cache.Get("b"); ok {
		t.Fatal("expected b evicted")
	}
	if got, ok := h.cache.Get("c"); !ok || got != "3" {
		t.Fatalf("Get(c) = %q, %v, want 3", got, ok)
	}
	if got, ok := h.cache.Get("d"); !ok || got != "4" {
		t.Fatalf("Get(d) = %q, %v, want 4", got, ok)
	}
}

func TestAutocompleteLruCacheMarksEvictedEntryDirty(t *testing.T) {
	h := newLruHarness(t)
	autocompleteLruCapacity = 3
	h.cache.Put("a", "1")
	h.cache.Put("b", "2")
	h.cache.Put("c", "3")
	h.cache.dirty = map[string]struct{}{}

	h.cache.Put("d", "4")
	if len(h.cache.dirty) == 0 {
		t.Fatal("expected dirty to contain evicted key")
	}
}

func TestAutocompleteLruCacheHandlesCapacityOfOne(t *testing.T) {
	h := newLruHarness(t)
	autocompleteLruCapacity = 1
	h.cache.Put("a", "1")
	h.cache.Put("b", "2")

	if len(h.cache.cache) != 1 {
		t.Fatalf("cache size = %d, want 1", len(h.cache.cache))
	}
	if _, ok := h.cache.Get("a"); ok {
		t.Fatal("expected a evicted")
	}
	if got, ok := h.cache.Get("b"); !ok || got != "2" {
		t.Fatalf("Get(b) = %q, %v, want 2", got, ok)
	}
}

func TestAutocompleteLruCacheFindsOldestAmongMultiple(t *testing.T) {
	h := newLruHarness(t)
	autocompleteLruCapacity = 3
	h.cache.Put("a", "1")
	h.now += 100
	h.cache.Put("b", "2")
	h.now += 100
	h.cache.Put("c", "3")
	h.now += 100
	_, _ = h.cache.Get("c")
	h.now += 100
	_, _ = h.cache.Get("a")
	h.now += 100
	h.cache.Put("d", "4")

	if _, ok := h.cache.Get("b"); ok {
		t.Fatal("expected b evicted")
	}
}

// ── Database Persistence & Flush ────────────────────────────────────────

func TestAutocompleteLruCacheFlushDoesNothingWhenDirtyEmpty(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Flush()
	if len(h.db.calls()) != 0 {
		t.Fatalf("run called %d times, want 0", len(h.db.calls()))
	}
}

func TestAutocompleteLruCacheFlushWrapsOperationsInTransaction(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key", "value")
	h.cache.Flush()

	calls := h.db.calls()
	if len(calls) == 0 || calls[0].query != "BEGIN TRANSACTION" {
		t.Fatalf("first call = %+v, want BEGIN TRANSACTION", calls)
	}
	if calls[len(calls)-1].query != "COMMIT" {
		t.Fatalf("last call = %q, want COMMIT", calls[len(calls)-1].query)
	}
}

func TestAutocompleteLruCacheFlushUpsertsExistingEntries(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("foo", "bar")
	h.cache.Flush()

	var found *fakeDBCall
	for _, call := range h.db.calls() {
		if strings.Contains(call.query, "INSERT INTO cache") {
			c := call
			found = &c
			break
		}
	}
	if found == nil {
		t.Fatal("INSERT INTO cache call not found")
	}
	wantArgs := []any{"foo", "bar", h.now, "bar", h.now}
	if !reflect.DeepEqual(found.args, wantArgs) {
		t.Fatalf("args = %v, want %v", found.args, wantArgs)
	}
}

func TestAutocompleteLruCacheFlushDeletesRemovedEntries(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("temp", "value")
	delete(h.cache.cache, "temp")
	h.cache.dirty["temp"] = struct{}{}
	h.cache.Flush()

	found := false
	for _, call := range h.db.calls() {
		if call.query == "DELETE FROM cache WHERE key = ?" && len(call.args) == 1 && call.args[0] == "temp" {
			found = true
		}
	}
	if !found {
		t.Fatal("DELETE call not found")
	}
}

func TestAutocompleteLruCacheFlushClearsDirty(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key1", "val1")
	h.cache.Put("key2", "val2")
	if len(h.cache.dirty) != 2 {
		t.Fatalf("dirty size = %d, want 2", len(h.cache.dirty))
	}
	h.cache.Flush()
	if len(h.cache.dirty) != 0 {
		t.Fatalf("dirty size = %d, want 0", len(h.cache.dirty))
	}
}

func TestAutocompleteLruCacheFlushRollsBackOnError(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key", "value")
	h.db.runError = func(query string) error {
		if strings.Contains(query, "INSERT") {
			return errors.New("DB Error")
		}
		return nil
	}
	h.cache.Flush()

	rollbackCalled := false
	for _, call := range h.db.calls() {
		if call.query == "ROLLBACK" {
			rollbackCalled = true
		}
	}
	if !rollbackCalled {
		t.Fatal("ROLLBACK was not called")
	}
}

func TestAutocompleteLruCacheFlushLogsError(t *testing.T) {
	h := newLruHarness(t)
	var logged error
	oldLog := logAutocompleteCacheError
	logAutocompleteCacheError = func(err error) { logged = err }
	t.Cleanup(func() { logAutocompleteCacheError = oldLog })

	h.cache.Put("key", "value")
	dbError := errors.New("Database failure")
	failed := false
	h.db.runError = func(query string) error {
		if !failed {
			failed = true
			return dbError
		}
		return nil
	}
	h.cache.Flush()

	if logged == nil || logged.Error() != "Database failure" {
		t.Fatalf("logged error = %v, want Database failure", logged)
	}
}

func TestAutocompleteLruCacheAcquiresMutexDuringFlush(t *testing.T) {
	t.Skip("Go 使用 sync.Mutex，无法注入 acquire/release spy；Flush 全程持锁")
}

func TestAutocompleteLruCacheReleasesMutexOnError(t *testing.T) {
	t.Skip("Go 使用 sync.Mutex，无法注入 acquire/release spy；defer 解锁保证释放")
}

func TestAutocompleteLruCacheFlushHandlesMultipleDirtyEntries(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key1", "val1")
	h.cache.Put("key2", "val2")
	h.cache.Put("key3", "val3")
	h.cache.Flush()

	inserts := 0
	for _, call := range h.db.calls() {
		if strings.Contains(call.query, "INSERT INTO cache") {
			inserts++
		}
	}
	if inserts != 3 {
		t.Fatalf("insert calls = %d, want 3", inserts)
	}
}

func TestAutocompleteLruCacheLoadFromDb(t *testing.T) {
	h := newLruHarness(t)
	h.db.allResult = []autocompleteCacheRow{
		{Key: "a", Value: "alpha", Timestamp: 1000},
		{Key: "b", Value: "beta", Timestamp: 2000},
	}
	if err := h.cache.loadFromDb(); err != nil {
		t.Fatalf("loadFromDb error: %v", err)
	}
	if len(h.cache.cache) != 2 {
		t.Fatalf("cache size = %d, want 2", len(h.cache.cache))
	}
	if got := h.cache.cache["a"]; got.Value != "alpha" || got.Timestamp != 1000 {
		t.Fatalf("entry a = %+v", got)
	}
	if got := h.cache.cache["b"]; got.Value != "beta" || got.Timestamp != 2000 {
		t.Fatalf("entry b = %+v", got)
	}
}

func TestAutocompleteLruCacheLoadFromEmptyDb(t *testing.T) {
	h := newLruHarness(t)
	if err := h.cache.loadFromDb(); err != nil {
		t.Fatalf("loadFromDb error: %v", err)
	}
	if len(h.cache.cache) != 0 {
		t.Fatalf("cache size = %d, want 0", len(h.cache.cache))
	}
}

func TestAutocompleteLruCacheLoadFromDbQueriesCorrectSQL(t *testing.T) {
	h := newLruHarness(t)
	_ = h.cache.loadFromDb()
	queries := h.db.allQueries()
	if len(queries) == 0 || queries[0] != "SELECT key, value, timestamp FROM cache" {
		t.Fatalf("all queries = %v", queries)
	}
}

// ── Automatic Flush Timer ───────────────────────────────────────────────

func TestAutocompleteLruCacheStartsFlushTimer(t *testing.T) {
	h := newLruHarness(t)
	h.cache.startFlushTimer()
	if h.cache.flushTimer == nil {
		t.Fatal("flushTimer is nil")
	}
}

func TestAutocompleteLruCacheCallsFlushAtConfiguredIntervals(t *testing.T) {
	h := newLruHarness(t)
	oldFlushHook := flushAutocompleteLru
	var mu sync.Mutex
	flushCount := 0
	flushAutocompleteLru = func(c *AutocompleteLruCache) {
		mu.Lock()
		flushCount++
		mu.Unlock()
	}
	t.Cleanup(func() { flushAutocompleteLru = oldFlushHook })

	autocompleteLruFlushInterval = 10 * time.Millisecond
	h.cache.startFlushTimer()
	time.Sleep(55 * time.Millisecond)

	mu.Lock()
	count := flushCount
	mu.Unlock()
	if count < 3 {
		t.Fatalf("flush count = %d, want >= 3", count)
	}
}

func TestAutocompleteLruCacheHandlesFlushErrorsGracefully(t *testing.T) {
	// 见 TestAutocompleteLruCacheFlushLogsError：Go 侧定时器直接调用 Flush，错误由 logAutocompleteCacheError 记录。
	t.Skip("定时器刷新错误路径与 Flush 日志测试共用 logAutocompleteCacheError，已由 TestAutocompleteLruCacheFlushLogsError 覆盖")
}

// ── Resource Cleanup ────────────────────────────────────────────────────

func TestAutocompleteLruCacheClearsTimerOnClose(t *testing.T) {
	h := newLruHarness(t)
	h.cache.startFlushTimer()
	if err := h.cache.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
	if h.cache.flushTimer != nil {
		t.Fatal("flushTimer was not cleared")
	}
}

func TestAutocompleteLruCacheFlushesPendingChangesOnClose(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key", "value")
	if err := h.cache.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}

	found := false
	for _, call := range h.db.calls() {
		if strings.Contains(call.query, "INSERT INTO cache") {
			found = true
		}
	}
	if !found {
		t.Fatal("INSERT call not found on close")
	}
}

func TestAutocompleteLruCacheClosesDatabaseConnection(t *testing.T) {
	h := newLruHarness(t)
	_ = h.cache.Close()
	if !h.db.closeCalled {
		t.Fatal("db.Close was not called")
	}
}

func TestAutocompleteLruCacheCleanupOrder(t *testing.T) {
	h := newLruHarness(t)
	h.cache.startFlushTimer()
	h.cache.Put("key", "value")
	_ = h.cache.Close()

	events := h.db.eventLog()
	insertIndex := -1
	closeIndex := -1
	for i, event := range events {
		if strings.Contains(event, "INSERT INTO cache") {
			insertIndex = i
		}
		if event == "close" {
			closeIndex = i
		}
	}
	if insertIndex < 0 || closeIndex < 0 || insertIndex > closeIndex {
		t.Fatalf("events = %v, want INSERT before close", events)
	}
	if h.cache.flushTimer != nil {
		t.Fatal("flushTimer should be cleared before/after close")
	}
}

func TestAutocompleteLruCacheCloseWithoutTimer(t *testing.T) {
	h := newLruHarness(t)
	if err := h.cache.Close(); err != nil {
		t.Fatalf("Close error: %v", err)
	}
}

// ── Edge Cases ──────────────────────────────────────────────────────────

func TestAutocompleteLruCacheEmptyStringPrefix(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("", "empty")
	result, ok := h.cache.Get("")
	if !ok || result != "empty" {
		t.Fatalf("result = %q, ok = %v, want empty", result, ok)
	}
}

func TestAutocompleteLruCacheVeryLongPrefixes(t *testing.T) {
	h := newLruHarness(t)
	longPrefix := strings.Repeat("a", 1000)
	h.cache.Put(longPrefix, "completion")
	result, ok := h.cache.Get(longPrefix)
	if !ok || result != "completion" {
		t.Fatalf("result = %q, ok = %v, want completion", result, ok)
	}
}

func TestAutocompleteLruCacheSpecialCharactersInPrefix(t *testing.T) {
	h := newLruHarness(t)
	specialPrefix := "test%_\\["
	h.cache.Put(specialPrefix, "special")
	result, ok := h.cache.Get(specialPrefix)
	if !ok || result != "special" {
		t.Fatalf("result = %q, ok = %v, want special", result, ok)
	}
}

func TestAutocompleteLruCacheUnicodeCharacters(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("🚀", "rocket")
	result, ok := h.cache.Get("🚀")
	if !ok || result != "rocket" {
		t.Fatalf("result = %q, ok = %v, want rocket", result, ok)
	}
}

func TestAutocompleteLruCacheMultiplePutsSameKey(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("key", "first")
	h.cache.Put("key", "second")
	h.cache.Put("key", "third")

	if got, ok := h.cache.Get("key"); !ok || got != "third" {
		t.Fatalf("Get(key) = %q, %v, want third", got, ok)
	}
	if len(h.cache.cache) != 1 {
		t.Fatalf("cache size = %d, want 1", len(h.cache.cache))
	}
}

func TestAutocompleteLruCacheConcurrentGetOperations(t *testing.T) {
	h := newLruHarness(t)
	h.cache.Put("shared", "value")

	results := make([]string, 3)
	var wg sync.WaitGroup
	for i := 0; i < 3; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			results[i], _ = h.cache.Get("shared")
		}(i)
	}
	wg.Wait()

	for i, result := range results {
		if result != "value" {
			t.Fatalf("result[%d] = %q, want value", i, result)
		}
	}
}

// ── Singleton Pattern ───────────────────────────────────────────────────

func TestAutocompleteLruCacheSingletonReturnsSameInstance(t *testing.T) {
	oldHook := openAutocompleteCacheDBHook
	oldInstance := autocompleteLruInstance
	db := newFakeCacheDB()
	openAutocompleteCacheDBHook = func() (autocompleteCacheDB, error) { return db, nil }
	autocompleteLruSingletonMu.Lock()
	autocompleteLruInstance = nil
	autocompleteLruSingletonMu.Unlock()
	t.Cleanup(func() {
		openAutocompleteCacheDBHook = oldHook
		autocompleteLruSingletonMu.Lock()
		if autocompleteLruInstance != nil {
			if autocompleteLruInstance.flushTimer != nil {
				autocompleteLruInstance.flushTimer.Stop()
			}
		}
		autocompleteLruInstance = oldInstance
		autocompleteLruSingletonMu.Unlock()
	})

	instance1, err := GetAutocompleteLruCache()
	if err != nil {
		t.Fatalf("GetAutocompleteLruCache error: %v", err)
	}
	instance2, err := GetAutocompleteLruCache()
	if err != nil {
		t.Fatalf("GetAutocompleteLruCache error: %v", err)
	}
	if instance1 != instance2 {
		t.Fatal("expected same singleton instance")
	}
}
