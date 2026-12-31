package test

import (
	"testing"
	"time"
)

// WaitFor 轮询等待异步条件成立，超时后直接判失败；替代固定 sleep 后再断言，避免慢机器上偶发失败。
func WaitFor(t testing.TB, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if !time.Now().Before(deadline) {
			t.Fatalf("等待超时（%s）：%s", timeout, what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}
