// 文件说明：对比旧版全量扫描广播与新版按频道订阅广播在 5000 个模拟客户端下的吞吐与分配。
package hub

import (
	"encoding/json"
	"testing"

	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// newBenchHub 构造不依赖磁盘与数据库的最小 Hub，用于广播基准测试。
func newBenchHub() *Hub {
	return &Hub{
		sessions:      map[string]*Session{},
		clients:       map[*Client]bool{},
		channels:      map[string]map[*Client]struct{}{},
		runs:          map[string]*activeRun{},
		pendingInput:  map[string]map[string]any{},
		acpSessions:   map[string]string{},
		checkpoints:   map[string][]*Checkpoint{},
		turnBaselines: map[string]map[string]string{},
		attachments:   map[string]*AttachmentRecord{},
		deltas:        map[deltaKey]*deltaBatch{},
	}
}

// benchSubscribe 向 Hub 注册 n 个订阅了指定频道的模拟客户端，并后台消费队列。
func benchSubscribe(h *Hub, ch string, n int) ([]*Client, func()) {
	clients := make([]*Client, 0, n)
	stop := make(chan struct{})
	for i := 0; i < n; i++ {
		c := &Client{
			send: make(chan []byte, clientSendQueueSize),
			done: make(chan struct{}),
			subs: map[string]bool{},
		}
		h.addClient(c)
		h.subscribeChannel(c, ch)
		clients = append(clients, c)
		go func(c *Client) {
			for {
				select {
				case <-stop:
					return
				case <-c.send:
				}
			}
		}(c)
	}
	return clients, func() { close(stop) }
}

// BenchmarkBroadcastLegacyScan5000 复现旧实现：每次广播扫描全部客户端并逐客户端 JSON 编码。
func BenchmarkBroadcastLegacyScan5000(b *testing.B) {
	h := newBenchHub()
	ch := protocol.ChannelChat + "bench"
	clients, cleanup := benchSubscribe(h, ch, 5000)
	defer cleanup()
	ev := protocol.EventMessage("chat/turnComplete", map[string]any{
		"chat": "bench", "turnId": "t1", "duration": int64(12),
	})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		// 旧版路径不区分频道，向全部客户端扇出且每客户端独立序列化。
		for _, c := range clients {
			raw, _ := json.Marshal(ev)
			select {
			case c.send <- raw:
			default:
			}
		}
	}
}

// BenchmarkBroadcastChannelMap5000 测量新实现：按频道订阅者集合扇出，事件仅序列化一次。
func BenchmarkBroadcastChannelMap5000(b *testing.B) {
	h := newBenchHub()
	ch := protocol.ChannelChat + "bench"
	_, cleanup := benchSubscribe(h, ch, 5000)
	defer cleanup()
	ev := protocol.EventMessage("chat/turnComplete", map[string]any{
		"chat": "bench", "turnId": "t1", "duration": int64(12),
	})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		h.broadcast(ev)
	}
}

// BenchmarkDeltaCoalesce5000 测量 5000 个订阅者下，一批 10 个小增量帧合并为单次扇出的成本。
func BenchmarkDeltaCoalesce5000(b *testing.B) {
	h := newBenchHub()
	ch := protocol.ChannelChat + "bench"
	_, cleanup := benchSubscribe(h, ch, 5000)
	defer cleanup()
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := 0; j < 10; j++ {
			h.broadcast(protocol.EventMessage("chat/delta", map[string]any{
				"chat": "bench", "turnId": "t1", "partId": "p1", "content": "chunk",
			}))
		}
		// 屏障事件触发合并增量的同步冲刷。
		h.broadcast(protocol.EventMessage("chat/turnComplete", map[string]any{"chat": "bench", "turnId": "t1"}))
	}
}
