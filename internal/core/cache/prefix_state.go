// 提示前缀状态分类：比较即将发送的请求与上一次请求的前缀，
// 判断 provider 已缓存的字节是否仍适用（full / passthrough / invalidated）。
//
// 来源：core/cache/prefixState.ts
package cache

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
)

// CachePrefixState 是缓存前缀状态。
type CachePrefixState string

const (
	// CachePrefixFull 表示前缀与上次请求逐字节相同。
	CachePrefixFull CachePrefixState = "full"
	// CachePrefixPassthrough 表示前缀只做了追加（新系统更新或新工具追加），旧字节仍是前缀。
	CachePrefixPassthrough CachePrefixState = "passthrough"
	// CachePrefixInvalidated 表示前缀内部有字段移动，provider 无法继续读取。
	CachePrefixInvalidated CachePrefixState = "invalidated"
)

// CachePrefixVerdict 是分类结果与原因列表。
type CachePrefixVerdict struct {
	State   CachePrefixState `json:"state"`
	Reasons []string         `json:"reasons"`
}

// COLD_PREFIX_STATE 是会话首个请求的标签，不是比较结果。
const COLD_PREFIX_STATE = "cold"

// COMPACTION_PREFIX_STATE 是压缩请求的标签；它带的是摘要提示词而非对话前缀。
const COMPACTION_PREFIX_STATE = "compaction"

// MIN_CACHEABLE_PREFIX_TOKENS 以下的前缀即使零缓存读取也不能归咎于谁。
const MIN_CACHEABLE_PREFIX_TOKENS = 1024

// CacheMissOwner 表示零缓存读取可归咎于哪一方。
type CacheMissOwner string

const (
	CacheMissPrefix   CacheMissOwner = "prefix"
	CacheMissProvider CacheMissOwner = "provider"
)

// 冻结字段位于请求头部；其中任一移动都不是 passthrough（systemMessage 仅增长除外）。
// maxTokens 不在其中：输出预算每轮重算，不属于 provider 缓存的提示词。
var frozenFields = []string{"model", "systemMessage", "temperature"}

const appendedUpdates = "appended:systemMessageUpdates"
const appendedTools = "appended:tools"

// HISTORY_REWRITTEN 表示消息历史被重写，缓存 token 已失效但头部字段看不出来。
const HISTORY_REWRITTEN = "history_rewritten"

func sameValue(a, b any) bool {
	return valuesEqual(a, b)
}

// isBytePrefixExtension 判断旧字符串是否逐字节留在新字符串头部。
func isBytePrefixExtension(previous, current *string) bool {
	if previous == nil || current == nil {
		return false
	}
	if len(*previous) > len(*current) {
		return false
	}
	return (*current)[:len(*previous)] == *previous
}

func extendsSequence(previous, current []any) bool {
	if len(previous) > len(current) {
		return false
	}
	for i, value := range previous {
		if !sameValue(value, current[i]) {
			return false
		}
	}
	return true
}

func compareHeaderPrefix(previous, current RequestHeader) CachePrefixVerdict {
	before := CanonicalHeader(previous)
	after := CanonicalHeader(current)
	promptFields := []string{"model", "systemMessage", "systemMessageUpdates", "tools", "temperature"}
	allEqual := true
	for _, field := range promptFields {
		if !sameValue(headerFieldValue(before, field), headerFieldValue(after, field)) {
			allEqual = false
			break
		}
	}
	if allEqual {
		return CachePrefixVerdict{State: CachePrefixFull, Reasons: []string{}}
	}

	systemExtended := !sameValue(headerFieldValue(before, "systemMessage"), headerFieldValue(after, "systemMessage")) &&
		isBytePrefixExtension(before.SystemMessage, after.SystemMessage)

	var frozenChanges []string
	for _, field := range frozenFields {
		if field == "systemMessage" && systemExtended {
			continue
		}
		if !sameValue(headerFieldValue(before, field), headerFieldValue(after, field)) {
			frozenChanges = append(frozenChanges, field)
		}
	}
	updatesExtended := extendsSequence(stringsToAny(before.SystemMessageUpdates), stringsToAny(after.SystemMessageUpdates))
	toolsExtended := extendsSequence(before.Tools, after.Tools)

	if len(frozenChanges) == 0 && updatesExtended && toolsExtended {
		reasons := []string{}
		if systemExtended {
			reasons = append(reasons, "extended:systemMessage")
		}
		if !sameValue(headerFieldValue(before, "systemMessageUpdates"), headerFieldValue(after, "systemMessageUpdates")) {
			reasons = append(reasons, appendedUpdates)
		}
		if !sameValue(headerFieldValue(before, "tools"), headerFieldValue(after, "tools")) {
			reasons = append(reasons, appendedTools)
		}
		return CachePrefixVerdict{State: CachePrefixPassthrough, Reasons: reasons}
	}

	reasons := []string{}
	reasons = append(reasons, frozenChanges...)
	if !updatesExtended {
		reasons = append(reasons, "systemMessageUpdates")
	}
	if !toolsExtended {
		reasons = append(reasons, "tools")
	}
	return CachePrefixVerdict{State: CachePrefixInvalidated, Reasons: reasons}
}

func stringsToAny(values []string) []any {
	if len(values) == 0 {
		return nil
	}
	out := make([]any, len(values))
	for i, value := range values {
		out[i] = value
	}
	return out
}

// ClassifyCachePrefix 比较即将发送的请求前缀与上一次请求，命名移动的字段。
// 没有可比较对象且未重写历史时返回 nil（会话首个请求，不是第四种状态）。
func ClassifyCachePrefix(previous *RequestHeader, current RequestHeader, historyRewritten ...bool) *CachePrefixVerdict {
	rewritten := false
	if len(historyRewritten) > 0 {
		rewritten = historyRewritten[0]
	}
	if previous == nil {
		if rewritten {
			return &CachePrefixVerdict{State: CachePrefixInvalidated, Reasons: []string{HISTORY_REWRITTEN}}
		}
		return nil
	}
	headerVerdict := compareHeaderPrefix(*previous, current)
	if !rewritten {
		return &headerVerdict
	}
	reasons := append(append([]string{}, headerVerdict.Reasons...), HISTORY_REWRITTEN)
	return &CachePrefixVerdict{State: CachePrefixInvalidated, Reasons: reasons}
}

// SerializeCachePrefix 返回前缀的规范 JSON，作为两次请求比较的标识。
func SerializeCachePrefix(header RequestHeader) string {
	encoded, _ := json.Marshal(CanonicalHeader(header))
	return string(encoded)
}

func shortHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])[:12]
}

// CachePrefixKeys 是前缀及其两半（system、tools）的短哈希。
type CachePrefixKeys struct {
	Prefix string `json:"prefix"`
	System string `json:"system"`
	Tools  string `json:"tools"`
}

// CachePrefixKeys 计算前缀和两个可独立编辑部分的短哈希，便于跨多轮定位命中率下降。
func ComputeCachePrefixKeys(header RequestHeader) CachePrefixKeys {
	canonical := CanonicalHeader(header)
	systemValue := any(nil)
	if canonical.SystemMessage != nil {
		systemValue = *canonical.SystemMessage
	}
	updatesValue := any(nil)
	if len(canonical.SystemMessageUpdates) > 0 {
		updatesValue = canonical.SystemMessageUpdates
	}
	systemEncoded, _ := json.Marshal([]any{systemValue, updatesValue})
	toolsValue := any(nil)
	if len(canonical.Tools) > 0 {
		toolsValue = canonical.Tools
	}
	toolsEncoded, _ := json.Marshal(toolsValue)
	return CachePrefixKeys{
		Prefix: shortHash(SerializeCachePrefix(header)),
		System: shortHash(string(systemEncoded)),
		Tools:  shortHash(string(toolsEncoded)),
	}
}

const scopeKey = "__session__"

var (
	prefixStateMu sync.Mutex
	prefixMemory  = map[string]RequestHeader{}
)

func scopeOrDefault(scope *string) string {
	if scope == nil {
		return scopeKey
	}
	return *scope
}

// RememberCachePrefix 记住上一次请求的前缀，按提示缓存 key 分域。
func RememberCachePrefix(scope *string, header RequestHeader) {
	prefixStateMu.Lock()
	defer prefixStateMu.Unlock()
	prefixMemory[scopeOrDefault(scope)] = header
}

// RecallCachePrefix 读取指定域记住的前缀。
func RecallCachePrefix(scope *string) *RequestHeader {
	prefixStateMu.Lock()
	defer prefixStateMu.Unlock()
	if header, ok := prefixMemory[scopeOrDefault(scope)]; ok {
		copied := header
		return &copied
	}
	return nil
}

// ForgetCachePrefixes 清空所有记住的前缀。
func ForgetCachePrefixes() {
	prefixStateMu.Lock()
	defer prefixStateMu.Unlock()
	prefixMemory = map[string]RequestHeader{}
}

// AttributeCacheMissOptions 是 AttributeCacheMiss 的入参。
type AttributeCacheMissOptions struct {
	Verdict         *CachePrefixVerdict
	CacheReadTokens int
	InputTokens     int
}

// AttributeCacheMiss 归因一次零缓存读取：前缀相同却没读到缓存，是 provider 的问题。
func AttributeCacheMiss(options AttributeCacheMissOptions) *CacheMissOwner {
	if options.Verdict == nil || options.CacheReadTokens > 0 || options.InputTokens < MIN_CACHEABLE_PREFIX_TOKENS {
		return nil
	}
	owner := CacheMissProvider
	if options.Verdict.State == CachePrefixInvalidated {
		owner = CacheMissPrefix
	}
	return &owner
}
