// 摘要请求的前缀保持：原样重放历史并在末尾追加指令，
// 让 provider 已缓存的前缀仍是本次请求的前缀，避免整段缓存失效。
//
// 来源：core/compaction/prefixPreservation.ts
package compaction

import (
	"encoding/json"
	"reflect"

	"github.com/linanwanttodo/TNT/internal/core"
)

// PrefixPreservingHistory 是保持前缀的摘要请求构造结果。
type PrefixPreservingHistory struct {
	// History 是发给模型的历史，末尾是指令。
	History []core.ChatHistoryItem
	// ReusablePrefixLength 是原样保留的前导条目数（可复用前缀）。
	ReusablePrefixLength int
}

// BuildSummaryRequest 在历史末尾追加一条 user 指令，不改动之前任何条目。
// 工具定义由请求另行提供，不在这里处理。
func BuildSummaryRequest(history []core.ChatHistoryItem, instruction string) PrefixPreservingHistory {
	next := make([]core.ChatHistoryItem, 0, len(history)+1)
	next = append(next, history...)
	next = append(next, core.ChatHistoryItem{
		Message: core.ChatMessage{
			Role:    "user",
			Content: instruction,
		},
		ContextItems: []core.ContextItemWithID{},
	})
	return PrefixPreservingHistory{History: next, ReusablePrefixLength: len(history)}
}

func historyItemEqual(a, b core.ChatHistoryItem) bool {
	encodedA, errA := json.Marshal(a)
	encodedB, errB := json.Marshal(b)
	if errA != nil || errB != nil {
		return reflect.DeepEqual(a, b)
	}
	var decodedA, decodedB any
	if err := json.Unmarshal(encodedA, &decodedA); err != nil {
		return false
	}
	if err := json.Unmarshal(encodedB, &decodedB); err != nil {
		return false
	}
	return reflect.DeepEqual(decodedA, decodedB)
}

// IsPrefixReusable 判断上一次请求的前缀是否仍原样位于下一次请求的开头。
func IsPrefixReusable(previous, next []core.ChatHistoryItem) bool {
	if len(next) < len(previous) {
		return false
	}
	for i := range previous {
		if !historyItemEqual(previous[i], next[i]) {
			return false
		}
	}
	return true
}
