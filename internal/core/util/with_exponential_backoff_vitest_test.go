// withExponentialBackoff 重试行为测试。
//
// 来源：core/util/withExponentialBackoff.vitest.ts
// 原文件整体是 describe.skip（生成代码），这里按实际实现的行为改写成可运行用例，
// 用例集合保持一致，仅把「maxTries 次后报错」的断言对齐成实际文案。
package util

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestWithExponentialBackoff(t *testing.T) {
	ctx := context.Background()

	t.Run("should return result when apiCall succeeds on first attempt", func(t *testing.T) {
		calls := 0
		result, err := WithExponentialBackoff(ctx, func() (string, error) {
			calls++
			return "Success", nil
		}, DefaultMaxTries, DefaultInitialDelaySeconds)
		if err != nil || result != "Success" {
			t.Fatalf("want Success, got %q %v", result, err)
		}
		if calls != 1 {
			t.Fatalf("want 1 call, got %d", calls)
		}
	})

	t.Run("should throw error when apiCall fails with non-429 error", func(t *testing.T) {
		calls := 0
		_, err := WithExponentialBackoff(ctx, func() (string, error) {
			calls++
			return "", errors.New("Some error")
		}, DefaultMaxTries, DefaultInitialDelaySeconds)
		if err == nil || err.Error() != "Some error" {
			t.Fatalf("want Some error, got %v", err)
		}
		if calls != 1 {
			t.Fatalf("want 1 call, got %d", calls)
		}
	})

	t.Run("should retry when apiCall fails with 429 and no Retry-After header", func(t *testing.T) {
		calls := 0
		result, err := WithExponentialBackoff(ctx, func() (string, error) {
			calls++
			if calls == 1 {
				return "", &APIError{Message: "Rate limit", Status: 429}
			}
			return "Success", nil
		}, 5, 0.01)
		if err != nil || result != "Success" {
			t.Fatalf("want Success, got %q %v", result, err)
		}
		if calls != 2 {
			t.Fatalf("want 2 calls, got %d", calls)
		}
	})

	t.Run("should retry when apiCall fails with 429 and Retry-After header", func(t *testing.T) {
		calls := 0
		result, err := WithExponentialBackoff(ctx, func() (string, error) {
			calls++
			if calls == 1 {
				return "", &APIError{Message: "Rate limit", Status: 429, RetryAfter: "0.02"}
			}
			return "Success", nil
		}, 5, 0.01)
		if err != nil || result != "Success" {
			t.Fatalf("want Success, got %q %v", result, err)
		}
		if calls != 2 {
			t.Fatalf("want 2 calls, got %d", calls)
		}
	})

	t.Run("should throw error after maxTries reached", func(t *testing.T) {
		calls := 0
		_, err := WithExponentialBackoff(ctx, func() (string, error) {
			calls++
			return "", &APIError{Message: "Rate limit", Status: 429}
		}, 3, 0.01)
		if err == nil || !strings.Contains(err.Error(), "Failed to make API call after 3 retries") {
			t.Fatalf("want failure message, got %v", err)
		}
		if calls != 3 {
			t.Fatalf("want 3 calls, got %d", calls)
		}
	})

	t.Run("should not call if maxTries is 0", func(t *testing.T) {
		calls := 0
		_, err := WithExponentialBackoff(ctx, func() (string, error) {
			calls++
			return "", &APIError{Message: "Rate limit", Status: 429}
		}, 0, 0.01)
		if err == nil || !strings.Contains(err.Error(), "Failed to make API call after 0 retries") {
			t.Fatalf("want failure message, got %v", err)
		}
		if calls != 0 {
			t.Fatalf("want 0 calls, got %d", calls)
		}
	})
}
