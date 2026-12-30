// LLM 流式调用的指数退避与故障分类：错误分类、Retry-After 解析、
// 流空闲超时、重试循环与传输事件上报。
//
// 来源：core/utils/exponentialBackoff.ts
package utils

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ExponentialBackoffOptions 是退避选项；nil 字段取默认值。
// OnTransportEvent 刻意不在默认值里：上报器没有默认。
type ExponentialBackoffOptions struct {
	MaxRetries        *int
	InitialDelay      *int
	MaxDelay          *int
	BackoffMultiplier *float64
	Jitter            *bool
	HiddenRetries     *int
	IdleMs            *int
	OnTransportEvent  func(TransportEvent)
}

// TransportEvent 是一次请求传输层发生的事：重试、停顿或最终失败。
type TransportEvent struct {
	Kind        string
	Attempt     int
	MaxAttempts int
	DelayMs     int
	IdleMs      int
	StatusCode  int
	Retryable   bool
	ErrorClass  ProviderErrorClass
	Reason      string
	Message     string
}

// ProviderErrorClass 是 provider 故障分类：决定退避预算花在哪类错误上。
type ProviderErrorClass string

const (
	ProviderErrorAborted         ProviderErrorClass = "aborted"
	ProviderErrorAuth            ProviderErrorClass = "auth"
	ProviderErrorContextOverflow ProviderErrorClass = "context_overflow"
	ProviderErrorRateLimit       ProviderErrorClass = "rate_limit"
	ProviderErrorTransient       ProviderErrorClass = "transient"
	ProviderErrorClient          ProviderErrorClass = "client"
	ProviderErrorUnknown         ProviderErrorClass = "unknown"
)

// DefaultStreamIdleMs 是两次分片之间允许的最长静默；超过即判定流停顿。
// 0 表示不设上限。
const DefaultStreamIdleMs = 120_000

// StreamIdleTimeoutMsFromEnv 从传入的环境表读取 TNT_STREAM_IDLE_TIMEOUT_MS。
func StreamIdleTimeoutMsFromEnv(env map[string]string) int {
	raw := strings.TrimSpace(env["TNT_STREAM_IDLE_TIMEOUT_MS"])
	if raw == "" {
		return DefaultStreamIdleMs
	}
	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil || math.IsNaN(parsed) || math.IsInf(parsed, 0) || parsed < 0 {
		return DefaultStreamIdleMs
	}
	return int(math.Trunc(parsed))
}

// StreamIdleTimeoutMs 每次调用读取环境变量，后设的值也会生效。
func StreamIdleTimeoutMs() int {
	return StreamIdleTimeoutMsFromEnv(processEnvMap())
}

type resolvedOptions struct {
	maxRetries        int
	initialDelay      int
	maxDelay          int
	backoffMultiplier float64
	jitter            bool
	hiddenRetries     int
	idleMs            int
}

func resolveOptions(options ExponentialBackoffOptions) resolvedOptions {
	o := resolvedOptions{
		maxRetries:        10,
		initialDelay:      1000,
		maxDelay:          30000,
		backoffMultiplier: 1.6,
		jitter:            true,
		hiddenRetries:     2,
		idleMs:            StreamIdleTimeoutMs(),
	}
	if options.MaxRetries != nil {
		o.maxRetries = *options.MaxRetries
	}
	if options.InitialDelay != nil {
		o.initialDelay = *options.InitialDelay
	}
	if options.MaxDelay != nil {
		o.maxDelay = *options.MaxDelay
	}
	if options.BackoffMultiplier != nil {
		o.backoffMultiplier = *options.BackoffMultiplier
	}
	if options.Jitter != nil {
		o.jitter = *options.Jitter
	}
	if options.HiddenRetries != nil {
		o.hiddenRetries = *options.HiddenRetries
	}
	if options.IdleMs != nil {
		o.idleMs = *options.IdleMs
	}
	return o
}

func (o resolvedOptions) delayOptions() RetryDelayOptions {
	return RetryDelayOptions{
		InitialDelay:      o.initialDelay,
		MaxDelay:          o.maxDelay,
		BackoffMultiplier: o.backoffMultiplier,
		Jitter:            o.jitter,
	}
}

// StreamStalledError 是超过 idleMs 没有分片时结束本次尝试的错误。
// 文案与 code 同时让外层回合循环的传输故障识别和本文件的重试分类都认得它。
type StreamStalledError struct {
	IdleMs int
}

func (e *StreamStalledError) Error() string {
	return fmt.Sprintf("Provider stream stalled: no chunk within %dms", e.IdleMs)
}

// Name 与 TS 错误对象的 name 一致。
func (e *StreamStalledError) Name() string { return "StreamStalled" }

// Code 与 TS 错误对象的 code 一致（ETIMEDOUT 归入 transient）。
func (e *StreamStalledError) Code() string { return "ETIMEDOUT" }

// ChunkIterator 是 Go 侧对 TS AsyncGenerator 的最小对应：
// Next 返回下一个块，ok=false 表示流结束。
type ChunkIterator[T any] interface {
	Next(ctx context.Context) (value T, ok bool, err error)
	Close()
}

// errAborted 是取消时的统一错误文案。
func errAborted() error { return errors.New("Request aborted") }

// nextChunkWithin 等待下一个块；超过 idleMs 或 abortCtx 取消时结束等待。
func nextChunkWithin[T any](
	abortCtx context.Context,
	nextCtx context.Context,
	iterator ChunkIterator[T],
	idleMs int,
	onStall func(),
) (T, bool, error) {
	type chunkResult struct {
		value T
		ok    bool
		err   error
	}
	results := make(chan chunkResult, 1)
	go func() {
		value, ok, err := iterator.Next(nextCtx)
		results <- chunkResult{value: value, ok: ok, err: err}
	}()

	var timer *time.Timer
	var timerCh <-chan time.Time
	if idleMs > 0 {
		timer = time.NewTimer(time.Duration(idleMs) * time.Millisecond)
		defer timer.Stop()
		timerCh = timer.C
	}
	select {
	case result := <-results:
		return result.value, result.ok, result.err
	case <-timerCh:
		onStall()
		var zero T
		return zero, false, &StreamStalledError{IdleMs: idleMs}
	case <-abortCtx.Done():
		var zero T
		return zero, false, errAborted()
	}
}

func isNetworkErrorCode(code string) bool {
	switch code {
	case "ECONNRESET", "ENOTFOUND", "ETIMEDOUT", "EPIPE", "ECONNREFUSED":
		return true
	}
	return false
}

func isRetryableHTTPStatus(status int) bool {
	return status == 429 || status == 502 || status == 503 || status == 504
}

// isTransientHTTPStatus 判断状态码是否表示 provider 暂时无法服务；
// 408/425 两个 4xx 也说「稍后再试」，与 5xx 同类。
func isTransientHTTPStatus(status int) bool {
	return status == 408 || status == 425 || isRetryableHTTPStatus(status) || (status >= 500 && status < 600)
}

func isConnectionErrorMessage(message string) bool {
	patterns := []string{
		"premature close",
		"premature end",
		"connection reset",
		"socket hang up",
		"aborted",
		"overloaded",
		"stream stall",
		"temporarily unavailable",
		"timed out",
		"timeout",
		"bad gateway",
		"service unavailable",
		"internal server error",
	}
	for _, pattern := range patterns {
		if strings.Contains(message, pattern) {
			return true
		}
	}
	return false
}

var rateLimitMessagePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)\brate[\s_-]?limit`),
	regexp.MustCompile(`(?i)too many requests`),
	regexp.MustCompile(`(?i)\bquota\b`),
	regexp.MustCompile(`(?i)requests per minute`),
	regexp.MustCompile(`(?i)tokens per minute`),
}

var authMessagePatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)invalid api key`),
	regexp.MustCompile(`(?i)incorrect api key`),
	regexp.MustCompile(`authentication`),
	regexp.MustCompile(`unauthorized`),
	regexp.MustCompile(`forbidden`),
}

func errMessage(err any) string {
	if err == nil {
		return ""
	}
	if e, ok := err.(error); ok {
		return e.Error()
	}
	return stringField(err, "message")
}

func errCode(err any) string {
	if carrier, ok := err.(interface{ Code() string }); ok {
		if code := carrier.Code(); code != "" {
			return code
		}
	}
	return stringField(err, "code")
}

func errType(err any) string {
	return stringField(err, "type")
}

func errStatusCode(err any) (int, bool) {
	if coder, ok := err.(interface{ HTTPStatus() int }); ok {
		return coder.HTTPStatus(), true
	}
	return intField(err, "status", "statusCode")
}

// ClassifyProviderError 给错误背后的 provider 故障命名。
// 状态码优先于文案（429 配任何文案都是等一会重试）；上下文溢出先于通用 client，
// 因为不少 provider 用 400 配措辞描述它。
func ClassifyProviderError(err any) ProviderErrorClass {
	if err == nil {
		return ProviderErrorUnknown
	}
	if util.IsAbortError(err) {
		return ProviderErrorAborted
	}
	if IsContextLengthError(err) {
		return ProviderErrorContextOverflow
	}

	status, hasStatus := errStatusCode(err)
	if hasStatus {
		switch status {
		case 429:
			return ProviderErrorRateLimit
		case 401, 403:
			return ProviderErrorAuth
		}
		if isTransientHTTPStatus(status) {
			return ProviderErrorTransient
		}
	}

	errTypeValue := errType(err)
	if errTypeValue == "server_error" || errTypeValue == "rate_limit_exceeded" {
		if errTypeValue == "rate_limit_exceeded" {
			return ProviderErrorRateLimit
		}
		return ProviderErrorTransient
	}

	message := errMessage(err)
	if message != "" {
		// 有些厂商把配额/吞吐限制报成 400，措辞比状态码更准。
		for _, pattern := range rateLimitMessagePatterns {
			if pattern.MatchString(message) {
				return ProviderErrorRateLimit
			}
		}
	}
	if hasStatus && status >= 400 && status < 500 {
		return ProviderErrorClient
	}
	if message != "" {
		if isNetworkErrorCode(errCode(err)) || isConnectionErrorMessage(strings.ToLower(message)) {
			return ProviderErrorTransient
		}
		for _, pattern := range authMessagePatterns {
			if pattern.MatchString(message) {
				return ProviderErrorAuth
			}
		}
	} else if isNetworkErrorCode(errCode(err)) {
		return ProviderErrorTransient
	}
	return ProviderErrorUnknown
}

// IsRetryableError 判断错误是否值得重试：只有限流与瞬时 provider 故障值得。
func IsRetryableError(err any) bool {
	kind := ClassifyProviderError(err)
	return kind == ProviderErrorRateLimit || kind == ProviderErrorTransient
}

// RetryDelayOptions 是退避计算需要的四个数值。
type RetryDelayOptions struct {
	InitialDelay      int
	MaxDelay          int
	BackoffMultiplier float64
	Jitter            bool
}

// randomFloat 是抖动随机源（测试可替换）。
var randomFloat = rand.Float64

// CalculateDelay 计算第 attempt 次重试的等待毫秒数。
func CalculateDelay(attempt int, options RetryDelayOptions) int {
	baseDelay := float64(options.InitialDelay) * math.Pow(options.BackoffMultiplier, float64(attempt))
	cappedDelay := math.Min(baseDelay, float64(options.MaxDelay))
	if options.Jitter {
		// 抖动：取计算值的 50%–100%。
		return int(math.Floor(cappedDelay * (0.5 + randomFloat()*0.5)))
	}
	return int(cappedDelay)
}

// MaxRetryAfterMs 是遵守 Retry-After 的上限：5 分钟。
const MaxRetryAfterMs = 5 * 60 * 1000

// headerValue 从 http.Header、map 或实现 Headers() 的错误上按名字读取响应头。
func headerValue(err any, name string) (string, bool) {
	headers, ok := valueField(err, "headers")
	if !ok || headers == nil {
		if carrier, ok := err.(interface{ Headers() http.Header }); ok {
			if value := carrier.Headers().Get(name); value != "" {
				return value, true
			}
		}
		return "", false
	}
	switch h := headers.(type) {
	case http.Header:
		if value := h.Get(name); value != "" {
			return value, true
		}
	case map[string]string:
		for key, value := range h {
			if strings.EqualFold(key, name) {
				return value, true
			}
		}
	case map[string]any:
		for key, value := range h {
			if strings.EqualFold(key, name) {
				if s, ok := value.(string); ok {
					return s, true
				}
			}
		}
	case interface{ Get(string) string }:
		if value := h.Get(name); value != "" {
			return value, true
		}
	}
	return "", false
}

var digitOnlyPattern = regexp.MustCompile(`^\d+$`)
var letterPattern = regexp.MustCompile(`[A-Za-z]`)
var decimalPattern = regexp.MustCompile(`^\d+(?:\.\d+)?$`)

var httpDateLayouts = []string{
	http.TimeFormat,
	time.RFC1123,
	time.RFC1123Z,
	time.RFC850,
	time.ANSIC,
}

func parseRetryAfter(value string, now int64) (int64, bool) {
	trimmed := strings.TrimSpace(value)
	if digitOnlyPattern.MatchString(trimmed) {
		seconds, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil {
			return 0, false
		}
		return seconds * 1000, true
	}
	if letterPattern.MatchString(trimmed) {
		// 日期一定含字母（月份/星期/GMT）；要求字母才能避免把 "1.5" 误读成日期。
		for _, layout := range httpDateLayouts {
			if when, err := time.Parse(layout, trimmed); err == nil {
				delay := when.UnixMilli() - now
				if delay < 0 {
					delay = 0
				}
				return delay, true
			}
		}
	}
	return 0, false
}

// parseResetHeader 解析 reset 头：epoch 秒、毫秒时间戳，或（*-reset-after）距现在的秒数。
func parseResetHeader(value string, now int64) (int64, bool) {
	trimmed := strings.TrimSpace(value)
	if !decimalPattern.MatchString(trimmed) {
		return 0, false
	}
	numeric, err := strconv.ParseFloat(trimmed, 64)
	if err != nil {
		return 0, false
	}
	switch {
	case numeric >= 1e11:
		delay := int64(numeric) - now
		if delay < 0 {
			delay = 0
		}
		return delay, true
	case numeric >= 1e8:
		delay := int64(numeric*1000) - now
		if delay < 0 {
			delay = 0
		}
		return delay, true
	default:
		delay := int64(numeric * 1000)
		if delay < 0 {
			delay = 0
		}
		return delay, true
	}
}

// RetryAfterMs 返回 provider 通过响应头要求的等待毫秒数；无可用头时返回 nil。
func RetryAfterMs(err any, now int64) *int {
	var milliseconds int64
	found := false
	if retryAfter, ok := headerValue(err, "retry-after"); ok {
		milliseconds, found = parseRetryAfter(retryAfter, now)
	}
	if !found {
		if resetAfter, ok := headerValue(err, "x-ratelimit-reset-after"); ok {
			milliseconds, found = parseResetHeader(resetAfter, now)
		}
	}
	if !found {
		if reset, ok := headerValue(err, "x-ratelimit-reset"); ok {
			milliseconds, found = parseResetHeader(reset, now)
		} else if reset, ok := headerValue(err, "ratelimit-reset"); ok {
			milliseconds, found = parseResetHeader(reset, now)
		}
	}
	if !found {
		return nil
	}
	capped := min(milliseconds, int64(MaxRetryAfterMs))
	result := int(capped)
	return &result
}

// reportTransport 把一条传输事实交给调用方上报器；上报器 panic 不影响重试。
func reportTransport(options ExponentialBackoffOptions, event TransportEvent, maxAttempts int) {
	if options.OnTransportEvent == nil {
		return
	}
	event.MaxAttempts = maxAttempts
	defer func() {
		if recovered := recover(); recovered != nil {
			util.GetLogger().Debug("Transport reporter threw", map[string]any{"message": fmt.Sprint(recovered)})
		}
	}()
	options.OnTransportEvent(event)
}

func sleepWithContext(ctx context.Context, delayMs int) bool {
	if delayMs <= 0 {
		select {
		case <-ctx.Done():
			return false
		default:
			return true
		}
	}
	timer := time.NewTimer(time.Duration(delayMs) * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// ChatCompletionStarter 对应 llmApi.chatCompletionStream / responsesStream 的调用入口。
type ChatCompletionStarter func(ctx context.Context, params any) (ChunkIterator[any], error)

// ChatCompletionStreamWithBackoff 给 chatCompletionStream 包上指数退避重试。
// start 每轮用当前取消上下文发起一次流式请求，失败时按重试策略决定是否再试。
func ChatCompletionStreamWithBackoff(
	ctx context.Context,
	start ChatCompletionStarter,
	params any,
	options ExponentialBackoffOptions,
) (ChunkIterator[any], error) {
	opts := resolveOptions(options)
	maxAttempts := opts.maxRetries + 1
	var lastErr error
	log := util.GetLogger()

	for attempt := 0; attempt <= opts.maxRetries; attempt++ {
		if ctx.Err() != nil {
			return nil, errAborted()
		}
		iterator, err := start(ctx, params)
		if err == nil {
			return iterator, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			return nil, err
		}
		if attempt == opts.maxRetries {
			break
		}
		if !IsRetryableError(err) {
			log.Error("Non-retryable LLM API error", err, map[string]any{
				"message": errMessage(err),
				"model":   valueFieldValue(params, "model"),
			})
			return nil, err
		}

		// provider 说了要等多久就按它的（计算延迟是下限）；没有头时用退避计算值。
		requested := RetryAfterMs(err, time.Now().UnixMilli())
		delay := CalculateDelay(attempt, opts.delayOptions())
		if requested != nil && *requested > delay {
			delay = *requested
		}
		statusCode, _ := errStatusCode(err)
		reportTransport(options, TransportEvent{
			Kind:       "retry",
			Attempt:    attempt + 1,
			DelayMs:    delay,
			StatusCode: statusCode,
			Retryable:  true,
			ErrorClass: ClassifyProviderError(err),
			Reason:     firstNonEmpty(errCode(err), errType(err)),
			Message:    errMessage(err),
		}, maxAttempts)

		// 前 hiddenRetries 次重试不打印，避免刷屏。
		if attempt >= opts.hiddenRetries {
			suffix := ""
			if requested != nil {
				suffix = " (the provider's Retry-After)"
			}
			Warn(fmt.Sprintf("Retrying LLM API call (attempt %d/%d) after %dms delay%s. Error: %s",
				attempt+1-opts.hiddenRetries, opts.maxRetries+1-opts.hiddenRetries, delay, suffix, errMessage(err)))
		}
		if !sleepWithContext(ctx, delay) || ctx.Err() != nil {
			return nil, errAborted()
		}
	}

	statusCode, _ := errStatusCode(lastErr)
	reportTransport(options, TransportEvent{
		Kind:       "failed",
		Attempt:    maxAttempts,
		Retryable:  false,
		StatusCode: statusCode,
		ErrorClass: ClassifyProviderError(lastErr),
		Reason:     firstNonEmpty(errCode(lastErr), errType(lastErr)),
		Message:    errMessage(lastErr),
	}, maxAttempts)
	Error(fmt.Sprintf("LLM API call failed after %d attempts. Last error: %s", opts.maxRetries+1, errMessage(lastErr)))
	return nil, lastErr
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

func valueFieldValue(value any, name string) any {
	field, _ := valueField(value, name)
	return field
}

// WithExponentialBackoff 给流式生成器包上指数退避：迭代中出错会重试整个流。
// emit 收到每个块；返回 nil 表示流完整结束。
func WithExponentialBackoff[T any](
	ctx context.Context,
	generatorFactory func(retryCtx context.Context) (ChunkIterator[T], error),
	emit func(T) error,
	options ExponentialBackoffOptions,
) error {
	opts := resolveOptions(options)
	maxAttempts := opts.maxRetries + 1
	var lastErr error
	log := util.GetLogger()

	for attempt := 0; attempt <= opts.maxRetries; attempt++ {
		yieldedChunk := false
		// 结束本次尝试的静默时长，用于把随后的重试记为 stalled 而非不透明失败。
		var stalledAfterMs *int
		retryCtx, cancel := context.WithCancel(ctx)

		attemptErr := func() error {
			if ctx.Err() != nil {
				return errAborted()
			}
			iterator, err := generatorFactory(retryCtx)
			if err != nil {
				return err
			}
			defer iterator.Close()

			for {
				if ctx.Err() != nil {
					return errAborted()
				}
				chunk, ok, err := nextChunkWithin(ctx, retryCtx, iterator, opts.idleMs, func() {
					idle := opts.idleMs
					stalledAfterMs = &idle
					cancel()
				})
				if err != nil {
					return err
				}
				if !ok {
					return nil
				}
				if ctx.Err() != nil {
					return errAborted()
				}
				yieldedChunk = true
				if emitErr := emit(chunk); emitErr != nil {
					return emitErr
				}
			}
		}()
		cancel()

		if attemptErr == nil {
			return nil
		}
		lastErr = attemptErr

		// 请求被取消、或本轮已把分片交给消费者时不再重试：
		// 部分响应后重放文本/合并重复工具调用增量都会出错。
		if ctx.Err() != nil || yieldedChunk {
			return attemptErr
		}
		if attempt == opts.maxRetries {
			break
		}
		if !IsRetryableError(attemptErr) {
			return attemptErr
		}

		delay := CalculateDelay(attempt, opts.delayOptions())
		log.Debug("Retry attempt", map[string]any{"attempt": attempt, "delay": delay, "error": errMessage(attemptErr)})

		if stalledAfterMs != nil {
			reportTransport(options, TransportEvent{
				Kind:    "stalled",
				Attempt: attempt + 1,
				IdleMs:  *stalledAfterMs,
				Reason:  firstNonEmpty(errCode(attemptErr), errorName(attemptErr)),
				Message: errMessage(attemptErr),
			}, maxAttempts)
		}
		statusCode, _ := errStatusCode(attemptErr)
		reportTransport(options, TransportEvent{
			Kind:       "retry",
			Attempt:    attempt + 1,
			DelayMs:    delay,
			StatusCode: statusCode,
			Retryable:  true,
			ErrorClass: ClassifyProviderError(attemptErr),
			Reason:     firstNonEmpty(errCode(attemptErr), errType(attemptErr)),
			Message:    errMessage(attemptErr),
		}, maxAttempts)

		if attempt >= opts.hiddenRetries {
			Warn(fmt.Sprintf("Retrying request (%d/%d). Error: %s",
				attempt+1-opts.hiddenRetries, opts.maxRetries+1-opts.hiddenRetries, FormatError(attemptErr)))
		}

		log.Debug("Waiting before retry", map[string]any{"delayMs": delay})
		if !sleepWithContext(ctx, delay) || ctx.Err() != nil {
			return errAborted()
		}
	}

	statusCode, _ := errStatusCode(lastErr)
	reportTransport(options, TransportEvent{
		Kind:       "failed",
		Attempt:    maxAttempts,
		Retryable:  false,
		StatusCode: statusCode,
		ErrorClass: ClassifyProviderError(lastErr),
		Reason:     firstNonEmpty(errCode(lastErr), errType(lastErr)),
		Message:    errMessage(lastErr),
	}, maxAttempts)
	Error(fmt.Sprintf("Failed after %d attempts. Last error: %s", opts.maxRetries+1, errMessage(lastErr)))
	return lastErr
}

func errorName(err any) string {
	if namer, ok := err.(interface{ Name() string }); ok {
		if name := namer.Name(); name != "" {
			return name
		}
	}
	return stringField(err, "name")
}
