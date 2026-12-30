// 通用指数退避重试包装：只对限流/过载/畸形 JSON 等可重试错误等待后重试。
//
// 来源：core/util/withExponentialBackoff.ts
package util

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// APIError 对应 TS 中带 HTTP response 的错误对象：状态码与 Retry-After 头。
type APIError struct {
	Message    string
	Status     int
	RetryAfter string // Retry-After 响应头原始值（秒）
}

func (e *APIError) Error() string { return e.Message }

// RetryAfterHeader 是服务端建议等待时间的响应头名称。
const RetryAfterHeader = "Retry-After"

const (
	// DefaultMaxTries 是默认最大尝试次数。
	DefaultMaxTries = 5
	// DefaultInitialDelaySeconds 是默认首次退避秒数。
	DefaultInitialDelaySeconds = 1.0
)

var retryCode429Pattern = regexp.MustCompile(`"code"\s*:\s*429`)

// isRetryableBackoffError 判断错误是否属于原实现的限流/过载/畸形 JSON 类别。
func isRetryableBackoffError(err error) bool {
	message := err.Error()
	if retryCode429Pattern.MatchString(message) {
		return true
	}
	lower := strings.ToLower(message)
	if strings.Contains(lower, "overloaded") || strings.Contains(lower, "malformed json") {
		return true
	}
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Status == 429 {
		return true
	}
	var statusErr interface{ HTTPStatus() int }
	if errors.As(err, &statusErr) && statusErr.HTTPStatus() == 429 {
		return true
	}
	return false
}

// parseRetryAfterSeconds 模拟 JS parseInt(value, 10)：取前导整数，失败返回 0。
func parseRetryAfterSeconds(value string) float64 {
	trimmed := strings.TrimSpace(value)
	end := 0
	for end < len(trimmed) && trimmed[end] >= '0' && trimmed[end] <= '9' {
		end++
	}
	if end == 0 {
		return 0
	}
	parsed, err := strconv.ParseFloat(trimmed[:end], 64)
	if err != nil {
		return 0
	}
	return parsed
}

// WithExponentialBackoff 调用 apiCall，并在限流/过载错误时按指数退避重试。
// 其它错误原样抛出；用尽 maxTries 后返回原实现的固定错误文案。
func WithExponentialBackoff[T any](
	ctx context.Context,
	apiCall func() (T, error),
	maxTries int,
	initialDelaySeconds float64,
) (T, error) {
	var zero T
	for attempt := 0; attempt < maxTries; attempt++ {
		result, err := apiCall()
		if err == nil {
			return result, nil
		}
		if !isRetryableBackoffError(err) {
			return zero, err
		}

		delay := initialDelaySeconds * math.Pow(2, float64(attempt))
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.RetryAfter != "" {
			delay = parseRetryAfterSeconds(apiErr.RetryAfter)
		}
		fmt.Printf("Hit rate limit. Retrying in %v seconds (attempt %d)\n", delay, attempt+1)

		if wait := time.Duration(delay * float64(time.Second)); wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				return zero, ctx.Err()
			case <-timer.C:
			}
		}
	}
	return zero, fmt.Errorf("Failed to make API call after %d retries", maxTries)
}
