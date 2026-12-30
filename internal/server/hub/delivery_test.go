// 文件说明：验证按频道订阅投递、发送队列丢弃最旧帧与重同步通知、增量合并与时序保持。
package hub

import (
	"encoding/json"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// nextEvent 从客户端发送队列读取下一帧并解析为事件。
func nextEvent(t *testing.T, c *Client, wait time.Duration) protocol.Event {
	t.Helper()
	select {
	case raw := <-c.send:
		var ev protocol.Event
		if err := json.Unmarshal(raw, &ev); err != nil {
			t.Fatalf("unmarshal event %q: %v", raw, err)
		}
		return ev
	case <-time.After(wait):
		t.Fatalf("等待事件超时")
		return protocol.Event{}
	}
}

// expectNoEvent 断言在短暂等待内队列为空。
func expectNoEvent(t *testing.T, c *Client) {
	t.Helper()
	select {
	case raw := <-c.send:
		t.Fatalf("不应收到事件: %s", raw)
	case <-time.After(20 * time.Millisecond):
	}
}

// TestBroadcastDeliversOnlyToChannelSubscribers 验证广播只投递给目标频道的订阅者。
func TestBroadcastDeliversOnlyToChannelSubscribers(t *testing.T) {
	h := newTestHub(t)
	ch1 := protocol.ChannelChat + "one"
	ch2 := protocol.ChannelChat + "two"
	a := newClient(nil, "")
	b := newClient(nil, "")
	c1 := newClient(nil, "")
	h.addClient(a)
	h.addClient(b)
	h.addClient(c1)
	h.subscribeChannel(a, ch1)
	h.subscribeChannel(b, ch2)
	h.subscribeChannel(c1, ch1)

	h.broadcast(protocol.EventMessage("chat/turnStarted", map[string]any{"chat": "one", "turnId": "t1"}))
	if ev := nextEvent(t, a, time.Second); ev.Params["chat"] != "one" {
		t.Fatalf("订阅者 A 收到错误事件: %+v", ev)
	}
	if ev := nextEvent(t, c1, time.Second); ev.Params["chat"] != "one" {
		t.Fatalf("订阅者 C 收到错误事件: %+v", ev)
	}
	expectNoEvent(t, b)

	h.unsubscribeChannel(a, ch1)
	h.broadcast(protocol.EventMessage("chat/turnCancelled", map[string]any{"chat": "one", "turnId": "t2"}))
	expectNoEvent(t, a)
	if ev := nextEvent(t, c1, time.Second); ev.Method != "chat/turnCancelled" {
		t.Fatalf("取消订阅后 C 未收到事件: %+v", ev)
	}
}

// TestSendQueueDropsOldestAndSignalsResync 验证队列满时丢弃最旧帧、保留最新帧并生成重同步标记。
func TestSendQueueDropsOldestAndSignalsResync(t *testing.T) {
	h := newTestHub(t)
	ch := protocol.ChannelChat + "slow"
	c := &Client{send: make(chan []byte, 2), done: make(chan struct{}), subs: map[string]bool{}}
	h.addClient(c)
	h.subscribeChannel(c, ch)

	for i := 1; i <= 4; i++ {
		h.broadcast(protocol.EventMessage("chat/turnComplete", map[string]any{"chat": "slow", "turnId": strconv.Itoa(i)}))
	}
	// 容量为 2 的队列应保留第 3、4 帧，最旧的第 1、2 帧被丢弃。
	first := nextEvent(t, c, time.Second)
	second := nextEvent(t, c, time.Second)
	if first.Params["turnId"] != "3" || second.Params["turnId"] != "4" {
		t.Fatalf("队列保留帧 = %v,%v，期望 3,4", first.Params["turnId"], second.Params["turnId"])
	}
	dropped, ok := c.takeResync()
	if !ok || dropped != 2 {
		t.Fatalf("重同步标记 = (%d,%v)，期望 (2,true)", dropped, ok)
	}
	if _, ok := c.takeResync(); ok {
		t.Fatalf("重同步标记应只消费一次")
	}
	var notice protocol.Event
	if err := json.Unmarshal(resyncFrame(dropped), &notice); err != nil {
		t.Fatalf("解析重同步帧失败: %v", err)
	}
	if notice.Method != resyncEventMethod {
		t.Fatalf("重同步方法 = %q，期望 %q", notice.Method, resyncEventMethod)
	}
	if notice.Params["action"] != "reconnect" {
		t.Fatalf("重同步动作 = %v，期望 reconnect", notice.Params["action"])
	}
}

// TestDeltaCoalescingFlushAndBarrier 验证增量在窗口内合并，且在非增量事件前按顺序冲刷。
func TestDeltaCoalescingFlushAndBarrier(t *testing.T) {
	h := newTestHub(t)
	ch := protocol.ChannelChat + "stream"
	c := newClient(nil, "")
	h.addClient(c)
	h.subscribeChannel(c, ch)

	for _, part := range []string{"a", "b", "c", "d"} {
		h.broadcast(protocol.EventMessage("chat/delta", map[string]any{
			"chat": "stream", "turnId": "t1", "partId": "p1", "content": part,
		}))
	}
	// turnComplete 作为屏障：先冲刷合并后的 delta，再发送完成事件。
	h.broadcast(protocol.EventMessage("chat/turnComplete", map[string]any{"chat": "stream", "turnId": "t1"}))

	delta := nextEvent(t, c, time.Second)
	if delta.Method != "chat/delta" || delta.Params["content"] != "abcd" {
		t.Fatalf("合并增量 = %+v，期望 chat/delta 内容 abcd", delta)
	}
	complete := nextEvent(t, c, time.Second)
	if complete.Method != "chat/turnComplete" {
		t.Fatalf("屏障后事件 = %q，期望 chat/turnComplete", complete.Method)
	}

	// 无后续事件时由定时器在合并窗口后自动冲刷。
	h.broadcast(protocol.EventMessage("chat/delta", map[string]any{
		"chat": "stream", "turnId": "t2", "partId": "p2", "content": "late",
	}))
	timed := nextEvent(t, c, time.Second)
	if timed.Method != "chat/delta" || timed.Params["content"] != "late" {
		t.Fatalf("定时冲刷事件 = %+v", timed)
	}
}

// TestSubscriptionsConcurrent 验证并发订阅、退订与广播不会触发数据竞争或 panic。
func TestSubscriptionsConcurrent(t *testing.T) {
	h := newTestHub(t)
	ch := protocol.ChannelChat + "race"
	c := newClient(nil, "")
	h.addClient(c)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				h.subscribeChannel(c, ch)
			}
		}()
		go func() {
			defer wg.Done()
			for i := 0; i < 100; i++ {
				h.broadcast(protocol.EventMessage("chat/delta", map[string]any{
					"chat": "race", "turnId": "t", "partId": "p", "content": "x",
				}))
			}
		}()
	}
	wg.Wait()
	h.flushAllDeltas()
}

// TestRootAutoSubscribeAndSessionChatAlias 验证根事件默认送达所有连接，且会话频道与聊天频道互通。
func TestRootAutoSubscribeAndSessionChatAlias(t *testing.T) {
	h := newTestHub(t)
	a := newClient(nil, "")
	b := newClient(nil, "")
	h.addClient(a)
	h.addClient(b)
	h.subscribeChannel(a, protocol.ChannelChat+"s-9")

	h.broadcast(protocol.EventMessage("sessionAdded", map[string]any{"channel": protocol.ChannelRoot}))
	if ev := nextEvent(t, a, time.Second); ev.Method != "sessionAdded" {
		t.Fatalf("A 未收到根事件: %+v", ev)
	}
	if ev := nextEvent(t, b, time.Second); ev.Method != "sessionAdded" {
		t.Fatalf("B 未收到根事件: %+v", ev)
	}

	h.broadcast(protocol.EventMessage("sessionRemoved", map[string]any{"session": "s-9"}))
	if ev := nextEvent(t, a, time.Second); ev.Method != "sessionRemoved" {
		t.Fatalf("A 未收到会话频道事件: %+v", ev)
	}
	expectNoEvent(t, b)
}
