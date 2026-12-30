// 文件说明：Redis 总线集成测试，未设置 BAREZEN_TEST_REDIS_ADDR 时自动跳过。
package bus

import (
	"context"
	"os"
	"testing"
	"time"
)

// TestRedisBusIntegration 在真实 Redis 上验证发布订阅与键值操作。
func TestRedisBusIntegration(t *testing.T) {
	addr := os.Getenv("BAREZEN_TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("未设置 BAREZEN_TEST_REDIS_ADDR，跳过 Redis 集成测试")
	}
	r, err := NewRedis(addr)
	if err != nil {
		t.Fatalf("new redis: %v", err)
	}
	defer r.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	channel := "barezen:test:events"
	got := make(chan string, 1)
	if err := r.Subscribe(ctx, channel, func(payload []byte) {
		got <- string(payload)
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := r.Publish(ctx, channel, []byte("hello")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	select {
	case msg := <-got:
		if msg != "hello" {
			t.Fatalf("message = %q, want hello", msg)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("no message from redis")
	}

	key := "barezen:test:key"
	if err := r.Set(ctx, key, "v1", 30*time.Second); err != nil {
		t.Fatalf("set: %v", err)
	}
	if val, err := r.Get(ctx, key); err != nil || val != "v1" {
		t.Fatalf("get = %q, err = %v", val, err)
	}
	keys, err := r.Keys(ctx, "barezen:test:*")
	if err != nil || len(keys) != 1 || keys[0] != key {
		t.Fatalf("keys = %#v, err = %v", keys, err)
	}
	if err := r.Delete(ctx, key); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if val, err := r.Get(ctx, key); err != nil || val != "" {
		t.Fatalf("get after delete = %q, err = %v", val, err)
	}
}
