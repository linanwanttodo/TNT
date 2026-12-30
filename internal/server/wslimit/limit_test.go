// 文件说明：测试全局连接预算的占用、归还、并发上限与环境变量解析。
package wslimit

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestBudgetAcquireRelease 验证预算按上限放行、满额拒绝且归还后可再次占用。
func TestBudgetAcquireRelease(t *testing.T) {
	b := New(2)
	if !b.Acquire() || !b.Acquire() {
		t.Fatalf("前两个连接应被允许")
	}
	if b.Acquire() {
		t.Fatalf("超过上限的连接应被拒绝")
	}
	if b.InUse() != 2 || b.Limit() != 2 {
		t.Fatalf("InUse = %d, Limit = %d, 期望均为 2", b.InUse(), b.Limit())
	}
	b.Release()
	if b.InUse() != 1 {
		t.Fatalf("归还后 InUse = %d, 期望 1", b.InUse())
	}
	if !b.Acquire() {
		t.Fatalf("归还名额后应允许新连接")
	}
	// 重复归还不得使计数低于零。
	for i := 0; i < 5; i++ {
		b.Release()
	}
	if b.InUse() != 0 {
		t.Fatalf("重复归还后 InUse = %d, 期望 0", b.InUse())
	}
}

// TestBudgetConcurrent 验证并发抢占时同时占用的连接数不会超过上限。
func TestBudgetConcurrent(t *testing.T) {
	const limit = 10
	b := New(limit)
	var held, peak atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !b.Acquire() {
				return
			}
			n := held.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(5 * time.Millisecond)
			held.Add(-1)
			b.Release()
		}()
	}
	wg.Wait()
	if got := peak.Load(); got > limit {
		t.Fatalf("并发占用峰值 = %d, 不得超过 %d", got, limit)
	}
	if b.InUse() != 0 {
		t.Fatalf("全部归还后 InUse = %d, 期望 0", b.InUse())
	}
}

// TestMaxFromEnv 验证环境变量解析与非法值回退。
func TestMaxFromEnv(t *testing.T) {
	t.Setenv(EnvMaxConnections, "2048")
	if got := MaxFromEnv(); got != 2048 {
		t.Fatalf("MaxFromEnv = %d, 期望 2048", got)
	}
	if got := NewFromEnv().Limit(); got != 2048 {
		t.Fatalf("NewFromEnv().Limit = %d, 期望 2048", got)
	}
	for _, bad := range []string{"", "abc", "0", "-1", "1.5"} {
		t.Setenv(EnvMaxConnections, bad)
		if got := MaxFromEnv(); got != DefaultMaxConnections {
			t.Fatalf("非法值 %q 应回退到默认上限，得到 %d", bad, got)
		}
	}
	if b := New(0); b.Limit() != DefaultMaxConnections {
		t.Fatalf("New(0).Limit = %d, 期望默认上限", b.Limit())
	}
}
