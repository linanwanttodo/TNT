// 提示缓存失效检测：给请求中稳定部分（system 消息、工具定义、模型）打指纹，
// 前缀字节一变，提供方整段缓存就失效；本模块告诉调用方是哪里变了。
//
// 来源：core/util/cacheBreakDetection.ts
package util

import (
	"container/list"
	"encoding/json"
	"fmt"
	"sync"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/core"
)

// HashString 是 djb2 变体，够小且无依赖；不是安全哈希。
// 按 UTF-16 码元计算以与 JS 的 charCodeAt 结果一致。
func HashString(value string) int32 {
	var hash int32 = 5381
	for _, unit := range utf16.Encode([]rune(value)) {
		hash = (hash << 5) + hash + int32(unit)
	}
	return hash
}

// CacheFingerprint 是一次请求稳定部分的指纹。
type CacheFingerprint struct {
	SystemHash    int32
	ToolsHash     int32
	Model         string
	ToolNames     []string
	PerToolHashes map[string]int32
}

// BuildCacheFingerprint 为 system 消息与工具定义生成指纹（忽略每轮都会变的用户消息）。
func BuildCacheFingerprint(messages []core.ChatMessage, tools []core.Tool, model string) CacheFingerprint {
	var systemParts []string
	for _, message := range messages {
		if message.Role == "system" {
			systemParts = append(systemParts, renderChatMessageInline(message))
		}
	}
	systemText := joinLines(systemParts)

	toolNames := make([]string, 0, len(tools))
	perToolHashes := make(map[string]int32, len(tools))
	toolDescriptors := make([]string, 0, len(tools))
	for _, tool := range tools {
		name := tool.Function.Name
		toolNames = append(toolNames, name)
		params := tool.Function.Parameters
		if params == nil {
			params = map[string]any{}
		}
		encodedParams, _ := json.Marshal(params)
		perToolHashes[name] = HashString(
			fmt.Sprintf("%s|%s", tool.Function.Description, string(encodedParams)),
		)
		toolDescriptors = append(toolDescriptors, fmt.Sprintf("%s:%d", name, perToolHashes[name]))
	}

	return CacheFingerprint{
		SystemHash: HashString(systemText),
		// 工具顺序对提供方有影响，所以按顺序折叠进哈希。
		ToolsHash:     HashString(joinComma(toolDescriptors)),
		Model:         model,
		ToolNames:     toolNames,
		PerToolHashes: perToolHashes,
	}
}

// CacheBreakReason 是缓存失效原因。
type CacheBreakReason string

const (
	CacheBreakSystemPrompt CacheBreakReason = "system_prompt"
	CacheBreakTools        CacheBreakReason = "tools"
	CacheBreakModel        CacheBreakReason = "model"
)

// CacheBreak 描述为什么缓存前缀失效。
type CacheBreak struct {
	Reason CacheBreakReason
	// ChangedTools 是定义发生变化的工具名（仅 tools 原因时有值）。
	ChangedTools []string
}

// DetectCacheBreak 比较两个指纹；前缀未变返回 nil。
func DetectCacheBreak(previous *CacheFingerprint, current CacheFingerprint) *CacheBreak {
	if previous == nil {
		return nil
	}
	if previous.Model != current.Model {
		return &CacheBreak{Reason: CacheBreakModel}
	}
	if previous.SystemHash != current.SystemHash {
		return &CacheBreak{Reason: CacheBreakSystemPrompt}
	}
	if previous.ToolsHash != current.ToolsHash {
		var changed []string
		for name := range current.PerToolHashes {
			if previous.PerToolHashes[name] != current.PerToolHashes[name] {
				changed = append(changed, name)
			}
		}
		return &CacheBreak{Reason: CacheBreakTools, ChangedTools: changed}
	}
	return nil
}

// CacheBreakFingerprintLimit 是每会话指纹表的容量。
const CacheBreakFingerprintLimit = 64

var (
	cacheFingerprintMu    sync.Mutex
	cacheFingerprints     = make(map[string]CacheFingerprint)
	cacheFingerprintOrder = list.New()
)

// CacheBreakConversationKey 用解析后的模型加首条用户消息标识对话：
// 两者在对话各轮之间稳定，而不同对话几乎不会共享开场白，
// 所以同一模型的两个对话不会互相覆盖指纹、报出幻影前缀变化。
func CacheBreakConversationKey(messages []core.ChatMessage, model string) string {
	var openerText string
	for _, message := range messages {
		if message.Role == "user" {
			openerText = renderChatMessageInline(message)
			break
		}
	}
	return fmt.Sprintf("%s:%d", model, HashString(openerText))
}

// CompareStoredCacheFingerprint 与该对话 key 已存的指纹比较，并保存新指纹。
func CompareStoredCacheFingerprint(key string, fingerprint CacheFingerprint) *CacheBreak {
	cacheFingerprintMu.Lock()
	defer cacheFingerprintMu.Unlock()

	var previous *CacheFingerprint
	if stored, ok := cacheFingerprints[key]; ok {
		previous = &stored
	}
	cacheBreak := DetectCacheBreak(previous, fingerprint)
	if _, exists := cacheFingerprints[key]; exists {
		// 更新已存在的 key 不改变插入顺序（与 JS Map.set 一致）。
		cacheFingerprints[key] = fingerprint
	} else {
		cacheFingerprints[key] = fingerprint
		cacheFingerprintOrder.PushBack(key)
	}
	if len(cacheFingerprints) > CacheBreakFingerprintLimit {
		if oldest := cacheFingerprintOrder.Front(); oldest != nil {
			cacheFingerprintOrder.Remove(oldest)
			delete(cacheFingerprints, oldest.Value.(string))
		}
	}
	return cacheBreak
}

func joinLines(parts []string) string {
	result := ""
	for i, part := range parts {
		if i > 0 {
			result += "\n"
		}
		result += part
	}
	return result
}

func joinComma(parts []string) string {
	result := ""
	for i, part := range parts {
		if i > 0 {
			result += ","
		}
		result += part
	}
	return result
}
