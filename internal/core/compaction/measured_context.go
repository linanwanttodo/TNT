// provider 自报的请求测量值：保留上一轮的真实输入 token 数，
// 下一轮只需补上新增尾部，不必重新编码整段历史。
//
// 来源：core/compaction/measuredContext.ts
package compaction

import (
	"container/list"
	"encoding/json"
	"math"
	"sync"
)

// MeasuredRequest 是一次请求的测量记录。
type MeasuredRequest struct {
	// PromptTokens 是该请求 provider 上报的输入 token。
	PromptTokens int
	// HistoryLength 是该请求携带的历史条目数。
	HistoryLength int
	// PrefixKey 是该请求发送时使用的前缀 key。
	PrefixKey string
}

const maxMeasuredRecords = 32

var (
	measuredMu       sync.Mutex
	measuredByPrefix = map[string]MeasuredRequest{}
	measuredKeyOrder = list.New()
)

// RecordMeasuredRequest 按前缀 key 记录测量值；容量满时淘汰最早插入的 key（重设已有 key 不改变顺序）。
func RecordMeasuredRequest(prefixKey string, record MeasuredRequest) {
	measuredMu.Lock()
	defer measuredMu.Unlock()
	if _, exists := measuredByPrefix[prefixKey]; exists {
		measuredByPrefix[prefixKey] = record
		return
	}
	if len(measuredByPrefix) >= maxMeasuredRecords {
		if oldest := measuredKeyOrder.Front(); oldest != nil {
			measuredKeyOrder.Remove(oldest)
			delete(measuredByPrefix, oldest.Value.(string))
		}
	}
	measuredByPrefix[prefixKey] = record
	measuredKeyOrder.PushBack(prefixKey)
}

// MeasuredRequestFor 读取指定前缀 key 的测量记录。
func MeasuredRequestFor(prefixKey string) *MeasuredRequest {
	if prefixKey == "" {
		return nil
	}
	measuredMu.Lock()
	defer measuredMu.Unlock()
	if record, ok := measuredByPrefix[prefixKey]; ok {
		copied := record
		return &copied
	}
	return nil
}

func parsePromptTokens(value any) (int, bool) {
	switch v := value.(type) {
	case int:
		return v, true
	case int64:
		return int(v), true
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return int(v), true
	case json.Number:
		f, err := v.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return int(f), true
	case string:
		parsed, ok := parsePromptTokensString(v)
		if ok {
			return parsed, true
		}
	}
	return 0, false
}

func parsePromptTokensString(raw string) (int, bool) {
	encoded, _ := json.Marshal(raw)
	var number float64
	if err := json.Unmarshal(encoded, &number); err != nil {
		return 0, false
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return int(number), true
}

// NoteMeasuredRequest 记录刚发出的请求的 provider 测量值；缺失或非正数不记录。
func NoteMeasuredRequest(prefixKey string, promptTokens any, historyLength int) {
	if prefixKey == "" {
		return
	}
	tokens, ok := parsePromptTokens(promptTokens)
	if !ok || tokens <= 0 {
		return
	}
	RecordMeasuredRequest(prefixKey, MeasuredRequest{
		PromptTokens:  tokens,
		HistoryLength: historyLength,
		PrefixKey:     prefixKey,
	})
}

// MeasuredInputTokensInput 是 MeasuredInputTokens 的入参。
type MeasuredInputTokensInput struct {
	HistoryLength int
	PrefixKey     string
	// TailTokens 是测量请求之后新增条目的 token 数。
	TailTokens int
}

// MeasuredInputTokens 预测下一次请求的输入 token 数；测量不可信时返回 nil。
func MeasuredInputTokens(record *MeasuredRequest, current MeasuredInputTokensInput) *int {
	if record == nil {
		return nil
	}
	// 前缀不同意味着系统消息或工具集被改写，旧测量不再描述新请求。
	if current.PrefixKey == "" || current.PrefixKey != record.PrefixKey {
		return nil
	}
	// 条目变少意味着历史在记录下面被重写（压缩、回退、恢复分支）。
	if current.HistoryLength < record.HistoryLength {
		return nil
	}
	total := record.PromptTokens + current.TailTokens
	return &total
}

// ClearMeasuredRequests 清空所有测量（测试隔离用）。
func ClearMeasuredRequests() {
	measuredMu.Lock()
	defer measuredMu.Unlock()
	measuredByPrefix = map[string]MeasuredRequest{}
	measuredKeyOrder.Init()
}
