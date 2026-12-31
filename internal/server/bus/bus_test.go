// 文件说明：总线接口辅助函数与内存实现的单元测试。
package bus

import (
	"context"
	"testing"
	"time"
)

// TestMemoryBusPublishSubscribe 验证内存总线按频道投递且取消订阅后不再收到消息。
func TestMemoryBusPublishSubscribe(t *testing.T) {
	b := NewMemory()
	defer b.Close()
	ctx, cancel := context.WithCancel(context.Background())
	got := make(chan string, 4)
	if err := b.Subscribe(ctx, EventsChannel, func(payload []byte) {
		got <- string(payload)
	}); err != nil {
		t.Fatalf("subscribe: %v", err)
	}
	if err := b.Publish(ctx, EventsChannel, []byte("ping")); err != nil {
		t.Fatalf("publish: %v", err)
	}
	select {
	case msg := <-got:
		if msg != "ping" {
			t.Fatalf("message = %q", msg)
		}
	case <-time.After(time.Second):
		t.Fatalf("no message delivered")
	}
	cancel()
	time.Sleep(20 * time.Millisecond)
	if err := b.Publish(context.Background(), EventsChannel, []byte("after-cancel")); err != nil {
		t.Fatalf("publish after cancel: %v", err)
	}
	select {
	case msg := <-got:
		t.Fatalf("unexpected message after cancel: %q", msg)
	case <-time.After(50 * time.Millisecond):
	}
}

// TestMemoryBusKeysAndTTL 验证键值读写、模式匹配与过期时间。
func TestMemoryBusKeysAndTTL(t *testing.T) {
	b := NewMemory()
	defer b.Close()
	ctx := context.Background()
	_ = b.Set(ctx, PresenceKey("a@example.com", "inst-1"), "1", time.Minute)
	_ = b.Set(ctx, RouteKey("s-1"), "inst-1", time.Minute)
	_ = b.Set(ctx, "expiring", "1", 20*time.Millisecond)

	keys, err := b.Keys(ctx, PresencePrefix+"*")
	if err != nil || len(keys) != 1 || keys[0] != "barezen:presence:a@example.com:inst-1" {
		t.Fatalf("presence keys = %#v, err = %v", keys, err)
	}
	if val, _ := b.Get(ctx, RouteKey("s-1")); val != "inst-1" {
		t.Fatalf("route value = %q", val)
	}
	// TTL 由后台时钟扫描生效，轮询等到键真正过期。
	deadline := time.Now().Add(3 * time.Second)
	for {
		if val, _ := b.Get(ctx, "expiring"); val == "" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("expired key still readable: %q", func() string { val, _ := b.Get(ctx, "expiring"); return val }())
		}
		time.Sleep(5 * time.Millisecond)
	}
	_ = b.Delete(ctx, RouteKey("s-1"))
	if val, _ := b.Get(ctx, RouteKey("s-1")); val != "" {
		t.Fatalf("deleted key still readable: %q", val)
	}
}

// TestKeyHelpers 验证在线状态键与会话路由键的格式约定。
func TestKeyHelpers(t *testing.T) {
	if got := PresenceKey("u@example.com", "node-1"); got != "barezen:presence:u@example.com:node-1" {
		t.Fatalf("presence key = %q", got)
	}
	if got := RouteKey("s-42"); got != "barezen:route:session:s-42" {
		t.Fatalf("route key = %q", got)
	}
}

// TestNewRedisEmptyAddr 验证空地址会被拒绝。
func TestNewRedisEmptyAddr(t *testing.T) {
	if _, err := NewRedis("  "); err == nil {
		t.Fatalf("expected error for empty address")
	}
}
