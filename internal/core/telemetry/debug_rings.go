// 浏览器开发者面板背后的每会话有界调试环（轮次与网络记录），只在内存里。
//
// 来源：core/telemetry/debugRings.ts
package telemetry

import (
	"fmt"
	"sync"
	"time"
)

const (
	maxRoundsPerConversation  = 200
	maxNetworkPerConversation = 100
	maxDebugConversations     = 16
)

// DebugSections 是请求输入按内容类别估算的 token 拆分。
type DebugSections struct {
	System    float64 `json:"system"`
	Tools     float64 `json:"tools"`
	Messages  float64 `json:"messages"`
	HookNotes float64 `json:"hookNotes"`
}

// DebugRound 是带分节估算的调试轮次。
type DebugRound struct {
	SessionDebugRound
	Sections *DebugSections `json:"sections,omitempty"`
}

type conversationRounds struct {
	rounds    []DebugRound
	nextIndex int
}

var (
	debugRingsMu          sync.Mutex
	roundsByConversation  = map[string]*conversationRounds{}
	roundsOrder           = []string{}
	networkByConversation = map[string][]SessionDebugNetworkEntry{}
	networkOrder          = []string{}
	networkSequence       int64
)

// evictOldestLocked 有界保存会话数量；Go map 无插入顺序，用顺序切片记录最旧会话。
func evictOldestLocked(order *[]string, size int, remove func(key string)) {
	for size >= maxDebugConversations && len(*order) > 0 {
		oldest := (*order)[0]
		*order = (*order)[1:]
		remove(oldest)
		size--
	}
}

func pushBounded[T any](list []T, entry T, limit int) []T {
	list = append(list, entry)
	if len(list) > limit {
		list = list[len(list)-limit:]
	}
	return list
}

// RecordDebugRound 记录一轮调试请求；key 是会话的 prompt cache key。
func RecordDebugRound(key string, round DebugRound) {
	if key == "" {
		return
	}
	debugRingsMu.Lock()
	defer debugRingsMu.Unlock()
	conversation, ok := roundsByConversation[key]
	if !ok {
		evictOldestLocked(&roundsOrder, len(roundsByConversation), func(oldest string) {
			delete(roundsByConversation, oldest)
		})
		conversation = &conversationRounds{rounds: []DebugRound{}}
		roundsByConversation[key] = conversation
		roundsOrder = append(roundsOrder, key)
	}
	conversation.nextIndex++
	requestIndex := conversation.nextIndex
	eventKey := fmt.Sprintf("%s#%d", key, requestIndex)
	round.EventKey = eventKey
	round.RequestID = eventKey
	round.RequestIndex = requestIndex
	round.RecordedAt = time.Now().UnixMilli()
	conversation.rounds = pushBounded(conversation.rounds, round, maxRoundsPerConversation)
}

// ReadDebugRounds 按从旧到新返回轮次；limit<=0 时使用默认上限。
func ReadDebugRounds(key string, limit int) []DebugRound {
	if limit <= 0 {
		limit = maxRoundsPerConversation
	}
	debugRingsMu.Lock()
	defer debugRingsMu.Unlock()
	conversation, ok := roundsByConversation[key]
	if !ok {
		return []DebugRound{}
	}
	rounds := conversation.rounds
	start := len(rounds) - limit
	if start < 0 {
		start = 0
	}
	return append([]DebugRound{}, rounds[start:]...)
}

// NetworkDebugFact 是网络调试事实输入。
type NetworkDebugFact struct {
	StatusType   SessionDebugNetworkStatusType
	ModelID      *string
	ProviderKind *string
	QuerySource  *string
	Attempt      *int
	MaxAttempts  *int
	Retryable    *bool
	StatusCode   *int
	DurationMs   *float64
	DelayMs      *float64
	IdleMs       *float64
	ErrorClass   *string
	Reason       *string
	Message      *string
}

// RecordNetworkDebug 记录一条网络调试事实。
func RecordNetworkDebug(key string, fact NetworkDebugFact) {
	if key == "" {
		return
	}
	debugRingsMu.Lock()
	defer debugRingsMu.Unlock()
	entries, ok := networkByConversation[key]
	if !ok {
		evictOldestLocked(&networkOrder, len(networkByConversation), func(oldest string) {
			delete(networkByConversation, oldest)
		})
		entries = []SessionDebugNetworkEntry{}
		networkByConversation[key] = entries
		networkOrder = append(networkOrder, key)
	}
	networkSequence++
	recordedAt := time.Now().UnixMilli()
	identity := fmt.Sprintf("%s:net:%d", key, networkSequence)
	entry := SessionDebugNetworkEntry{
		EventKey:            identity,
		TraceID:             identity,
		RecordedAt:          recordedAt,
		StatusType:          fact.StatusType,
		Timestamp:           time.UnixMilli(recordedAt).UTC().Format("2006-01-02T15:04:05.000Z"),
		RequestHeaders:      map[string]string{},
		ResponseHeaders:     map[string]string{},
		RequestHeaderCount:  0,
		ResponseHeaderCount: 0,
	}
	if fact.ModelID != nil {
		entry.ModelID = *fact.ModelID
	}
	if fact.ProviderKind != nil {
		entry.ProviderKind = *fact.ProviderKind
	}
	if fact.QuerySource != nil {
		entry.QuerySource = *fact.QuerySource
	}
	if fact.Attempt != nil {
		entry.Attempt = fact.Attempt
	}
	if fact.MaxAttempts != nil {
		entry.MaxAttempts = fact.MaxAttempts
	}
	if fact.Retryable != nil {
		entry.Retryable = fact.Retryable
	}
	if fact.StatusCode != nil {
		entry.StatusCode = fact.StatusCode
	}
	if fact.DurationMs != nil {
		entry.DurationMs = fact.DurationMs
	}
	if fact.DelayMs != nil {
		entry.DelayMs = fact.DelayMs
	}
	if fact.IdleMs != nil {
		entry.IdleMs = fact.IdleMs
	}
	if fact.ErrorClass != nil {
		entry.ErrorClass = *fact.ErrorClass
	}
	if fact.Reason != nil {
		entry.Reason = *fact.Reason
	}
	if fact.Message != nil {
		entry.Message = *fact.Message
	}
	entries = pushBounded(entries, entry, maxNetworkPerConversation)
	networkByConversation[key] = entries
}

// ReadNetworkDebug 按从新到旧返回网络记录；limit<=0 时使用默认上限。
func ReadNetworkDebug(key string, limit int) []SessionDebugNetworkEntry {
	if limit <= 0 {
		limit = maxNetworkPerConversation
	}
	debugRingsMu.Lock()
	defer debugRingsMu.Unlock()
	entries := networkByConversation[key]
	if len(entries) == 0 {
		return []SessionDebugNetworkEntry{}
	}
	start := len(entries) - limit
	if start < 0 {
		start = 0
	}
	tail := entries[start:]
	out := make([]SessionDebugNetworkEntry, len(tail))
	for i := range tail {
		out[i] = tail[len(tail)-1-i]
	}
	return out
}

// ResetDebugRings 清空所有调试环（测试用）。
func ResetDebugRings() {
	debugRingsMu.Lock()
	defer debugRingsMu.Unlock()
	roundsByConversation = map[string]*conversationRounds{}
	roundsOrder = []string{}
	networkByConversation = map[string][]SessionDebugNetworkEntry{}
	networkOrder = []string{}
	networkSequence = 0
}
