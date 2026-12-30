// 会话工具结果缓存测试：写入/替换/上限淘汰/空闲淘汰/未命中说明/收养遗留文件/外部路径。
// 来源：core/tools/toolResultCache.vitest.ts
package tools

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type testCacheIndex struct {
	Iteration int `json:"iteration"`
	Entries   []struct {
		ID       string `json:"id"`
		ToolName string `json:"toolName"`
		FileName string `json:"fileName"`
	} `json:"entries"`
	Evicted []struct {
		ID     string `json:"id"`
		Reason string `json:"reason"`
	} `json:"evicted"`
}

func readTestCacheIndex(t *testing.T, cache *ToolResultCache) testCacheIndex {
	t.Helper()
	data, err := os.ReadFile(cache.IndexFilePath())
	if err != nil {
		t.Fatal(err)
	}
	var index testCacheIndex
	if err := json.Unmarshal(data, &index); err != nil {
		t.Fatal(err)
	}
	return index
}

func newTestResultCache(t *testing.T) (string, *ToolResultCache) {
	t.Helper()
	root := t.TempDir()
	cache := NewToolResultCache(filepath.Join(root, "tool-results"), "")
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_ENTRIES", "")
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_BYTES", "")
	t.Setenv("TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS", "")
	return root, cache
}

func TestToolResultCacheKeepsOversizedSpilledResultOutOfIndex(t *testing.T) {
	root, cache := newTestResultCache(t)
	spillDir := filepath.Join(root, "tool-results")
	if err := os.MkdirAll(spillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oversized := filepath.Join(spillDir, "result-spilled.txt")
	if err := os.WriteFile(oversized, []byte(strings.Repeat("x", 64)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_BYTES", "16")
	stored := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "small"})
	if stored == nil {
		t.Fatal("stored = nil")
	}
	if _, err := os.Stat(oversized); err != nil {
		t.Fatalf("oversized spill deleted: %v", err)
	}
	index := readTestCacheIndex(t, cache)
	if len(index.Entries) != 1 || index.Entries[0].ID != stored.ID {
		t.Fatalf("entries = %+v", index.Entries)
	}
}

func TestToolResultCacheStoresResultUnderIDAndIndexesIDToFile(t *testing.T) {
	_, cache := newTestResultCache(t)
	stored := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "many matches"})
	if stored == nil {
		t.Fatal("stored = nil")
	}
	if !regexp.MustCompile(`^[a-f0-9]+$`).MatchString(stored.ID) {
		t.Fatalf("id = %q", stored.ID)
	}
	wantPath := filepath.Join(cache.Directory(), "result-"+stored.ID+".txt")
	if stored.Path != wantPath {
		t.Fatalf("path = %q, want %q", stored.Path, wantPath)
	}
	data, _ := os.ReadFile(stored.Path)
	if string(data) != "many matches" {
		t.Fatalf("content = %q", data)
	}
	index := readTestCacheIndex(t, cache)
	if len(index.Entries) != 1 {
		t.Fatalf("entries = %d", len(index.Entries))
	}
	entry := index.Entries[0]
	if entry.ID != stored.ID || entry.ToolName != "Search" || entry.FileName != "result-"+stored.ID+".txt" {
		t.Fatalf("entry = %+v", entry)
	}
}

func TestToolResultCacheUsesExplicitIDAndReplacesPreviousResultForSameCall(t *testing.T) {
	_, cache := newTestResultCache(t)
	first := cache.Store(StoreToolResultOptions{ToolName: "Bash", Content: "first output", CallID: "call_1"})
	if first == nil {
		t.Fatal("first = nil")
	}
	second := cache.Store(StoreToolResultOptions{ToolName: "Bash", Content: "second output", CallID: "call_1"})
	if second == nil {
		t.Fatal("second = nil")
	}
	if second.ID == first.ID {
		t.Fatalf("second id = first id = %q", second.ID)
	}
	if _, err := os.Stat(first.Path); !os.IsNotExist(err) {
		t.Fatalf("first file should be gone, stat err = %v", err)
	}
	data, _ := os.ReadFile(second.Path)
	if string(data) != "second output" {
		t.Fatalf("content = %q", data)
	}
	if len(readTestCacheIndex(t, cache).Entries) != 1 {
		t.Fatalf("entries should be 1")
	}
}

func TestToolResultCacheEvictsOldestEntriesPastEntryCap(t *testing.T) {
	_, cache := newTestResultCache(t)
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_ENTRIES", "2")
	first := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "one"})
	second := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "two"})
	third := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "three"})
	if first == nil || second == nil || third == nil {
		t.Fatal("store returned nil")
	}
	if _, err := os.Stat(first.Path); !os.IsNotExist(err) {
		t.Fatalf("first should be gone")
	}
	if _, err := os.Stat(second.Path); err != nil {
		t.Fatalf("second should exist: %v", err)
	}
	if _, err := os.Stat(third.Path); err != nil {
		t.Fatalf("third should exist: %v", err)
	}
	index := readTestCacheIndex(t, cache)
	if len(index.Entries) != 2 || index.Entries[0].ID != second.ID || index.Entries[1].ID != third.ID {
		t.Fatalf("entries = %+v", index.Entries)
	}
	if len(index.Evicted) == 0 || index.Evicted[0].ID != first.ID || index.Evicted[0].Reason != "entries" {
		t.Fatalf("evicted = %+v", index.Evicted)
	}
}

func TestToolResultCacheProtectsRecentlyReferencedEntryFromEntryCap(t *testing.T) {
	_, cache := newTestResultCache(t)
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_ENTRIES", "2")
	first := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "one"})
	second := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "two"})
	if first == nil || second == nil {
		t.Fatal("store returned nil")
	}
	if got := cache.Touch(ToolResultURI(first.ID)).Status; got != "found" {
		t.Fatalf("touch status = %q", got)
	}
	third := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "three"})
	if third == nil {
		t.Fatal("third = nil")
	}
	if _, err := os.Stat(first.Path); err != nil {
		t.Fatalf("first should be protected: %v", err)
	}
	if _, err := os.Stat(second.Path); !os.IsNotExist(err) {
		t.Fatalf("second should be evicted")
	}
	if _, err := os.Stat(third.Path); err != nil {
		t.Fatalf("third should exist")
	}
}

func TestToolResultCacheEvictsEntriesPastByteCap(t *testing.T) {
	_, cache := newTestResultCache(t)
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_BYTES", "10")
	first := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "123456"})
	second := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "abcdef"})
	if first == nil || second == nil {
		t.Fatal("store returned nil")
	}
	if _, err := os.Stat(first.Path); !os.IsNotExist(err) {
		t.Fatalf("first should be evicted")
	}
	if _, err := os.Stat(second.Path); err != nil {
		t.Fatalf("second should exist")
	}
	index := readTestCacheIndex(t, cache)
	if len(index.Evicted) == 0 || index.Evicted[0].ID != first.ID || index.Evicted[0].Reason != "bytes" {
		t.Fatalf("evicted = %+v", index.Evicted)
	}
	if got := cache.Store(StoreToolResultOptions{ToolName: "Bash", Content: strings.Repeat("x", 11)}); got != nil {
		t.Fatalf("oversized store = %+v, want nil", got)
	}
}

func TestToolResultCacheEvictsResultAfterIdleIterations(t *testing.T) {
	_, cache := newTestResultCache(t)
	t.Setenv("TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS", "2")
	dropped := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "dropped"})
	if dropped == nil {
		t.Fatal("dropped = nil")
	}
	if got := cache.AdvanceIteration(); got != 0 {
		t.Fatalf("advance 1 = %d, want 0", got)
	}
	if _, err := os.Stat(dropped.Path); err != nil {
		t.Fatalf("dropped should still exist")
	}
	if got := cache.AdvanceIteration(); got != 1 {
		t.Fatalf("advance 2 = %d, want 1", got)
	}
	if _, err := os.Stat(dropped.Path); !os.IsNotExist(err) {
		t.Fatalf("dropped should be evicted")
	}
	lookup := cache.Lookup(ToolResultURI(dropped.ID))
	if lookup.Status != "evicted" || lookup.Evicted == nil || lookup.Evicted.Reason != "idle" {
		t.Fatalf("lookup = %+v", lookup)
	}
}

func TestToolResultCacheRestartsIdleClockWhenReferencedAgain(t *testing.T) {
	_, cache := newTestResultCache(t)
	t.Setenv("TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS", "2")
	kept := cache.Store(StoreToolResultOptions{ToolName: "Read", Content: "kept"})
	if kept == nil {
		t.Fatal("kept = nil")
	}
	cache.AdvanceIteration()
	cache.Touch(ToolResultURI(kept.ID))
	cache.AdvanceIteration()
	if _, err := os.Stat(kept.Path); err != nil {
		t.Fatalf("kept should still exist")
	}
	cache.AdvanceIteration()
	if _, err := os.Stat(kept.Path); !os.IsNotExist(err) {
		t.Fatalf("kept should be evicted")
	}
}

func TestToolResultCacheExplainsMissForEvictedIDAndPath(t *testing.T) {
	_, cache := newTestResultCache(t)
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_ENTRIES", "1")
	first := cache.Store(StoreToolResultOptions{ToolName: "Bash", Content: "old output"})
	cache.Store(StoreToolResultOptions{ToolName: "Bash", Content: "new output"})
	if first == nil {
		t.Fatal("first = nil")
	}
	byURI := cache.Lookup(ToolResultURI(first.ID))
	if byURI.Status != "evicted" {
		t.Fatalf("byURI status = %q", byURI.Status)
	}
	hint := FormatToolResultCacheMiss(FormatToolResultCacheMissOptions{
		Ref:      ToolResultURI(first.ID),
		Evicted:  byURI.Evicted,
		CacheDir: cache.Directory(),
	})
	for _, want := range []string{"no longer available", "evicted", "Original tool: Bash", "Next step:", "re-run", "changes state"} {
		if !strings.Contains(hint, want) {
			t.Fatalf("hint missing %q:\n%s", want, hint)
		}
	}
	if byPath := cache.Lookup(first.Path); byPath.Status != "evicted" {
		t.Fatalf("byPath status = %q", byPath.Status)
	}
}

func TestToolResultCacheReportsMissingForNeverCachedResult(t *testing.T) {
	_, cache := newTestResultCache(t)
	lookup := cache.Lookup("tnt-result://doesnotexist")
	if lookup.Status != "missing" {
		t.Fatalf("status = %q", lookup.Status)
	}
	hint := FormatToolResultCacheMiss(FormatToolResultCacheMissOptions{Ref: "tnt-result://doesnotexist"})
	if !strings.Contains(hint, "not in this session's tool-result cache") {
		t.Fatalf("hint = %q", hint)
	}
}

func TestToolResultCacheRecallsCachedResultByURI(t *testing.T) {
	_, cache := newTestResultCache(t)
	stored := cache.Store(StoreToolResultOptions{ToolName: "Glob", Content: "a\nb\nc"})
	if stored == nil {
		t.Fatal("stored = nil")
	}
	found := cache.Lookup(ToolResultURI(stored.ID))
	if found.Status != "found" {
		t.Fatalf("status = %q", found.Status)
	}
	if found.FilePath != stored.Path {
		t.Fatalf("filePath = %q, want %q", found.FilePath, stored.Path)
	}
	data, _ := os.ReadFile(found.FilePath)
	if string(data) != "a\nb\nc" {
		t.Fatalf("content = %q", data)
	}
}

func TestToolResultCacheAdoptsUntrackedResultFilesAndIgnoresForeignFiles(t *testing.T) {
	_, cache := newTestResultCache(t)
	if err := os.MkdirAll(cache.Directory(), 0o755); err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(cache.Directory(), "result-legacy.txt")
	if err := os.WriteFile(legacy, []byte("legacy"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-60 * time.Second)
	_ = os.Chtimes(legacy, old, old)
	if err := os.WriteFile(filepath.Join(cache.Directory(), "notes.txt"), []byte("not ours"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_ENTRIES", "1")
	fresh := cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "fresh"})
	if fresh == nil {
		t.Fatal("fresh = nil")
	}
	entries, _ := os.ReadDir(cache.Directory())
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	joined := strings.Join(names, "\n")
	if !strings.Contains(joined, "notes.txt") {
		t.Fatalf("foreign file removed: %v", names)
	}
	if !strings.Contains(joined, filepath.Base(fresh.Path)) {
		t.Fatalf("fresh missing: %v", names)
	}
	if strings.Contains(joined, "result-legacy.txt") {
		t.Fatalf("legacy should be evicted: %v", names)
	}
	index := readTestCacheIndex(t, cache)
	if len(index.Evicted) == 0 || index.Evicted[0].ID != "legacy" || index.Evicted[0].Reason != "entries" {
		t.Fatalf("evicted = %+v", index.Evicted)
	}
}

func TestToolResultCacheIndexesResultStoredOutsideCacheFolderAndFindsByPath(t *testing.T) {
	root, cache := newTestResultCache(t)
	external := filepath.Join(root, "tool-output", "Bash-stamp-abc123.txt")
	stored := cache.Store(StoreToolResultOptions{ToolName: "Bash", Content: "outside output", FilePath: external})
	if stored == nil {
		t.Fatal("stored = nil")
	}
	if stored.Path != external {
		t.Fatalf("path = %q, want %q", stored.Path, external)
	}
	found := cache.Lookup(external)
	if found.Status != "found" || found.FilePath != external {
		t.Fatalf("found = %+v", found)
	}
	t.Setenv("TNT_TOOL_RESULT_CACHE_MAX_ENTRIES", "1")
	cache.Store(StoreToolResultOptions{ToolName: "Search", Content: "newest"})
	if _, err := os.Stat(external); !os.IsNotExist(err) {
		t.Fatalf("external should be evicted and removed")
	}
	if got := cache.Lookup(external).Status; got != "evicted" {
		t.Fatalf("lookup status = %q, want evicted", got)
	}
}

func TestParseToolResultURIParsesOnlyOwnScheme(t *testing.T) {
	if got := ParseToolResultURI("tnt-result://abc123"); got == nil || *got != "abc123" {
		t.Fatalf("parsed = %v", got)
	}
	if got := ParseToolResultURI("tnt-result://a/b"); got != nil {
		t.Fatalf("parsed = %v, want nil", *got)
	}
	if got := ParseToolResultURI("other://abc"); got != nil {
		t.Fatalf("parsed = %v, want nil", *got)
	}
}
