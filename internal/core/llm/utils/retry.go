// 文件用途：LLM 调用重试（指数退避 + 抖动、Retry-After 头、错误分类与重试回调）。
// 来源：core/llm/utils/retry.ts
package utils

import (
	"errors"
	"fmt"
	"math"
	"math/rand"
	"net/http"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// RetryOptions 是重试配置；nil 字段使用默认值（3 次、1s 基数、30s 上限、0.3 抖动）。
type RetryOptions struct {
	MaxAttempts  *int
	BaseDelay    *int
	MaxDelay     *int
	JitterFactor *float64
	// ShouldRetry 判断错误是否可重试，默认按网络/HTTP/AWS/超时等分类。
	ShouldRetry func(err error, attempt int) bool
	// OnRetry 每次重试等待前回调（attempt 从 1 开始）。
	OnRetry func(err error, attempt int, delay int)
}

// RetryError 携带 JS 风格错误字段，供调用方或测试构造可重试错误。
type RetryError struct {
	Name       string
	Message    string
	Code       string
	Status     int
	StatusCode int
	Headers    map[string]string
	Fault      string
	Metadata   map[string]any
	TypeName   string
}

// Error 实现 error。
func (e *RetryError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	if e.Name != "" {
		return e.Name
	}
	return "retry error"
}

type resolvedRetryOptions struct {
	maxAttempts  int
	baseDelay    int
	maxDelay     int
	jitterFactor float64
	shouldRetry  func(err error, attempt int) bool
	onRetry      func(err error, attempt int, delay int)
}

func resolveRetryOptions(options RetryOptions) resolvedRetryOptions {
	o := resolvedRetryOptions{
		maxAttempts:  3,
		baseDelay:    1000,
		maxDelay:     30000,
		jitterFactor: 0.3,
		shouldRetry:  func(err error, attempt int) bool { return defaultShouldRetry(err, attempt) },
		onRetry:      defaultOnRetry,
	}
	if options.MaxAttempts != nil {
		o.maxAttempts = *options.MaxAttempts
	}
	if options.BaseDelay != nil {
		o.baseDelay = *options.BaseDelay
	}
	if options.MaxDelay != nil {
		o.maxDelay = *options.MaxDelay
	}
	if options.JitterFactor != nil {
		o.jitterFactor = *options.JitterFactor
	}
	if options.ShouldRetry != nil {
		o.shouldRetry = options.ShouldRetry
	}
	if options.OnRetry != nil {
		o.onRetry = options.OnRetry
	}
	return o
}

var embedded429Pattern = regexp.MustCompile(`"code"\s*:\s*429`)

var retryableAWSErrors = map[string]struct{}{
	"ThrottlingException":         {},
	"ServiceUnavailableException": {},
	"InternalServerError":         {},
	"RequestTimeout":              {},
	"ModelNotReadyException":      {},
	"ModelTimeoutException":       {},
	"ResourceNotFoundException":   {},
}

func retryErrorName(err any) string {
	if e, ok := err.(*RetryError); ok {
		return e.Name
	}
	if named, ok := err.(interface{ Name() string }); ok {
		return named.Name()
	}
	return stringField(err, "name", "Name")
}

func isAwsRetryError(err any) bool {
	if e, ok := err.(*RetryError); ok {
		return e.Fault != "" || e.Metadata != nil || (e.Name != "" && e.TypeName != "")
	}
	if valueFieldNonEmpty(err, "$fault") || valueFieldNonEmpty(err, "$metadata") {
		return true
	}
	return stringField(err, "name", "Name") != "" && stringField(err, "__type", "TypeName") != ""
}

// defaultShouldRetry 按错误类型判断是否可重试；attempt 由外层控制。
func defaultShouldRetry(err any, _ int) bool {
	if err == nil {
		return false
	}
	code := errCode(err)
	if code == "ENOTFOUND" || code == "ECONNRESET" || code == "ECONNREFUSED" || code == "ETIMEDOUT" {
		return true
	}

	name := retryErrorName(err)
	if isAwsRetryError(err) {
		if _, ok := retryableAWSErrors[name]; ok {
			return true
		}
	}

	message := errMessage(err)
	// Gemini/VertexAI 会把 429 嵌在响应体文本里。
	if embedded429Pattern.MatchString(message) {
		return true
	}

	if status, ok := errStatusCode(err); ok {
		if status == 429 {
			return true
		}
		if status >= 500 && status < 600 {
			return true
		}
		if status >= 400 && status < 500 {
			return false
		}
	}

	if name == "TimeoutError" || strings.Contains(message, "timeout") || strings.Contains(message, "TIMEOUT") {
		return true
	}

	lowerMessage := strings.ToLower(message)
	if strings.Contains(lowerMessage, "overloaded") || strings.Contains(lowerMessage, "malformed json") {
		return true
	}

	if util.IsAbortError(err) {
		return false
	}
	return false
}

// valueFieldNonEmpty 判断任意错误对象上的字段是否存在且非空（支持 map 与 struct 字段）。
func valueFieldNonEmpty(err any, key string) bool {
	value, ok := errorField(err, key)
	if !ok || value == nil {
		return false
	}
	switch v := value.(type) {
	case string:
		return v != ""
	case bool:
		return v
	case map[string]any:
		return len(v) > 0
	default:
		return true
	}
}

func defaultOnRetry(err error, attempt int, delay int) {
	text := errMessage(err)
	if text == "" {
		text = fmt.Sprint(err)
	}
	fmt.Fprintln(os.Stderr, fmt.Sprintf("Retry attempt %d after %dms delay. Error: %s", attempt, delay, text))
}

// errorField 从 map、结构体或 error 上按名字取字段（大小写不敏感）。
func errorField(value any, names ...string) (any, bool) {
	if value == nil {
		return nil, false
	}
	switch m := value.(type) {
	case map[string]any:
		for _, name := range names {
			if v, ok := m[name]; ok {
				return v, true
			}
		}
	case map[string]string:
		for _, name := range names {
			if v, ok := m[name]; ok {
				return v, true
			}
		}
	}
	if err, ok := value.(error); ok {
		for _, name := range names {
			if strings.EqualFold(name, "message") {
				return err.Error(), true
			}
		}
	}
	rv := reflect.ValueOf(value)
	for rv.Kind() == reflect.Ptr || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Struct {
		t := rv.Type()
		for _, name := range names {
			for i := 0; i < t.NumField(); i++ {
				field := t.Field(i)
				if field.IsExported() && strings.EqualFold(field.Name, name) {
					return rv.Field(i).Interface(), true
				}
			}
		}
	}
	return nil, false
}

func stringField(value any, names ...string) string {
	field, ok := errorField(value, names...)
	if !ok {
		return ""
	}
	if s, ok := field.(string); ok {
		return s
	}
	return ""
}

func intFieldValue(value any, names ...string) (int, bool) {
	field, ok := errorField(value, names...)
	if !ok {
		return 0, false
	}
	switch v := field.(type) {
	case int:
		return v, true
	case int32:
		return int(v), true
	case int64:
		return int(v), true
	case float64:
		return int(v), true
	case string:
		if parsed, err := strconv.Atoi(v); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

func errMessage(err any) string {
	if err == nil {
		return ""
	}
	if e, ok := err.(*RetryError); ok && e.Message != "" {
		return e.Message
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
	if e, ok := err.(*RetryError); ok {
		return e.Code
	}
	return stringField(err, "code")
}

func errStatusCode(err any) (int, bool) {
	if coder, ok := err.(interface{ HTTPStatus() int }); ok {
		return coder.HTTPStatus(), true
	}
	if status, ok := intFieldValue(err, "status", "statusCode"); ok && status != 0 {
		return status, true
	}
	return 0, false
}

// headerValue 从错误对象的 headers 字段按名字（大小写不敏感）取响应头。
func headerValue(err any, name string) (string, bool) {
	headers, ok := errorField(err, "headers")
	if !ok || headers == nil {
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

// parseRetryAfterMs 按秒数或 HTTP 日期解析 Retry-After 头。
func parseRetryAfterMs(value string, now time.Time) (int, bool) {
	if number, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil {
		return int(number * 1000), true
	}
	if when, err := http.ParseTime(strings.TrimSpace(value)); err == nil {
		delay := when.UnixMilli() - now.UnixMilli()
		if delay < 0 {
			delay = 0
		}
		return int(delay), true
	}
	return 0, false
}

// calculateDelay 优先使用限流响应头，否则指数退避；两者都带抖动并受 maxDelay 约束。
func calculateDelay(attempt int, baseDelay int, maxDelay int, jitterFactor float64, err any) int {
	for _, headerName := range []string{"retry-after", "x-ratelimit-reset", "ratelimit-reset"} {
		retryAfter, ok := headerValue(err, headerName)
		if !ok || retryAfter == "" {
			continue
		}
		delayMs, ok := parseRetryAfterMs(retryAfter, time.Now())
		if !ok {
			continue
		}
		jitterMultiplier := 1 + (rand.Float64()*0.1 - 0.05)
		jittered := float64(delayMs) * jitterMultiplier
		return int(math.Max(0, math.Floor(math.Min(jittered, float64(maxDelay)))))
	}

	exponentialDelay := float64(baseDelay) * math.Pow(2, float64(attempt-1))
	cappedDelay := math.Min(exponentialDelay, float64(maxDelay))
	jitterMultiplier := 1 + (rand.Float64()*2-1)*jitterFactor
	jittered := cappedDelay * jitterMultiplier
	return int(math.Max(0, math.Floor(jittered)))
}

// RetryAsync 执行 fn，可重试错误按配置退避重试，返回最后一次结果或错误。
func RetryAsync[T any](fn func() (T, error), options ...RetryOptions) (T, error) {
	config := resolveRetryOptions(firstRetryOptions(options))
	var lastError error
	for attempt := 1; attempt <= config.maxAttempts; attempt++ {
		result, err := fn()
		if err == nil {
			return result, nil
		}
		lastError = err
		if !config.shouldRetry(err, attempt) {
			var zero T
			return zero, err
		}
		if attempt == config.maxAttempts {
			break
		}
		delay := calculateDelay(attempt, config.baseDelay, config.maxDelay, config.jitterFactor, err)
		config.onRetry(err, attempt, delay)
		time.Sleep(time.Duration(delay) * time.Millisecond)
	}
	var zero T
	if lastError == nil {
		lastError = errors.New("retry exhausted")
	}
	return zero, lastError
}

func firstRetryOptions(options []RetryOptions) RetryOptions {
	if len(options) > 0 {
		return options[0]
	}
	return RetryOptions{}
}

// WithRetry 返回带重试装饰的函数，对应 TS 的 @withRetry 方法装饰器。
func WithRetry[T any](fn func() (T, error), options ...RetryOptions) func() (T, error) {
	config := firstRetryOptions(options)
	return func() (T, error) {
		return RetryAsync(fn, config)
	}
}

// WithLLMRetry 是 LLM provider 专用的重试装饰：更多次数、更长上限、更大抖动。
func WithLLMRetry[T any](fn func() (T, error), options ...RetryOptions) func() (T, error) {
	maxAttempts := 5
	baseDelay := 2000
	maxDelay := 90000
	jitterFactor := 0.4
	merged := firstRetryOptions(options)
	if merged.MaxAttempts == nil {
		merged.MaxAttempts = &maxAttempts
	}
	if merged.BaseDelay == nil {
		merged.BaseDelay = &baseDelay
	}
	if merged.MaxDelay == nil {
		merged.MaxDelay = &maxDelay
	}
	if merged.JitterFactor == nil {
		merged.JitterFactor = &jitterFactor
	}
	return WithRetry(fn, merged)
}
