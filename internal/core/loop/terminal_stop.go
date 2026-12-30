// 非正常收尾轮次的分类：provider/网络/模型截断流与正常完成要区分，
// 以便循环只重试值得重试的轮次、对不值得重试的立即停下。
//
// 来源：core/loop/terminalStop.ts
package loop

import (
	"regexp"

	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// streamStallPatterns 是各 provider 真实用过的流提前结束措辞。
var streamStallPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)stream stall`),
	regexp.MustCompile(`(?i)stream closed with error code\s+nghttp2_(?:internal_error|refused_stream)`),
	regexp.MustCompile(`(?i)nghttp2_(?:internal_error|refused_stream)`),
	regexp.MustCompile(`(?i)HTTP2(?:StreamReset|RefusedStream)`),
}

// missingTerminalEventPatterns 是 provider 应发但有时漏掉的终结事件措辞。
var missingTerminalEventPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)missing\s+finish_reason`),
	regexp.MustCompile(`(?i)terminal response event`),
	regexp.MustCompile(`(?i)terminal completion event`),
	regexp.MustCompile(`turnEnded`),
}

// TerminalStopKind 是轮次结束方式分类。
type TerminalStopKind string

const (
	// TerminalStopOK 正常完成。
	TerminalStopOK TerminalStopKind = "ok"
	// TerminalStopStreamStall provider 在终结事件前截断流。
	TerminalStopStreamStall TerminalStopKind = "stream_stall"
	// TerminalStopMissingTerminalEvent provider 报错指向缺失的终结事件。
	TerminalStopMissingTerminalEvent TerminalStopKind = "missing_terminal_event"
	// TerminalStopContextOverflow provider 因上下文超长拒绝请求。
	TerminalStopContextOverflow TerminalStopKind = "context_overflow"
	// TerminalStopEmptyResponse 模型什么都没返回。
	TerminalStopEmptyResponse TerminalStopKind = "empty_response"
	// TerminalStopMalformedToolCall 模型的工具调用无法解析。
	TerminalStopMalformedToolCall TerminalStopKind = "malformed_tool_call"
	// TerminalStopToolStop 工具要求结束轮次。
	TerminalStopToolStop TerminalStopKind = "tool_stop"
)

// IsRefusalBeforeWork 判断 provider 是否直接拒绝了请求而没有开始工作：
// HTTP 错误状态或长度投诉意味着 prompt 没变成补全，会话不应把这一轮算作"用量丢失"。
// 传输故障、卡流或中止相反：请求已被受理，只是 token 数没到。
func IsRefusalBeforeWork(err error) bool {
	if err == nil {
		return false
	}
	if utils.IsContextLengthError(err) {
		return true
	}
	if statusErr, ok := err.(interface{ HTTPStatus() int }); ok {
		return statusErr.HTTPStatus() > 0
	}
	if statusErr, ok := err.(interface{ Status() int }); ok {
		return statusErr.Status() > 0
	}
	if statusErr, ok := err.(interface{ StatusCode() int }); ok {
		return statusErr.StatusCode() > 0
	}
	return false
}

// MaxRetriesPerKind 是单个用户轮次内同一类错误最多重试次数。
const MaxRetriesPerKind = 3

// ClassifyStreamError 对流错误分类。上下文超长检查在传输模式之前：
// 点名窗口的拒绝是 provider 在回答，不是截断流。
func ClassifyStreamError(err error) TerminalStopKind {
	if err == nil {
		return TerminalStopOK
	}
	text := err.Error()
	if utils.IsContextLengthError(err) {
		return TerminalStopContextOverflow
	}
	for _, pattern := range streamStallPatterns {
		if pattern.MatchString(text) {
			return TerminalStopStreamStall
		}
	}
	for _, pattern := range missingTerminalEventPatterns {
		if pattern.MatchString(text) {
			return TerminalStopMissingTerminalEvent
		}
	}
	return TerminalStopOK
}

// IsRetryableStop 判断该结束分类是否值得重试：只有两种传输层故障值得重试；
// 空回复或畸形工具调用是模型的决定，重发通常复现；上下文溢出必须先压缩历史。
func IsRetryableStop(kind TerminalStopKind) bool {
	return kind == TerminalStopStreamStall || kind == TerminalStopMissingTerminalEvent
}

// OverflowRecoveries 是一轮内上下文拒绝后压缩重发的次数上限。
const OverflowRecoveries = 2

// TerminalStopTracker 按轮次统计各分类的重试次数。
type TerminalStopTracker struct {
	retries map[TerminalStopKind]int
	order   []TerminalStopKind
}

// NewTerminalStopTracker 创建追踪器。
func NewTerminalStopTracker() *TerminalStopTracker {
	return &TerminalStopTracker{retries: map[TerminalStopKind]int{}}
}

// ShouldRetry 记一次出现并报告是否还能重试该分类。
func (t *TerminalStopTracker) ShouldRetry(kind TerminalStopKind) bool {
	if !IsRetryableStop(kind) {
		return false
	}
	used := t.retries[kind]
	if used >= MaxRetriesPerKind {
		return false
	}
	if _, ok := t.retries[kind]; !ok {
		t.order = append(t.order, kind)
	}
	t.retries[kind] = used + 1
	return true
}

// RetriesUsed 返回该分类已用掉的重试次数。
func (t *TerminalStopTracker) RetriesUsed(kind TerminalStopKind) int {
	return t.retries[kind]
}

// ExhaustedKind 返回预算耗尽的分类（若有）。
func (t *TerminalStopTracker) ExhaustedKind() *TerminalStopKind {
	for _, kind := range t.order {
		if IsRetryableStop(kind) && t.retries[kind] >= MaxRetriesPerKind {
			k := kind
			return &k
		}
	}
	return nil
}

// ResetForNewTurn 清空统计。
func (t *TerminalStopTracker) ResetForNewTurn() {
	t.retries = map[TerminalStopKind]int{}
	t.order = nil
}
