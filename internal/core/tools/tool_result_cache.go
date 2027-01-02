// 文件用途：会话级超大工具结果缓存索引：把落盘的结果文件命名、追踪最近引用、
// 按条目/字节上限与空闲迭代淘汰，并记录淘汰原因供后续 Read 解释如何恢复。
// 索引与 tool-results 目录并列存放，避免被只统计结果文件的旧清理与测试计错。
//
// 来源：core/tools/toolResultCache.ts
package tools

import (
	"crypto/rand"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// TOOL_RESULT_FILE_PREFIX / SUFFIX / INDEX_FILE / URI_SCHEME 与 TS 一致。
const (
	TOOL_RESULT_FILE_PREFIX                   = "result-"
	TOOL_RESULT_FILE_SUFFIX                   = ".txt"
	TOOL_RESULT_INDEX_FILE                    = "tool-result-cache.json"
	TOOL_RESULT_URI_SCHEME                    = "tnt-result://"
	DEFAULT_TOOL_RESULT_CACHE_MAX_ENTRIES     = 50
	DEFAULT_TOOL_RESULT_CACHE_MAX_BYTES       = 16 * 1024 * 1024
	DEFAULT_TOOL_RESULT_CACHE_IDLE_ITERATIONS = 5
)

// MAX_EVICTED_RECORDS 保留多少条淘汰记录用于解释后续未命中。
const maxEvictedRecords = 100

var (
	resultIDRE   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)
	resultFileRE = regexp.MustCompile(`^` + TOOL_RESULT_FILE_PREFIX + `([A-Za-z0-9._-]+)` + regexp.QuoteMeta(TOOL_RESULT_FILE_SUFFIX) + `$`)
)

// ToolResultCacheLimits 是缓存上限配置。
type ToolResultCacheLimits struct {
	MaxEntries     int
	MaxBytes       int
	IdleIterations int
}

// ToolResultCacheLimitsFromEnv 读取环境变量覆盖后的缓存上限。
func ToolResultCacheLimitsFromEnv() ToolResultCacheLimits {
	return ToolResultCacheLimits{
		MaxEntries:     util.ParseEnvNumber(os.Getenv("TNT_TOOL_RESULT_CACHE_MAX_ENTRIES"), DEFAULT_TOOL_RESULT_CACHE_MAX_ENTRIES),
		MaxBytes:       util.ParseEnvNumber(os.Getenv("TNT_TOOL_RESULT_CACHE_MAX_BYTES"), DEFAULT_TOOL_RESULT_CACHE_MAX_BYTES),
		IdleIterations: util.ParseEnvNumber(os.Getenv("TNT_TOOL_RESULT_CACHE_IDLE_ITERATIONS"), DEFAULT_TOOL_RESULT_CACHE_IDLE_ITERATIONS),
	}
}

// CachedToolResultEntry 是索引中的一条缓存结果。
type CachedToolResultEntry struct {
	ID                      string `json:"id"`
	ToolName                string `json:"toolName"`
	CallID                  string `json:"callId,omitempty"`
	FileName                string `json:"fileName"`
	Path                    string `json:"path"`
	Bytes                   int    `json:"bytes"`
	CreatedAt               string `json:"createdAt"`
	LastReferencedIteration int    `json:"lastReferencedIteration"`
	ReferenceCount          int    `json:"referenceCount"`
}

// EvictedToolResultEntry 是已淘汰结果的记录。
type EvictedToolResultEntry struct {
	ID        string `json:"id"`
	ToolName  string `json:"toolName"`
	FileName  string `json:"fileName"`
	Path      string `json:"path,omitempty"`
	Bytes     int    `json:"bytes"`
	EvictedAt string `json:"evictedAt"`
	Reason    string `json:"reason"`
}

type toolResultCacheIndex struct {
	Version   int                      `json:"version"`
	Iteration int                      `json:"iteration"`
	Entries   []CachedToolResultEntry  `json:"entries"`
	Evicted   []EvictedToolResultEntry `json:"evicted"`
}

// ToolResultLookup 是查找结果：found / evicted / missing。
type ToolResultLookup struct {
	Status   string
	Entry    *CachedToolResultEntry
	FilePath string
	Evicted  *EvictedToolResultEntry
}

func emptyToolResultCacheIndex() *toolResultCacheIndex {
	return &toolResultCacheIndex{
		Version:   1,
		Iteration: 0,
		Entries:   []CachedToolResultEntry{},
		Evicted:   []EvictedToolResultEntry{},
	}
}

func isValidResultID(id string) bool {
	return resultIDRE.MatchString(id) && id != "." && id != ".."
}

// ParseToolResultURI 解析 `tnt-result://<id>` 中的 id；不是该引用返回 nil。
func ParseToolResultURI(value string) *string {
	if !strings.HasPrefix(value, TOOL_RESULT_URI_SCHEME) {
		return nil
	}
	id := value[len(TOOL_RESULT_URI_SCHEME):]
	if !isValidResultID(id) {
		return nil
	}
	return &id
}

// ToolResultURI 生成结果引用。
func ToolResultURI(id string) string {
	return TOOL_RESULT_URI_SCHEME + id
}

// resultIDFromPath 从本缓存目录内的结果文件路径解析 id。
func resultIDFromPath(dir, filePath string) *string {
	dirAbs, err := filepath.Abs(filepath.Dir(filePath))
	if err != nil {
		return nil
	}
	refAbs, err := filepath.Abs(dir)
	if err != nil || dirAbs != refAbs {
		return nil
	}
	match := resultFileRE.FindStringSubmatch(filepath.Base(filePath))
	if match == nil || !isValidResultID(match[1]) {
		return nil
	}
	id := match[1]
	return &id
}

// FormatToolResultCacheMissOptions 是 formatToolResultCacheMiss 的入参。
type FormatToolResultCacheMissOptions struct {
	Ref      string
	Evicted  *EvictedToolResultEntry
	CacheDir string
}

// FormatToolResultCacheMiss 生成缓存未命中时给模型的恢复说明。
func FormatToolResultCacheMiss(options FormatToolResultCacheMissOptions) string {
	lines := []string{
		fmt.Sprintf("Error: cached tool result %s is no longer available", options.Ref),
	}
	if options.Evicted != nil {
		evicted := options.Evicted
		evictedPath := evicted.Path
		if evictedPath == "" && options.CacheDir != "" {
			evictedPath = filepath.Join(options.CacheDir, evicted.FileName)
		}
		where := ""
		if evictedPath != "" {
			where = fmt.Sprintf(" (it was %s)", evictedPath)
		}
		lines = append(lines, fmt.Sprintf(
			"Why: it was evicted from this session's tool-result cache by the %s limit at %s%s; the cache only keeps recent, bounded results",
			evicted.Reason, evicted.EvictedAt, where,
		))
		if evicted.ToolName != "" {
			lines = append(lines, fmt.Sprintf("Original tool: %s (cache id %s)", evicted.ToolName, evicted.ID))
		}
	} else {
		lines = append(lines, "Why: it is not in this session's tool-result cache any more; results are kept only until a cap or the idle-iteration limit is reached")
	}
	lines = append(lines, fmt.Sprintf(
		"Next step: re-run the tool call that produced this output to regenerate it. Re-running read-only work (Read, Search, git status, test runs) is safe; do not repeat a command that changes state just to recover its output -- inspect the affected files or results instead. Cached results can be recalled while present with Read on %s<id>.",
		TOOL_RESULT_URI_SCHEME,
	))
	return strings.Join(lines, "\n")
}

// ToolResultCache 是一个会话的工具结果缓存。
type ToolResultCache struct {
	dir       string
	indexPath string
}

// NewToolResultCache 构造缓存；indexPath 为空时放在 dir 的兄弟路径。
func NewToolResultCache(dir string, indexPath string) *ToolResultCache {
	if indexPath == "" {
		indexPath = filepath.Join(filepath.Dir(dir), TOOL_RESULT_INDEX_FILE)
	}
	return &ToolResultCache{dir: dir, indexPath: indexPath}
}

// Directory 返回缓存目录。
func (c *ToolResultCache) Directory() string { return c.dir }

// IndexFilePath 返回索引文件路径。
func (c *ToolResultCache) IndexFilePath() string { return c.indexPath }

// StoreToolResultOptions 是 store 的入参。
type StoreToolResultOptions struct {
	ToolName string
	Content  string
	ID       string
	CallID   string
	// FilePath 非空时把结果存到该路径而不是缓存自己的目录。
	FilePath string
}

// StoredToolResult 是存储结果。
type StoredToolResult struct {
	ID   string
	Path string
}

func randomResultID() string {
	buf := make([]byte, 6)
	_, _ = rand.Read(buf)
	return hex.EncodeToString(buf)
}

func nowISO() string {
	return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
}

// Store 存入一条结果并返回 id 与路径；超过字节上限不缓存。
// 相同 id / callId 的旧条目会被替换，重试调用不会留下陈旧副本。
func (c *ToolResultCache) Store(options StoreToolResultOptions) *StoredToolResult {
	limits := ToolResultCacheLimitsFromEnv()
	bytes := len([]byte(options.Content))
	if bytes > limits.MaxBytes {
		return nil
	}
	id := options.ID
	if id == "" {
		id = randomResultID()
	}
	if !isValidResultID(id) {
		return nil
	}
	writtenPath := ""
	defer func() {
		if writtenPath != "" {
			c.removeFile(writtenPath)
		}
	}()

	filePath := options.FilePath
	if filePath == "" {
		filePath = filepath.Join(c.dir, TOOL_RESULT_FILE_PREFIX+id+TOOL_RESULT_FILE_SUFFIX)
	}
	targetDir := filepath.Dir(filePath)
	if err := os.MkdirAll(targetDir, 0o700); err != nil {
		util.GetLogger().Warn("Could not store a tool result in the cache", map[string]any{"error": err.Error()})
		return nil
	}
	_ = os.Chmod(targetDir, 0o700)

	index := c.load()
	for i := range index.Entries {
		if index.Entries[i].Path == "" {
			index.Entries[i].Path = filepath.Join(c.dir, index.Entries[i].FileName)
		}
	}
	remaining := make([]CachedToolResultEntry, 0, len(index.Entries))
	for _, entry := range index.Entries {
		if entry.ID == id || entry.Path == filePath || (options.CallID != "" && entry.CallID == options.CallID) {
			c.removeFile(entry.Path)
			c.recordEviction(index, &entry, "replaced")
			continue
		}
		remaining = append(remaining, entry)
	}
	index.Entries = remaining
	evicted := make([]EvictedToolResultEntry, 0, len(index.Evicted))
	for _, record := range index.Evicted {
		if record.ID == id || record.Path == filePath {
			continue
		}
		evicted = append(evicted, record)
	}
	index.Evicted = evicted

	temp := fmt.Sprintf("%s.%d.tmp", filePath, os.Getpid())
	if err := os.WriteFile(temp, []byte(options.Content), 0o600); err != nil {
		util.GetLogger().Warn("Could not store a tool result in the cache", map[string]any{"error": err.Error()})
		return nil
	}
	if err := os.Rename(temp, filePath); err != nil {
		_ = os.Remove(temp)
		util.GetLogger().Warn("Could not store a tool result in the cache", map[string]any{"error": err.Error()})
		return nil
	}
	writtenPath = filePath
	index.Entries = append(index.Entries, CachedToolResultEntry{
		ID:                      id,
		ToolName:                options.ToolName,
		CallID:                  options.CallID,
		FileName:                filepath.Base(filePath),
		Path:                    filePath,
		Bytes:                   bytes,
		CreatedAt:               nowISO(),
		LastReferencedIteration: index.Iteration,
		ReferenceCount:          0,
	})
	c.enforceCaps(index, id)
	if !c.save(index) {
		// 索引写不进去时新条目会成为下次加载会收养的孤儿文件，删除让两边一致。
		writtenPath = ""
		c.removeFile(filePath)
		return nil
	}
	writtenPath = ""
	return &StoredToolResult{ID: id, Path: filePath}
}

// Entries 返回索引里的全部缓存条目副本（供上下文检索按需读取）。
func (c *ToolResultCache) Entries() []CachedToolResultEntry {
	index := c.load()
	if index == nil {
		return nil
	}
	out := make([]CachedToolResultEntry, len(index.Entries))
	copy(out, index.Entries)
	return out
}

// Lookup 查找条目但不改变其淘汰状态。
func (c *ToolResultCache) Lookup(ref string) ToolResultLookup {
	index := c.load()
	if index == nil {
		return ToolResultLookup{Status: "missing"}
	}
	return c.resolve(index, ref)
}

// Touch 引用缓存结果：命中则移到最近端并重置空闲计时，保护被引用的结果不被淘汰。
func (c *ToolResultCache) Touch(ref string) ToolResultLookup {
	index := c.load()
	if index == nil {
		return ToolResultLookup{Status: "missing"}
	}
	uriID := ParseToolResultURI(ref)
	id := uriID
	if id == nil {
		id = resultIDFromPath(c.dir, ref)
	}
	result := c.resolve(index, ref)
	if result.Status == "found" && result.Entry != nil {
		entry := result.Entry
		entry.LastReferencedIteration = index.Iteration
		entry.ReferenceCount++
		c.moveToEnd(index, entry)
		c.save(index)
		return result
	}
	if result.Status == "missing" || (result.Status == "evicted" && result.Evicted != nil && result.Evicted.Reason == "missing") {
		// 文件已从磁盘消失的条目是未命中而非命中：现在退役，下一次查找才能解释原因。
		entryID := ""
		if result.Status == "missing" && id != nil {
			entryID = *id
		} else if result.Evicted != nil {
			entryID = result.Evicted.ID
		}
		var entry *CachedToolResultEntry
		for i := range index.Entries {
			if index.Entries[i].ID == entryID {
				entry = &index.Entries[i]
				break
			}
		}
		if entry != nil {
			c.removeFile(entry.Path)
			c.recordEviction(index, entry, "missing")
			c.removeEntry(index, entryID)
			c.save(index)
			if len(index.Evicted) > 0 {
				last := index.Evicted[len(index.Evicted)-1]
				return ToolResultLookup{Status: "evicted", Evicted: &last}
			}
		}
	}
	return result
}

func (c *ToolResultCache) moveToEnd(index *toolResultCacheIndex, entry *CachedToolResultEntry) {
	for i := range index.Entries {
		if index.Entries[i].ID == entry.ID && index.Entries[i].Path == entry.Path {
			index.Entries = append(append(index.Entries[:i:i], index.Entries[i+1:]...), *entry)
			return
		}
	}
}

func (c *ToolResultCache) removeEntry(index *toolResultCacheIndex, id string) {
	for i := range index.Entries {
		if index.Entries[i].ID == id {
			index.Entries = append(index.Entries[:i:i], index.Entries[i+1:]...)
			return
		}
	}
}

// AdvanceIteration 推进一个模型轮次：按空闲迭代淘汰并执行上限。
func (c *ToolResultCache) AdvanceIteration() int {
	if _, err := os.Stat(c.indexPath); err != nil {
		return 0
	}
	limits := ToolResultCacheLimitsFromEnv()
	index := c.load()
	if index == nil {
		return 0
	}
	index.Iteration++
	evicted := 0
	kept := make([]CachedToolResultEntry, 0, len(index.Entries))
	for i := range index.Entries {
		entry := index.Entries[i]
		if index.Iteration-entry.LastReferencedIteration >= limits.IdleIterations {
			c.removeFile(entry.Path)
			c.recordEviction(index, &entry, "idle")
			evicted++
			continue
		}
		kept = append(kept, entry)
	}
	index.Entries = kept
	evicted += c.enforceCaps(index, "")
	c.save(index)
	return evicted
}

func (c *ToolResultCache) resolve(index *toolResultCacheIndex, ref string) ToolResultLookup {
	uriID := ParseToolResultURI(ref)
	id := uriID
	if id == nil {
		id = resultIDFromPath(c.dir, ref)
	}
	refPath, _ := filepath.Abs(ref)
	var entry *CachedToolResultEntry
	if id != nil {
		for i := range index.Entries {
			if index.Entries[i].ID == *id {
				entry = &index.Entries[i]
				break
			}
		}
	}
	if entry == nil {
		for i := range index.Entries {
			entryPath, _ := filepath.Abs(index.Entries[i].Path)
			if entryPath == refPath {
				entry = &index.Entries[i]
				break
			}
		}
	}
	if entry != nil {
		if _, err := os.Stat(entry.Path); err == nil {
			return ToolResultLookup{Status: "found", Entry: entry, FilePath: entry.Path}
		}
		evicted := EvictedToolResultEntry{
			ID:        entry.ID,
			ToolName:  entry.ToolName,
			FileName:  entry.FileName,
			Path:      entry.Path,
			Bytes:     entry.Bytes,
			EvictedAt: nowISO(),
			Reason:    "missing",
		}
		return ToolResultLookup{Status: "evicted", Evicted: &evicted}
	}
	fileName := ""
	if id != nil {
		fileName = TOOL_RESULT_FILE_PREFIX + *id + TOOL_RESULT_FILE_SUFFIX
	}
	for i := range index.Evicted {
		record := &index.Evicted[i]
		if (id != nil && (record.ID == *id || record.FileName == fileName)) ||
			(record.Path != "" && absEqual(record.Path, refPath)) {
			return ToolResultLookup{Status: "evicted", Evicted: record}
		}
	}
	return ToolResultLookup{Status: "missing"}
}

func absEqual(a, b string) bool {
	absA, err := filepath.Abs(a)
	if err != nil {
		return a == b
	}
	return absA == b
}

func (c *ToolResultCache) load() *toolResultCacheIndex {
	index := emptyToolResultCacheIndex()
	if data, err := os.ReadFile(c.indexPath); err == nil {
		var parsed struct {
			Version   *int                     `json:"version"`
			Iteration int                      `json:"iteration"`
			Entries   []CachedToolResultEntry  `json:"entries"`
			Evicted   []EvictedToolResultEntry `json:"evicted"`
		}
		if json.Unmarshal(data, &parsed) == nil && parsed.Version != nil && *parsed.Version == 1 {
			index = &toolResultCacheIndex{
				Version:   1,
				Iteration: parsed.Iteration,
				Entries:   parsed.Entries,
				Evicted:   parsed.Evicted,
			}
			if index.Entries == nil {
				index.Entries = []CachedToolResultEntry{}
			}
			if index.Evicted == nil {
				index.Evicted = []EvictedToolResultEntry{}
			}
		}
	}
	c.adoptUntrackedFiles(index)
	// 旧索引条目没有完整 path 时仍可解析回缓存目录。
	for i := range index.Entries {
		if index.Entries[i].Path == "" {
			index.Entries[i].Path = filepath.Join(c.dir, index.Entries[i].FileName)
		}
	}
	return index
}

// adoptUntrackedFiles 收养索引出现前（或别的进程）写出的结果文件，最旧优先，
// 让上限能覆盖它们；目录里的外来文件保持不动。
func (c *ToolResultCache) adoptUntrackedFiles(index *toolResultCacheIndex) {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return
	}
	maxBytes := ToolResultCacheLimitsFromEnv().MaxBytes
	type adoptedEntry struct {
		entry   CachedToolResultEntry
		mtimeMs int64
	}
	var adopted []adoptedEntry
	known := make(map[string]struct{}, len(index.Entries))
	for _, entry := range index.Entries {
		known[entry.ID] = struct{}{}
	}
	for _, dirEntry := range entries {
		name := dirEntry.Name()
		match := resultFileRE.FindStringSubmatch(name)
		if match == nil || !isValidResultID(match[1]) {
			continue
		}
		id := match[1]
		if _, ok := known[id]; ok {
			continue
		}
		full := filepath.Join(c.dir, name)
		info, statErr := os.Lstat(full)
		if statErr != nil || !info.Mode().IsRegular() {
			continue
		}
		// 超过字节上限的结果是故意落到缓存之外的；收养它会让 enforceCaps
		// 删除刚告知模型保存完整输出的文件。
		if int(info.Size()) > maxBytes {
			continue
		}
		adopted = append(adopted, adoptedEntry{
			mtimeMs: info.ModTime().UnixMilli(),
			entry: CachedToolResultEntry{
				ID:                      id,
				ToolName:                "unknown",
				FileName:                name,
				Path:                    full,
				Bytes:                   int(info.Size()),
				CreatedAt:               info.ModTime().UTC().Format("2006-01-02T15:04:05.000Z"),
				LastReferencedIteration: index.Iteration,
				ReferenceCount:          0,
			},
		})
	}
	// 按 mtime 升序（最旧在前）。
	for i := 1; i < len(adopted); i++ {
		for j := i; j > 0 && adopted[j].mtimeMs < adopted[j-1].mtimeMs; j-- {
			adopted[j], adopted[j-1] = adopted[j-1], adopted[j]
		}
	}
	for _, item := range adopted {
		index.Entries = append(index.Entries, item.entry)
		filtered := make([]EvictedToolResultEntry, 0, len(index.Evicted))
		for _, record := range index.Evicted {
			if record.ID != item.entry.ID {
				filtered = append(filtered, record)
			}
		}
		index.Evicted = filtered
	}
}

func (c *ToolResultCache) enforceCaps(index *toolResultCacheIndex, protectID string) int {
	limits := ToolResultCacheLimitsFromEnv()
	evicted := 0
	totalBytes := 0
	for _, entry := range index.Entries {
		totalBytes += entry.Bytes
	}
	for len(index.Entries) > limits.MaxEntries || totalBytes > limits.MaxBytes {
		victimIndex := -1
		for i := range index.Entries {
			if protectID == "" || index.Entries[i].ID != protectID {
				victimIndex = i
				break
			}
		}
		if victimIndex < 0 {
			break
		}
		reason := "bytes"
		if len(index.Entries) > limits.MaxEntries {
			reason = "entries"
		}
		victim := index.Entries[victimIndex]
		index.Entries = append(index.Entries[:victimIndex:victimIndex], index.Entries[victimIndex+1:]...)
		totalBytes -= victim.Bytes
		c.removeFile(victim.Path)
		c.recordEviction(index, &victim, reason)
		evicted++
	}
	return evicted
}

func (c *ToolResultCache) recordEviction(index *toolResultCacheIndex, entry *CachedToolResultEntry, reason string) {
	index.Evicted = append(index.Evicted, EvictedToolResultEntry{
		ID:        entry.ID,
		ToolName:  entry.ToolName,
		FileName:  entry.FileName,
		Path:      entry.Path,
		Bytes:     entry.Bytes,
		EvictedAt: nowISO(),
		Reason:    reason,
	})
	if len(index.Evicted) > maxEvictedRecords {
		index.Evicted = index.Evicted[len(index.Evicted)-maxEvictedRecords:]
	}
}

func (c *ToolResultCache) removeFile(path string) {
	if path == "" {
		return
	}
	_ = os.Remove(path)
}

func (c *ToolResultCache) save(index *toolResultCacheIndex) bool {
	if err := os.MkdirAll(filepath.Dir(c.indexPath), 0o700); err != nil {
		util.GetLogger().Warn("Could not persist the tool-result cache index", map[string]any{"error": err.Error()})
		return false
	}
	data, err := json.Marshal(index)
	if err != nil {
		util.GetLogger().Warn("Could not persist the tool-result cache index", map[string]any{"error": err.Error()})
		return false
	}
	temp := fmt.Sprintf("%s.%d.tmp", c.indexPath, os.Getpid())
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		util.GetLogger().Warn("Could not persist the tool-result cache index", map[string]any{"error": err.Error()})
		return false
	}
	if err := os.Rename(temp, c.indexPath); err != nil {
		_ = os.Remove(temp)
		util.GetLogger().Warn("Could not persist the tool-result cache index", map[string]any{"error": err.Error()})
		return false
	}
	return true
}

// ActiveSessionIDProvider 是 core/session/index.ts activeSessionId 的注入点。
// shortcut: core/session/index.ts（batch 14）尚未落盘；落盘后接到 activeSessionId。
var ActiveSessionIDProvider func() string

var sessionIDRE = regexp.MustCompile(`^[A-Za-z0-9._:-]{1,128}$`)

// assertSessionID 校验会话 id：它会拼进文件系统路径，不能直接信任。
func assertSessionID(sessionID string) error {
	if !sessionIDRE.MatchString(sessionID) || sessionID == "." || sessionID == ".." ||
		strings.ContainsAny(sessionID, `/\`) {
		return fmt.Errorf("Invalid session id: %q", sessionID)
	}
	return nil
}

// fsSessionName 生成会话目录名：普通 id 原样使用；清洗后可能冲突的 id 追加短内容哈希。
func fsSessionName(sessionID string) (string, error) {
	if err := assertSessionID(sessionID); err != nil {
		return "", err
	}
	safe := spillSafeToolRE.ReplaceAllString(sessionID, "_")
	if len(safe) > 96 {
		safe = safe[:96]
	}
	if safe == sessionID {
		return safe, nil
	}
	digest := sha1.Sum([]byte(sessionID))
	return safe + "-" + hex.EncodeToString(digest[:])[:8], nil
}

// sessionsBaseRoot 返回会话状态根目录：TNT_GLOBAL_DIR 优先（测试中显式覆盖同样最高优先）。
func sessionsBaseRoot() string {
	if override := os.Getenv("TNT_GLOBAL_DIR"); override != "" {
		return override
	}
	if os.Getenv("TNT_TEST") != "" && os.Getenv("HOME") != "" {
		return filepath.Join(os.Getenv("HOME"), ".tnt")
	}
	return util.GlobalDir("")
}

// SessionRoot 返回某会话的根目录（等价 core/session/paths.ts 的 getSessionRoot）。
// shortcut: core/session/paths.ts（batch 14）落盘后改为调用其 GetSessionRoot。
func SessionRoot(sessionID string) (string, error) {
	name, err := fsSessionName(sessionID)
	if err != nil {
		return "", err
	}
	sessionDir := filepath.Join(sessionsBaseRoot(), "sessions")
	return resolveWithinPath(sessionDir, name)
}

func resolveWithinPath(root, candidate string) (string, error) {
	resolvedRoot, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	resolved := candidate
	if !filepath.IsAbs(candidate) {
		resolved = filepath.Join(resolvedRoot, candidate)
	}
	resolved = filepath.Clean(resolved)
	rel, relErr := filepath.Rel(resolvedRoot, resolved)
	if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("Path %s is outside the allowed root %s", resolved, resolvedRoot)
	}
	return resolved, nil
}

// EnsureSessionScopedDir 创建并返回会话内某类目录（等价 ensureSessionScopedDir）。
// shortcut: core/session/paths.ts（batch 14）落盘后改为调用其 EnsureSessionScopedDir。
func EnsureSessionScopedDir(kind, sessionID string) (string, error) {
	root, err := SessionRoot(sessionID)
	if err != nil {
		return "", err
	}
	dir, err := resolveWithinPath(root, kind)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// SessionToolResultCache 返回某会话的工具结果缓存；目录不在这里创建，
// 只读调用方（Read 查引用、循环推进迭代）不能自行创建会话目录。
func SessionToolResultCache(sessionID string) (*ToolResultCache, error) {
	root, err := SessionRoot(sessionID)
	if err != nil {
		return nil, err
	}
	return NewToolResultCache(
		filepath.Join(root, "tool-results"),
		filepath.Join(root, TOOL_RESULT_INDEX_FILE),
	), nil
}

// CurrentSessionToolResultCache 返回当前会话的缓存；无会话时返回 nil。
func CurrentSessionToolResultCache() *ToolResultCache {
	if ActiveSessionIDProvider == nil {
		return nil
	}
	sessionID := ActiveSessionIDProvider()
	if sessionID == "" {
		return nil
	}
	cache, err := SessionToolResultCache(sessionID)
	if err != nil {
		return nil
	}
	return cache
}

// AdvanceCurrentSessionToolResultCache 推进当前会话缓存一个模型轮次；无会话为空操作。
func AdvanceCurrentSessionToolResultCache() int {
	cache := CurrentSessionToolResultCache()
	if cache == nil {
		return 0
	}
	return cache.AdvanceIteration()
}
