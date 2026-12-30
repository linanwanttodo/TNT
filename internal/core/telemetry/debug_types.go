// 调试环记录的数据形状与输出 token 速率计算。
//
// 来源：core/telemetry/debugTypes.ts
package telemetry

import "math"

// DebugUsage 是一次请求的 token 用量。
type DebugUsage struct {
	InputTokens            *int `json:"inputTokens,omitempty"`
	OutputTokens           *int `json:"outputTokens,omitempty"`
	TotalTokens            *int `json:"totalTokens,omitempty"`
	ReasoningTokens        *int `json:"reasoningTokens,omitempty"`
	CachedInputTokens      *int `json:"cachedInputTokens,omitempty"`
	CachedWriteInputTokens *int `json:"cachedWriteInputTokens,omitempty"`
}

// SessionDebugRound 是一轮请求的调试记录。
type SessionDebugRound struct {
	EventKey             string     `json:"eventKey"`
	RequestID            string     `json:"requestId"`
	RequestIndex         int        `json:"requestIndex"`
	RecordedAt           int64      `json:"recordedAt"`
	Usage                DebugUsage `json:"usage"`
	HitRate              *float64   `json:"hitRate"`
	GenerationDurationMs *float64   `json:"generationDurationMs"`
	TokensPerSecond      *float64   `json:"tokensPerSecond"`
	AgentType            string     `json:"agentType,omitempty"`
	IsCompacting         bool       `json:"isCompacting,omitempty"`
	Sections             any        `json:"sections,omitempty"`
}

// SessionDebugNetworkStatusType 是网络调试状态类型。
type SessionDebugNetworkStatusType string

const (
	NetworkStatusModelRequestStarted   SessionDebugNetworkStatusType = "model_request_started"
	NetworkStatusModelRequestCompleted SessionDebugNetworkStatusType = "model_request_completed"
	NetworkStatusModelRequestFailed    SessionDebugNetworkStatusType = "model_request_failed"
	NetworkStatusModelRetryScheduled   SessionDebugNetworkStatusType = "model_retry_scheduled"
	NetworkStatusModelStreamStalled    SessionDebugNetworkStatusType = "model_stream_stalled"
)

// SessionDebugNetworkEntry 是一条网络调试记录。
type SessionDebugNetworkEntry struct {
	EventKey            string                        `json:"eventKey"`
	TraceID             string                        `json:"traceId"`
	RecordedAt          int64                         `json:"recordedAt"`
	StatusType          SessionDebugNetworkStatusType `json:"statusType"`
	RequestID           string                        `json:"requestId,omitempty"`
	ProviderID          string                        `json:"providerId,omitempty"`
	ModelID             string                        `json:"modelId,omitempty"`
	ProviderKind        string                        `json:"providerKind,omitempty"`
	Transport           string                        `json:"transport,omitempty"`
	BaseURL             string                        `json:"baseURL,omitempty"`
	QuerySource         string                        `json:"querySource,omitempty"`
	QueryID             string                        `json:"queryId,omitempty"`
	Timestamp           string                        `json:"timestamp,omitempty"`
	Attempt             *int                          `json:"attempt,omitempty"`
	MaxAttempts         *int                          `json:"maxAttempts,omitempty"`
	NextAttempt         *int                          `json:"nextAttempt,omitempty"`
	Retryable           *bool                         `json:"retryable,omitempty"`
	StatusCode          *int                          `json:"statusCode,omitempty"`
	DurationMs          *float64                      `json:"durationMs,omitempty"`
	DelayMs             *float64                      `json:"delayMs,omitempty"`
	IdleMs              *float64                      `json:"idleMs,omitempty"`
	TimeoutMs           *float64                      `json:"timeoutMs,omitempty"`
	ErrorClass          string                        `json:"errorClass,omitempty"`
	Reason              string                        `json:"reason,omitempty"`
	Message             string                        `json:"message,omitempty"`
	RequestHeaders      map[string]string             `json:"requestHeaders"`
	ResponseHeaders     map[string]string             `json:"responseHeaders"`
	RequestHeaderCount  int                           `json:"requestHeaderCount"`
	ResponseHeaderCount int                           `json:"responseHeaderCount"`
}

// CalculateOutputTps 计算输出 token 速率；未知值不能用请求总耗时替代。
func CalculateOutputTps(outputTokens *int, generationDurationMs *float64) *float64 {
	if outputTokens == nil || *outputTokens < 0 || generationDurationMs == nil {
		return nil
	}
	duration := *generationDurationMs
	if math.IsNaN(duration) || math.IsInf(duration, 0) || duration <= 0 {
		return nil
	}
	tps := float64(*outputTokens) * 1000 / duration
	if math.IsNaN(tps) || math.IsInf(tps, 0) {
		return nil
	}
	return &tps
}
