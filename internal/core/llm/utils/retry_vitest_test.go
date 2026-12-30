// retry 的 parity 测试。
// 来源：core/llm/utils/retry.vitest.ts
package utils

import (
	"errors"
	"net/http"
	"testing"
	"time"
)

func intPtr(value int) *int           { return &value }
func floatPtr(value float64) *float64 { return &value }

func TestRetryAsyncSucceedsOnFirstAttempt(t *testing.T) {
	calls := 0
	result, err := RetryAsync(func() (string, error) {
		calls++
		return "success", nil
	})
	if err != nil || result != "success" || calls != 1 {
		t.Fatalf("result=%q err=%v calls=%d", result, err, calls)
	}
}

func TestRetryAsyncRetriesRetryableError(t *testing.T) {
	calls := 0
	result, err := RetryAsync(func() (string, error) {
		calls++
		if calls == 1 {
			return "", &RetryError{Message: "ECONNRESET", Code: "ECONNRESET"}
		}
		return "success", nil
	}, RetryOptions{MaxAttempts: intPtr(2), BaseDelay: intPtr(10), JitterFactor: floatPtr(0)})
	if err != nil || result != "success" || calls != 2 {
		t.Fatalf("result=%q err=%v calls=%d", result, err, calls)
	}
}

func TestRetryAsyncDoesNotRetryNonRetryableError(t *testing.T) {
	calls := 0
	_, err := RetryAsync(func() (string, error) {
		calls++
		return "", &RetryError{Message: "Bad Request", Status: 400}
	})
	if err == nil || err.Error() != "Bad Request" || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestRetryAsyncRespectsMaxAttempts(t *testing.T) {
	calls := 0
	_, err := RetryAsync(func() (string, error) {
		calls++
		return "", &RetryError{Message: "ECONNRESET", Code: "ECONNRESET"}
	}, RetryOptions{MaxAttempts: intPtr(3), BaseDelay: intPtr(10), JitterFactor: floatPtr(0)})
	if err == nil || err.Error() != "ECONNRESET" || calls != 3 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestRetryAsyncThrowsLastError(t *testing.T) {
	calls := 0
	_, err := RetryAsync(func() (string, error) {
		calls++
		switch calls {
		case 1:
			return "", &RetryError{Message: "First error", Code: "ECONNRESET"}
		case 2:
			return "", &RetryError{Message: "Second error", Code: "ECONNRESET"}
		default:
			return "", &RetryError{Message: "Last error", Code: "ECONNRESET"}
		}
	}, RetryOptions{MaxAttempts: intPtr(3), BaseDelay: intPtr(10), JitterFactor: floatPtr(0)})
	if err == nil || err.Error() != "Last error" || calls != 3 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestRetryAsyncRetryableStatusesAndMessages(t *testing.T) {
	cases := []struct {
		name string
		err  error
	}{
		{"HTTP 429", &RetryError{Message: "Too Many Requests", Status: 429}},
		{"embedded 429", errors.New(`Error from API: {"error":{"code":429,"message":"Resource exhausted"}}`)},
		{"embedded 429 with space", errors.New(`Error from API: {"error":{"code": 429,"message":"Rate limit exceeded"}}`)},
		{"HTTP 5xx", &RetryError{Message: "Internal Server Error", Status: 500}},
		{"AWS SDK error", &RetryError{Message: "Throttling", Name: "ThrottlingException", Fault: "client", Metadata: map[string]any{"httpStatusCode": 429}}},
		{"overloaded", errors.New("The server is overloaded, please try again")},
		{"malformed json", errors.New("Malformed JSON received from Bedrock: ...")},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			result, err := RetryAsync(func() (string, error) {
				calls++
				if calls == 1 {
					return "", tc.err
				}
				return "success", nil
			}, RetryOptions{MaxAttempts: intPtr(2), BaseDelay: intPtr(10), JitterFactor: floatPtr(0)})
			if err != nil || result != "success" || calls != 2 {
				t.Fatalf("result=%q err=%v calls=%d", result, err, calls)
			}
		})
	}
}

func TestRetryAsyncDoesNotRetryAbortError(t *testing.T) {
	calls := 0
	_, err := RetryAsync(func() (string, error) {
		calls++
		return "", &RetryError{Message: "Aborted", Name: "AbortError"}
	})
	if err == nil || err.Error() != "Aborted" || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestRetryAsyncCustomShouldRetry(t *testing.T) {
	calls := 0
	attempts := []int{}
	_, err := RetryAsync(func() (string, error) {
		calls++
		return "", errors.New("Custom Error")
	}, RetryOptions{
		MaxAttempts:  intPtr(2),
		BaseDelay:    intPtr(10),
		JitterFactor: floatPtr(0),
		ShouldRetry: func(err error, attempt int) bool {
			attempts = append(attempts, attempt)
			return true
		},
	})
	if err == nil || err.Error() != "Custom Error" || calls != 2 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
	if len(attempts) != 2 || attempts[0] != 1 || attempts[1] != 2 {
		t.Fatalf("attempts = %v", attempts)
	}
}

func TestWithRetryWrappedFunction(t *testing.T) {
	attempts := 0
	wrapped := WithRetry(func() (string, error) {
		attempts++
		if attempts < 3 {
			return "", &RetryError{Message: "ECONNRESET", Code: "ECONNRESET"}
		}
		return "success", nil
	}, RetryOptions{MaxAttempts: intPtr(3), BaseDelay: intPtr(10), JitterFactor: floatPtr(0)})

	result, err := wrapped()
	if err != nil || result != "success" || attempts != 3 {
		t.Fatalf("result=%q err=%v attempts=%d", result, err, attempts)
	}

	attempts = 0
	failing := WithRetry(func() (string, error) {
		attempts++
		switch attempts {
		case 1:
			return "", &RetryError{Message: "First decorator error", Code: "ECONNRESET"}
		case 2:
			return "", &RetryError{Message: "Second decorator error", Code: "ECONNRESET"}
		default:
			return "", &RetryError{Message: "Last decorator error", Code: "ECONNRESET"}
		}
	}, RetryOptions{MaxAttempts: intPtr(3), BaseDelay: intPtr(10), JitterFactor: floatPtr(0)})
	if _, err := failing(); err == nil || err.Error() != "Last decorator error" || attempts != 3 {
		t.Fatalf("err=%v attempts=%d", err, attempts)
	}
}

func TestWithLLMRetryDefaults(t *testing.T) {
	attempts := 0
	wrapped := WithLLMRetry(func() (string, error) {
		attempts++
		if attempts < 2 {
			return "", &RetryError{Message: "Too Many Requests", Status: 429}
		}
		return "success", nil
	}, RetryOptions{BaseDelay: intPtr(10), JitterFactor: floatPtr(0)})
	result, err := wrapped()
	if err != nil || result != "success" || attempts != 2 {
		t.Fatalf("result=%q err=%v attempts=%d", result, err, attempts)
	}
}

func TestRetryAsyncExponentialBackoffWithJitter(t *testing.T) {
	delays := []int{}
	_, err := RetryAsync(func() (string, error) {
		return "", &RetryError{Message: "ECONNRESET", Code: "ECONNRESET"}
	}, RetryOptions{
		MaxAttempts:  intPtr(3),
		BaseDelay:    intPtr(1000),
		JitterFactor: floatPtr(0),
		OnRetry: func(err error, attempt int, delay int) {
			delays = append(delays, delay)
		},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	if len(delays) != 2 || delays[0] != 1000 || delays[1] != 2000 {
		t.Fatalf("delays = %v", delays)
	}

	delays = nil
	_, err = RetryAsync(func() (string, error) {
		return "", &RetryError{Message: "ECONNRESET", Code: "ECONNRESET"}
	}, RetryOptions{
		MaxAttempts:  intPtr(4),
		BaseDelay:    intPtr(1000),
		MaxDelay:     intPtr(2500),
		JitterFactor: floatPtr(0),
		OnRetry: func(err error, attempt int, delay int) {
			delays = append(delays, delay)
		},
	})
	if err == nil {
		t.Fatal("expected error")
	}
	want := []int{1000, 2000, 2500}
	if len(delays) != len(want) {
		t.Fatalf("delays = %v", delays)
	}
	for i, value := range want {
		if delays[i] != value {
			t.Fatalf("delays = %v, want %v", delays, want)
		}
	}
}

func TestRetryAsyncRateLimitHeaders(t *testing.T) {
	t.Run("retry-after seconds", func(t *testing.T) {
		delays := []int{}
		calls := 0
		_, err := RetryAsync(func() (string, error) {
			calls++
			if calls == 1 {
				return "", &RetryError{Message: "Too Many Requests", Status: 429, Headers: map[string]string{"retry-after": "1"}}
			}
			return "success", nil
		}, RetryOptions{MaxAttempts: intPtr(2), BaseDelay: intPtr(100), OnRetry: func(err error, attempt int, delay int) {
			delays = append(delays, delay)
		}})
		if err != nil || calls != 2 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
		if len(delays) != 1 || delays[0] <= 940 || delays[0] >= 1080 {
			t.Fatalf("delays = %v", delays)
		}
	})

	t.Run("x-ratelimit-reset", func(t *testing.T) {
		delays := []int{}
		calls := 0
		_, err := RetryAsync(func() (string, error) {
			calls++
			if calls == 1 {
				return "", &RetryError{Message: "Rate limited", Status: 429, Headers: map[string]string{"x-ratelimit-reset": "0.5"}}
			}
			return "success", nil
		}, RetryOptions{MaxAttempts: intPtr(2), BaseDelay: intPtr(100), OnRetry: func(err error, attempt int, delay int) {
			delays = append(delays, delay)
		}})
		if err != nil || calls != 2 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
		if len(delays) != 1 || delays[0] <= 470 || delays[0] >= 540 {
			t.Fatalf("delays = %v", delays)
		}
	})

	t.Run("HTTP date retry-after capped", func(t *testing.T) {
		delays := []int{}
		futureDate := time.Now().Add(2 * time.Second).UTC().Format(http.TimeFormat)
		calls := 0
		_, err := RetryAsync(func() (string, error) {
			calls++
			if calls == 1 {
				return "", &RetryError{Message: "Rate limited", Status: 429, Headers: map[string]string{"retry-after": futureDate}}
			}
			return "success", nil
		}, RetryOptions{MaxAttempts: intPtr(2), BaseDelay: intPtr(100), MaxDelay: intPtr(300), OnRetry: func(err error, attempt int, delay int) {
			delays = append(delays, delay)
		}})
		if err != nil || calls != 2 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
		if len(delays) != 1 || delays[0] < 280 || delays[0] > 320 {
			t.Fatalf("delays = %v", delays)
		}
	})

	t.Run("fallback to exponential without headers", func(t *testing.T) {
		delays := []int{}
		calls := 0
		_, err := RetryAsync(func() (string, error) {
			calls++
			if calls == 1 {
				return "", &RetryError{Message: "Server Error", Status: 500}
			}
			return "success", nil
		}, RetryOptions{MaxAttempts: intPtr(2), BaseDelay: intPtr(50), JitterFactor: floatPtr(0), OnRetry: func(err error, attempt int, delay int) {
			delays = append(delays, delay)
		}})
		if err != nil || calls != 2 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
		if len(delays) != 1 || delays[0] != 50 {
			t.Fatalf("delays = %v", delays)
		}
	})

	t.Run("maxDelay caps header delay", func(t *testing.T) {
		delays := []int{}
		calls := 0
		_, err := RetryAsync(func() (string, error) {
			calls++
			if calls == 1 {
				return "", &RetryError{Message: "Rate limited", Status: 429, Headers: map[string]string{"retry-after": "10"}}
			}
			return "success", nil
		}, RetryOptions{MaxAttempts: intPtr(2), BaseDelay: intPtr(100), MaxDelay: intPtr(200), OnRetry: func(err error, attempt int, delay int) {
			delays = append(delays, delay)
		}})
		if err != nil || calls != 2 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
		if len(delays) != 1 || delays[0] < 190 || delays[0] > 200 {
			t.Fatalf("delays = %v", delays)
		}
	})

	t.Run("case-insensitive header name", func(t *testing.T) {
		delays := []int{}
		calls := 0
		_, err := RetryAsync(func() (string, error) {
			calls++
			if calls == 1 {
				return "", &RetryError{Message: "Rate limited", Status: 429, Headers: map[string]string{"Retry-After": "0.3"}}
			}
			return "success", nil
		}, RetryOptions{MaxAttempts: intPtr(2), BaseDelay: intPtr(100), MaxDelay: intPtr(300), OnRetry: func(err error, attempt int, delay int) {
			delays = append(delays, delay)
		}})
		if err != nil || calls != 2 {
			t.Fatalf("err=%v calls=%d", err, calls)
		}
		if len(delays) != 1 || delays[0] <= 284 || delays[0] >= 316 {
			t.Fatalf("delays = %v", delays)
		}
	})
}
