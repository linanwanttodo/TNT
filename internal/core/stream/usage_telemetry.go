// 每轮请求的用量、成本与缓存记账：汇总流式遥测、回合账本、使用日志、
// 缓存命中率守卫和缓存断点报告。
//
// 来源：core/stream/usageTelemetry.ts
package stream

import (
	"context"
	"encoding/json"
	"math"
	"reflect"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/cache"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/usage"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/packages/openai_adapters/apis"
)

// TurnUsageSnapshot 是一个回合（或委托 agent）用量账本的一行。
type TurnUsageSnapshot struct {
	InputTokens      int     `json:"inputTokens"`
	OutputTokens     int     `json:"outputTokens"`
	CacheReadTokens  int     `json:"cacheReadTokens"`
	CacheWriteTokens int     `json:"cacheWriteTokens"`
	Cost             float64 `json:"cost"`
	Rounds           int     `json:"rounds"`
	// AgentType 是该行所属的派发 agent。
	AgentType *string `json:"agentType,omitempty"`
	// SessionID 是 agent 运行所属会话。
	SessionID *string `json:"sessionId,omitempty"`
	// SystemPromptRewritten 表示该行有轮次重写了系统提示词。
	SystemPromptRewritten bool `json:"systemPromptRewritten,omitempty"`
	// ContentSections 是输入 token 的本地估算分布（各轮累加）。
	ContentSections *ContentSections `json:"contentSections,omitempty"`
}

// SessionUsageMeta 是会话账本单条请求的元信息。
type SessionUsageMeta struct {
	AgentType             *string `json:"agentType,omitempty"`
	SessionID             *string `json:"sessionId,omitempty"`
	SystemPromptRewritten bool    `json:"systemPromptRewritten,omitempty"`
}

// StreamTelemetryRecorder 是遥测服务的接线点（batch 09 telemetryService 落盘后注入）；
// 未注入时为空操作。
type StreamTelemetryRecorder struct {
	RecordTokenUsage   func(tokens int, kind string, model string)
	RecordCost         func(cost float64, model string)
	RecordResponseTime func(durationMs float64, model string, label string, hasTools bool)
	LogAPIRequest      func(payload map[string]any)
	LogToolResult      func(payload map[string]any)
}

// StreamTelemetry 是全包共享的遥测接线点。
var StreamTelemetry = &StreamTelemetryRecorder{}

func (r *StreamTelemetryRecorder) tokenUsage(tokens int, kind string, model string) {
	if r != nil && r.RecordTokenUsage != nil {
		r.RecordTokenUsage(tokens, kind, model)
	}
}

func (r *StreamTelemetryRecorder) cost(cost float64, model string) {
	if r != nil && r.RecordCost != nil {
		r.RecordCost(cost, model)
	}
}

func (r *StreamTelemetryRecorder) responseTime(durationMs float64, model string, label string, hasTools bool) {
	if r != nil && r.RecordResponseTime != nil {
		r.RecordResponseTime(durationMs, model, label, hasTools)
	}
}

func (r *StreamTelemetryRecorder) apiRequest(payload map[string]any) {
	if r != nil && r.LogAPIRequest != nil {
		r.LogAPIRequest(payload)
	}
}

// StreamLogToolResult 记录一次工具调用遥测（供 toolExecution 调用）。
func StreamLogToolResult(payload map[string]any) {
	if StreamTelemetry != nil && StreamTelemetry.LogToolResult != nil {
		StreamTelemetry.LogToolResult(payload)
	}
}

// TrackSessionUsageHook 在宿主未提供会话端口时记录会话用量（batch 14 会话模块接线）。
var TrackSessionUsageHook = func(cost float64, usageValue core.Usage, requestKind string, unpriced bool, meta *SessionUsageMeta) {}

// appendUsageRecordHook 供测试替换 appendUsageRecord 的写入动作；nil 时写默认账本。
var appendUsageRecordHook func(record usage.UsageRecord) bool

// 各会话最近轮次的命中率，用于下限判断。
var (
	cacheHitRatesMu   sync.Mutex
	cacheHitRates     = map[string][]float64{}
	lastRoundRate     *float64
	reportedFloorMiss = map[string]bool{}
)

func noteCacheHitRate(key string, rate float64) {
	cacheHitRatesMu.Lock()
	defer cacheHitRatesMu.Unlock()
	rates := append(cacheHitRates[key], rate)
	if len(rates) > cache.CacheHitTailRounds {
		rates = rates[len(rates)-cache.CacheHitTailRounds:]
	}
	cacheHitRates[key] = rates
	if len(rates) < cache.CacheHitTailRounds {
		return
	}
	if cache.MeetsCacheHitFloor(rates) {
		// 恢复是下一次断点时的新消息：修好后又退化的会话值得第二次警告。
		delete(reportedFloorMiss, key)
		return
	}
	if reportedFloorMiss[key] {
		return
	}
	reportedFloorMiss[key] = true
	tailRate := 0.0
	if tail := cache.TailCacheHitRate(rates); tail != nil {
		tailRate = *tail
	}
	util.SessionLog.Warn("Cache hit rate below floor", map[string]any{
		"floor":    cache.CacheHitFloor(nil),
		"tailRate": roundTo4(tailRate),
		"rounds":   cache.CacheHitTailRounds,
		"hint":     "TNT_CACHE_HIT_FLOOR overrides the floor for a provider with different cache economics",
	})
}

func forgetCacheHitRates(key string) {
	cacheHitRatesMu.Lock()
	defer cacheHitRatesMu.Unlock()
	delete(cacheHitRates, key)
	delete(reportedFloorMiss, key)
}

func roundTo4(value float64) float64 {
	return math.Round(value*10000) / 10000
}

// CacheTokens 是一轮请求的缓存读写 token（指针区分未上报与 0）。
type CacheTokens struct {
	CacheReadTokens  *int
	CacheWriteTokens *int
}

// usageNumber 从任意数值类型解析一个有限数值。
func usageFloat(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			return v, true
		}
	case float32:
		f := float64(v)
		if !math.IsNaN(f) && !math.IsInf(f, 0) {
			return f, true
		}
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		if f, err := v.Float64(); err == nil {
			return f, true
		}
	}
	return 0, false
}

func usageMap(usageValue any) map[string]any {
	switch value := usageValue.(type) {
	case map[string]any:
		return value
	case *apis.CompletionUsage:
		if value == nil {
			return nil
		}
		return usageMap(*value)
	case apis.CompletionUsage:
		m := map[string]any{
			"prompt_tokens":     float64(value.PromptTokens),
			"completion_tokens": float64(value.CompletionTokens),
			"total_tokens":      float64(value.TotalTokens),
		}
		if value.PromptTokensDetails != nil {
			m["prompt_tokens_details"] = map[string]any{
				"cached_tokens":      float64(value.PromptTokensDetails.CachedTokens),
				"cache_read_tokens":  float64(value.PromptTokensDetails.CacheReadTokens),
				"cache_write_tokens": float64(value.PromptTokensDetails.CacheWriteTokens),
				"audio_tokens":       float64(value.PromptTokensDetails.AudioTokens),
			}
		}
		if value.CompletionTokensDetails != nil {
			m["completion_tokens_details"] = map[string]any{
				"reasoning_tokens":           float64(value.CompletionTokensDetails.ReasoningTokens),
				"accepted_prediction_tokens": float64(value.CompletionTokensDetails.AcceptedPredictionTokens),
				"audio_tokens":               float64(value.CompletionTokensDetails.AudioTokens),
			}
		}
		return m
	}
	return nil
}

func usageNestedMap(usageValue any, key string) map[string]any {
	m := usageMap(usageValue)
	if m == nil {
		return nil
	}
	if nested, ok := m[key].(map[string]any); ok {
		return nested
	}
	return nil
}

func usageInt(usageValue any, key string) (int, bool) {
	m := usageMap(usageValue)
	if m == nil {
		return 0, false
	}
	raw, ok := m[key]
	if !ok || raw == nil {
		return 0, false
	}
	if value, ok := usageFloat(raw); ok {
		return int(value), true
	}
	return 0, false
}

// CacheTokensFrom 读取 usage 中的缓存读写 token，兼容两种命名。
func CacheTokensFrom(usageValue any) CacheTokens {
	details := usageNestedMap(usageValue, "prompt_tokens_details")
	var read *int
	var write *int
	if details != nil {
		for _, key := range []string{"cache_read_tokens", "cached_tokens"} {
			if raw, ok := details[key]; ok && raw != nil {
				if value, ok := usageFloat(raw); ok {
					parsed := int(value)
					read = &parsed
				}
				break
			}
		}
		if raw, ok := details["cache_write_tokens"]; ok && raw != nil {
			if value, ok := usageFloat(raw); ok {
				parsed := int(value)
				write = &parsed
			}
		}
	}
	return CacheTokens{CacheReadTokens: read, CacheWriteTokens: write}
}

// LastRoundCacheRate 返回最近完成轮次的缓存命中率（provider 上报缓存活动时）。
func LastRoundCacheRate() *float64 {
	cacheHitRatesMu.Lock()
	defer cacheHitRatesMu.Unlock()
	if lastRoundRate == nil {
		return nil
	}
	copied := *lastRoundRate
	return &copied
}

// RoundUsageDims 是一轮 provider 用量可带入账本的维度。
type RoundUsageDims struct {
	AgentType             *string
	SessionID             *string
	SystemPromptRewritten bool
	ContentSections       *ContentSections
}

// usageRowMeta 返回会话账本的元信息；完全无维度时返回 nil。
func usageRowMeta(dims RoundUsageDims) *SessionUsageMeta {
	meta := SessionUsageMeta{
		AgentType:             dims.AgentType,
		SessionID:             dims.SessionID,
		SystemPromptRewritten: dims.SystemPromptRewritten,
	}
	if meta.AgentType == nil && meta.SessionID == nil && !meta.SystemPromptRewritten {
		return nil
	}
	return &meta
}

// streamEngineServices 返回 context 中的引擎服务集合；未注入时返回 nil。
func streamEngineServices(ctx context.Context) *engine.EngineServices {
	if ctx == nil {
		ctx = context.Background()
	}
	if services, ok := engine.TryEngineServices(ctx); ok {
		return services
	}
	return nil
}

func usageSessionID(ctx context.Context, hostSessionID string) string {
	if hostSessionID != "" {
		return hostSessionID
	}
	if services := streamEngineServices(ctx); services != nil {
		if services.Session != nil {
			if id := services.Session.SessionID(); id != "" {
				return id
			}
		}
		if services.SessionID != nil {
			if id := services.SessionID(); id != "" {
				return id
			}
		}
		if services.ChatHistory != nil {
			return services.ChatHistory.GetSessionID()
		}
	}
	return ""
}

func modelNameOf(model any) string {
	switch m := model.(type) {
	case string:
		return m
	case map[string]any:
		if name, ok := m["model"].(string); ok {
			return name
		}
	}
	value := reflect.ValueOf(model)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return ""
		}
		value = value.Elem()
	}
	if value.IsValid() && value.Kind() == reflect.Struct {
		if field := value.FieldByName("Model"); field.IsValid() && field.Kind() == reflect.String {
			return field.String()
		}
	}
	return ""
}

// RecordStreamTelemetryOptions 是记录一轮流式遥测的入参。
type RecordStreamTelemetryOptions struct {
	Ctx              context.Context
	RequestStartTime int64
	ResponseEndTime  int64
	InputTokens      int
	OutputTokens     int
	Model            any
	Tools            []any
	FullUsage        any
	// RequestKind 是 "turn"（默认）或 "compaction"。
	RequestKind string
	// AgentType/SessionID 是委托 agent 的行维度。
	AgentType             *string
	SessionID             *string
	SystemPromptRewritten bool
	ContentSections       *ContentSections
}

// RecordStreamTelemetry 汇总一轮请求的用量、成本、遥测并返回成本。
func RecordStreamTelemetry(options RecordStreamTelemetryOptions) float64 {
	requestKind := options.RequestKind
	if requestKind == "" {
		requestKind = "turn"
	}
	dims := RoundUsageDims{
		AgentType:             options.AgentType,
		SessionID:             options.SessionID,
		SystemPromptRewritten: options.SystemPromptRewritten,
		ContentSections:       options.ContentSections,
	}
	totalDuration := float64(options.ResponseEndTime - options.RequestStartTime)
	modelName := modelNameOf(options.Model)

	// 用包含缓存定价的综合价目计算成本。
	var cost float64
	var usageValue core.Usage
	unpriced := false
	cacheTokens := CacheTokensFrom(options.FullUsage)

	if options.FullUsage != nil {
		promptTokens, _ := usageInt(options.FullUsage, "prompt_tokens")
		completionTokens, _ := usageInt(options.FullUsage, "completion_tokens")
		usageValue = core.Usage{
			PromptTokens:     promptTokens,
			CompletionTokens: completionTokens,
		}
		if usageNestedMap(options.FullUsage, "prompt_tokens_details") != nil {
			details := &core.PromptTokensDetail{}
			if cacheTokens.CacheReadTokens != nil {
				details.CachedTokens = *cacheTokens.CacheReadTokens
			}
			if cacheTokens.CacheWriteTokens != nil {
				details.CacheWriteTokens = *cacheTokens.CacheWriteTokens
			}
			usageValue.PromptTokensDetails = details
		}
		if details := usageNestedMap(options.FullUsage, "completion_tokens_details"); details != nil {
			if raw, ok := details["reasoning_tokens"]; ok && raw != nil {
				if value, ok := usageFloat(raw); ok {
					usageValue.CompletionTokensDetails = &core.CompletionTokensDetail{ReasoningTokens: int(value)}
				}
			}
		}

		provider := DetectProvider(modelName)
		costBreakdown := util.CalculateRequestCost(provider, modelName, usageValue)
		if costBreakdown != nil {
			cost = costBreakdown.Cost
		} else {
			// 价目表没有该模型：凭空估算的数字会被当成测量结果，所以成本留空并计数。
			unpriced = true
			cost = 0
			util.SessionLog.Debug("No price for this model; its cost is unknown", map[string]any{
				"model": modelName,
			})
		}
	} else {
		// 没有完整 usage 时只能估算，且不计作模型价目。
		usageValue = core.Usage{
			PromptTokens:     options.InputTokens,
			CompletionTokens: options.OutputTokens,
		}
		cost = CalculateFallbackCost(options.InputTokens, options.OutputTokens)
	}

	actualInputTokens := options.InputTokens
	if value, ok := usageInt(options.FullUsage, "prompt_tokens"); ok {
		actualInputTokens = value
	}
	actualOutputTokens := options.OutputTokens
	if value, ok := usageInt(options.FullUsage, "completion_tokens"); ok {
		actualOutputTokens = value
	}

	StreamTelemetry.tokenUsage(actualInputTokens, "input", modelName)
	StreamTelemetry.tokenUsage(actualOutputTokens, "output", modelName)
	if cacheTokens.CacheReadTokens != nil && *cacheTokens.CacheReadTokens > 0 {
		StreamTelemetry.tokenUsage(*cacheTokens.CacheReadTokens, "cacheRead", modelName)
	}
	if cacheTokens.CacheWriteTokens != nil && *cacheTokens.CacheWriteTokens > 0 {
		StreamTelemetry.tokenUsage(*cacheTokens.CacheWriteTokens, "cacheCreation", modelName)
	}
	if !unpriced {
		StreamTelemetry.cost(cost, modelName)
	}

	usageMeta := usageRowMeta(dims)
	services := streamEngineServices(options.Ctx)
	var hostSession engine.SessionPort
	hostSessionID := ""
	if services != nil {
		hostSession = services.Session
	}
	if hostSession != nil {
		hostSessionID = hostSession.SessionID()
		hostSession.TrackUsage(cost, usageValue, requestKind, unpriced, usageMeta)
	} else {
		TrackSessionUsageHook(cost, usageValue, requestKind, unpriced, usageMeta)
	}

	readTokens := 0
	if cacheTokens.CacheReadTokens != nil {
		readTokens = *cacheTokens.CacheReadTokens
	}
	writeTokens := 0
	if cacheTokens.CacheWriteTokens != nil {
		writeTokens = *cacheTokens.CacheWriteTokens
	}
	record := usage.UsageRecord{
		Timestamp:        time.Now().UnixMilli(),
		SessionID:        usageSessionID(options.Ctx, hostSessionID),
		Model:            modelName,
		InputTokens:      actualInputTokens,
		OutputTokens:     actualOutputTokens,
		CacheReadTokens:  readTokens,
		CacheWriteTokens: writeTokens,
		Cost:             cost,
		Currency:         "USD",
		Estimated:        unpriced || options.FullUsage == nil,
		Unpriced:         unpriced,
	}
	if appendUsageRecordHook != nil {
		appendUsageRecordHook(record)
	} else {
		usage.AppendUsageRecord(record, usage.AppendUsageRecordOptions{})
	}

	StreamTelemetry.responseTime(totalDuration, modelName, "total_response_time", len(options.Tools) > 0)

	apiPayload := map[string]any{
		"model":        modelName,
		"durationMs":   totalDuration,
		"success":      true,
		"inputTokens":  actualInputTokens,
		"outputTokens": actualOutputTokens,
		"costUsd":      cost,
	}
	if dims.AgentType != nil || dims.SessionID != nil {
		apiPayload["agentType"] = dims.AgentType
		apiPayload["sessionId"] = dims.SessionID
	}
	StreamTelemetry.apiRequest(apiPayload)

	return cost
}

func addSections(row *TurnUsageSnapshot, sections *ContentSections) {
	if sections == nil {
		return
	}
	base := ContentSections{System: 0, Tools: 0, Messages: 0, HookNotes: 0}
	if row.ContentSections != nil {
		base = *row.ContentSections
	}
	merged := AddContentSections(base, *sections)
	row.ContentSections = &merged
}

// addRoundUsageOptions 是一轮用量加入回合账本的入参。
type addRoundUsageOptions struct {
	InputTokens  int
	OutputTokens int
	CacheRead    int
	CacheWrite   int
	Cost         float64
	Dims         RoundUsageDims
}

// addRoundUsage 把一轮 provider 用量合入回合账本（主行或 agent 行）。
func addRoundUsage(options addRoundUsageOptions) {
	dims := options.Dims
	AddTurnRound(AgentRowKeyOf(AgentRowDims{AgentType: dims.AgentType, SessionID: dims.SessionID}), func(row TurnUsageSnapshot) TurnUsageSnapshot {
		row.InputTokens += options.InputTokens
		row.OutputTokens += options.OutputTokens
		row.CacheReadTokens += options.CacheRead
		row.CacheWriteTokens += options.CacheWrite
		row.Cost += options.Cost
		row.Rounds++
		addSections(&row, dims.ContentSections)
		if dims.SystemPromptRewritten {
			row.SystemPromptRewritten = true
		}
		if dims.AgentType != nil {
			agentType := *dims.AgentType
			row.AgentType = &agentType
		}
		if dims.SessionID != nil {
			sessionID := *dims.SessionID
			row.SessionID = &sessionID
		}
		return row
	})
}

// CachePrefixComparison 是缓存断点前后的请求头对照。
type CachePrefixComparison struct {
	Previous *cache.RequestHeader
	Current  cache.RequestHeader
}

// RecordRoundAccountingOptions 是一轮请求记账的入参。
type RecordRoundAccountingOptions struct {
	Ctx                   context.Context
	RequestStartTime      int64
	ResponseEndTime       int64
	InputTokens           int
	OutputTokens          int
	Model                 any
	Tools                 []any
	FullUsage             any
	IsCompacting          bool
	PromptCacheKey        *string
	CachePrefixVerdict    *cache.CachePrefixVerdict
	CachePrefixComparison *CachePrefixComparison
	AgentType             *string
	SessionID             *string
	SystemPromptRewritten bool
	ContentSections       *ContentSections
	FirstTokenTime        *int64
}

// RecordRoundAccountingResult 是记账结果。
type RecordRoundAccountingResult struct {
	Cost        float64
	CacheTokens CacheTokens
}

// RecordRoundAccounting 结算一轮请求的账目：遥测、账本、调试事实、缓存行日志、
// 断点评估与状态栏刷新。
func RecordRoundAccounting(options RecordRoundAccountingOptions) RecordRoundAccountingResult {
	requestKind := "turn"
	if options.IsCompacting {
		requestKind = "compaction"
	}
	cost := RecordStreamTelemetry(RecordStreamTelemetryOptions{
		Ctx:                   options.Ctx,
		RequestStartTime:      options.RequestStartTime,
		ResponseEndTime:       options.ResponseEndTime,
		InputTokens:           options.InputTokens,
		OutputTokens:          options.OutputTokens,
		Model:                 options.Model,
		Tools:                 options.Tools,
		FullUsage:             options.FullUsage,
		RequestKind:           requestKind,
		AgentType:             options.AgentType,
		SessionID:             options.SessionID,
		SystemPromptRewritten: options.SystemPromptRewritten,
		ContentSections:       options.ContentSections,
	})
	cacheTokens := CacheTokensFrom(options.FullUsage)
	promptTokens := options.InputTokens
	if value, ok := usageInt(options.FullUsage, "prompt_tokens"); ok {
		promptTokens = value
	}
	completionTokens := options.OutputTokens
	if value, ok := usageInt(options.FullUsage, "completion_tokens"); ok {
		completionTokens = value
	}
	cacheRead := 0
	if cacheTokens.CacheReadTokens != nil {
		cacheRead = *cacheTokens.CacheReadTokens
	}
	cacheWrite := 0
	if cacheTokens.CacheWriteTokens != nil {
		cacheWrite = *cacheTokens.CacheWriteTokens
	}
	addRoundUsage(addRoundUsageOptions{
		InputTokens:  promptTokens,
		OutputTokens: completionTokens,
		CacheRead:    cacheRead,
		CacheWrite:   cacheWrite,
		Cost:         cost,
		Dims: RoundUsageDims{
			AgentType:             options.AgentType,
			SessionID:             options.SessionID,
			SystemPromptRewritten: options.SystemPromptRewritten,
			ContentSections:       options.ContentSections,
		},
	})

	// 给 fullUsage 补上模型与成本（以分为单位），供保存到会话。
	if fullUsage := usageMap(options.FullUsage); fullUsage != nil {
		fullUsage["model"] = modelNameOf(options.Model)
		fullUsage["cost_cents"] = math.Round(cost * 100)
	}

	isCompacting := options.IsCompacting
	RecordDebugRoundFact(RecordDebugRoundFactOptions{
		PromptCacheKey:   options.PromptCacheKey,
		InputTokens:      options.InputTokens,
		OutputTokens:     options.OutputTokens,
		FullUsage:        options.FullUsage,
		CacheRead:        cacheRead,
		CacheWrite:       cacheWrite,
		RequestStartTime: options.RequestStartTime,
		ResponseEndTime:  options.ResponseEndTime,
		FirstTokenTime:   options.FirstTokenTime,
		AgentType:        options.AgentType,
		IsCompacting:     &isCompacting,
		ContentSections:  options.ContentSections,
	})

	cacheSplit := cache.CacheSplitFromUsage(options.FullUsage)
	reportedInput := options.InputTokens
	if value, ok := usageInt(options.FullUsage, "prompt_tokens"); ok {
		reportedInput = value
	}
	if cacheSplit != nil {
		reportedInput = cacheSplit.TotalTokens
	}
	roundRate := cache.CacheHitRateFromTotal(reportedInput, cacheRead, cacheWrite)
	if cacheSplit != nil {
		roundRate = cacheSplit.HitRate
	}
	if reportedInput > 0 {
		missOwner := cache.AttributeCacheMiss(cache.AttributeCacheMissOptions{
			Verdict:         options.CachePrefixVerdict,
			CacheReadTokens: cacheRead,
			InputTokens:     reportedInput,
		})
		prefixState := cache.COLD_PREFIX_STATE
		if options.IsCompacting {
			prefixState = cache.COMPACTION_PREFIX_STATE
		}
		prefixReasons := []string{}
		if options.CachePrefixVerdict != nil {
			prefixState = string(options.CachePrefixVerdict.State)
			prefixReasons = options.CachePrefixVerdict.Reasons
		}
		// info 级别记录，保证未开 debug 时日志里也能看到归因。
		cacheLog := map[string]any{
			"inputTokens":      reportedInput,
			"cacheReadTokens":  cacheRead,
			"cacheWriteTokens": cacheWrite,
			"cacheHitRatio":    roundTo4(roundRate),
			"prefixState":      prefixState,
			"prefixReasons":    prefixReasons,
		}
		if missOwner != nil {
			cacheLog["cacheMissOwner"] = *missOwner
		}
		util.SessionLog.Info("Request cache usage", cacheLog)

		// 只有账单显示时才判为断点：超过上轮噪声下限的提示词被重付而不是命中。
		if options.IsCompacting {
			cache.ForgetCacheRound(options.PromptCacheKey)
			key := ""
			if options.PromptCacheKey != nil {
				key = *options.PromptCacheKey
			}
			forgetCacheHitRates(key)
		} else {
			round := cache.CacheRound{
				InputTokens:      reportedInput,
				CacheReadTokens:  cacheRead,
				CacheWriteTokens: &cacheWrite,
			}
			breakAssessment := cache.AssessCacheBreak(cache.RecallCacheRound(options.PromptCacheKey), round)
			var reportPath *string
			if breakAssessment.Report && options.CachePrefixComparison != nil {
				// 同一轮发生重写是断点的具名原因，合并进报告原因而不是只留在重写警告里。
				rewriteReason := []string{}
				if options.SystemPromptRewritten {
					rewriteReason = []string{cache.SYSTEM_PROMPT_REWRITE_REASON}
				}
				previous := options.CachePrefixComparison.Current
				if options.CachePrefixComparison.Previous != nil {
					previous = *options.CachePrefixComparison.Previous
				}
				reportPath = cache.WriteCacheBreakReport(cache.WriteCacheBreakReportOptions{
					Verdict:      options.CachePrefixVerdict,
					Previous:     previous,
					Current:      options.CachePrefixComparison.Current,
					Assessment:   breakAssessment,
					ExtraReasons: rewriteReason,
				})
				breakReasons := append([]string{}, prefixReasons...)
				breakReasons = append(breakReasons, rewriteReason...)
				breakLog := map[string]any{
					"hitRateBefore": roundTo4(breakAssessment.PreviousRate),
					"hitRateAfter":  roundTo4(breakAssessment.CurrentRate),
					"dropPoints":    math.Round(breakAssessment.DropPoints*100) / 100,
					"missedTokens":  breakAssessment.MissedTokens,
					"prefixState":   prefixState,
					"prefixReasons": breakReasons,
				}
				if missOwner != nil {
					breakLog["cacheMissOwner"] = *missOwner
				}
				if reportPath != nil {
					breakLog["reportPath"] = *reportPath
				}
				util.SessionLog.Warn("Cache break", breakLog)
			}

			// 供状态栏使用：会话级比率是平均值，说不出本轮为何重读。
			if options.CachePrefixVerdict != nil {
				state := cache.LastRequestCacheState{
					State:   options.CachePrefixVerdict.State,
					Reasons: options.CachePrefixVerdict.Reasons,
					HitRate: roundTo4(roundRate),
				}
				if reportPath != nil {
					state.ReportPath = *reportPath
				}
				cache.RememberLastRequestCacheState(state, options.PromptCacheKey)
			}
			cache.RecordCacheRound(options.PromptCacheKey, round)

			// 下限只判断 provider 告知了缓存活动的轮次；从不上报的 provider 的 0 不代表前缀问题。
			if cacheRead > 0 || cacheWrite > 0 {
				rate := roundRate
				cacheHitRatesMu.Lock()
				lastRoundRate = &rate
				cacheHitRatesMu.Unlock()
				key := ""
				if options.PromptCacheKey != nil {
					key = *options.PromptCacheKey
				}
				noteCacheHitRate(key, roundRate)
			}
		}
	}

	return RecordRoundAccountingResult{Cost: cost, CacheTokens: cacheTokens}
}
