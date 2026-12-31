// 文件说明：实现 Hub 的扩展能力：按频道订阅索引、每客户端有界发送队列、
// 小帧增量合并以及编码缓冲区复用，避免全量客户端扫描和锁内 IO。
package hub

import (
	"bytes"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

const (
	// clientSendQueueSize 是单个客户端待发送帧队列的容量上限。
	clientSendQueueSize = 256
	// deltaCoalesceWindow 是小帧合并窗口，落在 20-50ms 区间内。
	deltaCoalesceWindow = 30 * time.Millisecond
	// resyncEventMethod 是发送队列溢出后下发给客户端的重同步通知方法。
	resyncEventMethod = "hub/resyncRequired"
)

// newClient 创建一个带默认有界发送队列的客户端。
func newClient(conn *websocket.Conn, email string) *Client {
	return &Client{
		conn:  conn,
		send:  make(chan []byte, clientSendQueueSize),
		done:  make(chan struct{}),
		subs:  map[string]bool{},
		email: email,
	}
}

// enqueue 将已序列化的帧放入有界发送队列。
// 队列满时丢弃最旧的一帧为新帧腾出空间，并记录一次重同步标记，
// 由写循环在下一帧写出后补发 hub/resyncRequired 通知，客户端可据此调用 reconnect 补齐事件。
func (c *Client) enqueue(b []byte) {
	if c == nil || c.send == nil {
		return
	}
	select {
	case <-c.done:
		return
	default:
	}
	select {
	case c.send <- b:
		return
	default:
	}
	// 队列已满：先丢弃最旧帧，再写入新帧。
	select {
	case <-c.send:
	default:
	}
	select {
	case c.send <- b:
	default:
	}
	c.markResync()
}

// markResync 记录队列溢出；多次溢出在写循环补发前合并为一条通知。
func (c *Client) markResync() {
	c.resyncMu.Lock()
	c.resyncPending = true
	c.resyncDropped++
	c.resyncMu.Unlock()
}

// takeResync 取出并重置待发送的重同步标记。
func (c *Client) takeResync() (int, bool) {
	c.resyncMu.Lock()
	defer c.resyncMu.Unlock()
	if !c.resyncPending {
		return 0, false
	}
	dropped := c.resyncDropped
	c.resyncPending = false
	c.resyncDropped = 0
	return dropped, true
}

// resyncFrame 构造重同步通知帧，告知客户端丢弃帧数并提示调用 reconnect。
func resyncFrame(dropped int) []byte {
	ev := protocol.EventMessage(resyncEventMethod, map[string]any{
		"reason":  "queue_overflow",
		"dropped": dropped,
		"action":  "reconnect",
	})
	b, _ := json.Marshal(ev)
	return b
}

// addClient 注册一个新连接，并默认订阅根频道以兼容只监听根事件的旧客户端。
func (h *Hub) addClient(c *Client) {
	h.mu.Lock()
	if h.clients == nil {
		h.clients = map[*Client]bool{}
	}
	if h.channels == nil {
		h.channels = map[string]map[*Client]struct{}{}
	}
	if c.subs == nil {
		c.subs = map[string]bool{}
	}
	h.clients[c] = true
	if !c.subs[protocol.ChannelRoot] {
		c.subs[protocol.ChannelRoot] = true
		subs := h.channels[protocol.ChannelRoot]
		if subs == nil {
			subs = map[*Client]struct{}{}
			h.channels[protocol.ChannelRoot] = subs
		}
		subs[c] = struct{}{}
	}
	h.mu.Unlock()
}

// removeClient 断开客户端并从其所有频道订阅者集合中移除。
func (h *Hub) removeClient(c *Client) {
	h.mu.Lock()
	delete(h.clients, c)
	for ch := range c.subs {
		if subs := h.channels[ch]; subs != nil {
			delete(subs, c)
			if len(subs) == 0 {
				delete(h.channels, ch)
			}
		}
	}
	c.subs = map[string]bool{}
	h.mu.Unlock()
}

// subscribeChannel 在 Hub 锁保护下登记客户端对频道的订阅关系。
func (h *Hub) subscribeChannel(c *Client, ch string) {
	h.mu.Lock()
	if h.channels == nil {
		h.channels = map[string]map[*Client]struct{}{}
	}
	if c.subs == nil {
		c.subs = map[string]bool{}
	}
	if !c.subs[ch] {
		c.subs[ch] = true
		subs := h.channels[ch]
		if subs == nil {
			subs = map[*Client]struct{}{}
			h.channels[ch] = subs
		}
		subs[c] = struct{}{}
	}
	h.mu.Unlock()
}

// unsubscribeChannel 移除客户端对频道的订阅关系，并在频道无人订阅时回收映射。
func (h *Hub) unsubscribeChannel(c *Client, ch string) {
	h.mu.Lock()
	if c.subs[ch] {
		delete(c.subs, ch)
		if subs := h.channels[ch]; subs != nil {
			delete(subs, c)
			if len(subs) == 0 {
				delete(h.channels, ch)
			}
		}
	}
	h.mu.Unlock()
}

// channelTargetsLocked 返回应接收指定频道事件的客户端快照。
// 会话频道与聊天频道指向同一个会话，因此互相补充投递，兼容只订阅其中一种的客户端。
func (h *Hub) channelTargetsLocked(ch string) []*Client {
	subs := h.channels[ch]
	id := channelSessionID(ch)
	var altSubs map[*Client]struct{}
	if id != "" {
		alt := protocol.ChannelSession + id
		if ch == alt {
			alt = protocol.ChannelChat + id
		}
		altSubs = h.channels[alt]
	}
	if len(subs) == 0 && len(altSubs) == 0 {
		return nil
	}
	targets := make([]*Client, 0, len(subs)+len(altSubs))
	for c := range subs {
		targets = append(targets, c)
	}
	if len(altSubs) == 0 {
		return targets
	}
	seen := make(map[*Client]struct{}, len(subs)+len(altSubs))
	for _, c := range targets {
		seen[c] = struct{}{}
	}
	for c := range altSubs {
		if _, ok := seen[c]; !ok {
			targets = append(targets, c)
		}
	}
	return targets
}

// BroadcastEvent 向订阅了对应频道的客户端广播一条事件，供桌面端扩展能力推送实时状态。
func (h *Hub) BroadcastEvent(ev protocol.Event) { h.broadcast(ev) }

// broadcast 广播一条事件：小帧先进入合并批次，其他事件作为屏障先冲刷同频道待合并帧。
func (h *Hub) broadcast(ev protocol.Event) {
	ch := eventChannel(ev)
	if isCoalescable(ev) {
		h.queueDelta(ch, ev)
		return
	}
	h.flushChannelDeltas(ch)
	h.emitEvent(ch, ev)
}

// emitEvent 在锁外完成序列化与扇出：持锁阶段仅更新事件日志并快照目标频道订阅者。
func (h *Hub) emitEvent(ch string, ev protocol.Event) {
	h.deliverEvent(ev, true)
}

// deltaKey 标识一组可合并的增量事件：同一频道、回合、片段与方法。
type deltaKey struct {
	channel string
	turnID  string
	partID  string
	method  string
}

// deltaBatch 累积一个时间窗内的增量文本，使用对象池缓冲区减少分配。
type deltaBatch struct {
	key   deltaKey
	base  map[string]any
	buf   *bytes.Buffer
	order uint64
}

// deltaBufPool 复用增量合并缓冲区。
var deltaBufPool = sync.Pool{
	New: func() any { return new(bytes.Buffer) },
}

// isCoalescable 判断事件是否属于可合并的小帧流式增量。
func isCoalescable(ev protocol.Event) bool {
	if ev.Method != "chat/delta" && ev.Method != "chat/reasoning" {
		return false
	}
	if ev.Params == nil {
		return false
	}
	if _, ok := ev.Params["content"].(string); !ok {
		return false
	}
	_, hasChat := ev.Params["chat"].(string)
	return hasChat
}

// queueDelta 将增量文本追加到对应批次；新批次会在合并窗口后自动冲刷。
func (h *Hub) queueDelta(ch string, ev protocol.Event) {
	content, _ := ev.Params["content"].(string)
	turnID, _ := ev.Params["turnId"].(string)
	partID, _ := ev.Params["partId"].(string)
	key := deltaKey{channel: ch, turnID: turnID, partID: partID, method: ev.Method}

	h.deltaMu.Lock()
	if h.deltas == nil {
		h.deltas = map[deltaKey]*deltaBatch{}
	}
	b := h.deltas[key]
	if b == nil {
		base := make(map[string]any, len(ev.Params))
		for k, v := range ev.Params {
			if k != "content" {
				base[k] = v
			}
		}
		b = &deltaBatch{key: key, base: base, buf: deltaBufPool.Get().(*bytes.Buffer)}
		b.buf.Reset()
		h.deltaOrder++
		b.order = h.deltaOrder
		h.deltas[key] = b
		time.AfterFunc(deltaCoalesceWindow, func() { h.flushDelta(key) })
	}
	b.buf.WriteString(content)
	h.deltaMu.Unlock()
}

// flushDelta 冲刷指定键的待合并增量。
func (h *Hub) flushDelta(key deltaKey) {
	h.deltaMu.Lock()
	b := h.deltas[key]
	if b == nil {
		h.deltaMu.Unlock()
		return
	}
	delete(h.deltas, key)
	h.deltaMu.Unlock()
	h.emitDelta(b)
}

// flushChannelDeltas 在广播非增量事件前冲刷同一频道上的全部待合并增量，保证事件顺序。
func (h *Hub) flushChannelDeltas(ch string) {
	h.deltaMu.Lock()
	var batches []*deltaBatch
	for k, b := range h.deltas {
		if k.channel == ch {
			batches = append(batches, b)
			delete(h.deltas, k)
		}
	}
	h.deltaMu.Unlock()
	if len(batches) == 0 {
		return
	}
	sort.Slice(batches, func(i, j int) bool { return batches[i].order < batches[j].order })
	for _, b := range batches {
		h.emitDelta(b)
	}
}

// flushAllDeltas 冲刷所有频道的待合并增量，供重连补发事件前调用。
func (h *Hub) flushAllDeltas() {
	h.deltaMu.Lock()
	if len(h.deltas) == 0 {
		h.deltaMu.Unlock()
		return
	}
	batches := make([]*deltaBatch, 0, len(h.deltas))
	for k, b := range h.deltas {
		batches = append(batches, b)
		delete(h.deltas, k)
	}
	h.deltaMu.Unlock()
	sort.Slice(batches, func(i, j int) bool { return batches[i].order < batches[j].order })
	for _, b := range batches {
		h.emitDelta(b)
	}
}

// emitDelta 将合并后的增量事件广播出去并归还缓冲区。
func (h *Hub) emitDelta(b *deltaBatch) {
	params := make(map[string]any, len(b.base)+1)
	for k, v := range b.base {
		params[k] = v
	}
	params["content"] = b.buf.String()
	b.buf.Reset()
	if b.buf.Cap() <= 64*1024 {
		deltaBufPool.Put(b.buf)
	}
	h.emitEvent(b.key.channel, protocol.EventMessage(b.key.method, params))
}

// encodeScratch 复用 JSON 编码器与中间缓冲区。
type encodeScratch struct {
	buf bytes.Buffer
	enc *json.Encoder
}

var encodeScratchPool = sync.Pool{
	New: func() any {
		s := &encodeScratch{}
		s.enc = json.NewEncoder(&s.buf)
		return s
	},
}

// encodeEvent 将事件序列化为字节；中间缓冲来自对象池，输出字节只分配一次并供订阅者共享。
func encodeEvent(ev protocol.Event) []byte {
	s := encodeScratchPool.Get().(*encodeScratch)
	s.buf.Reset()
	_ = s.enc.Encode(ev)
	raw := s.buf.Bytes()
	if n := len(raw); n > 0 && raw[n-1] == '\n' {
		raw = raw[:n-1]
	}
	out := make([]byte, len(raw))
	copy(out, raw)
	s.buf.Reset()
	if s.buf.Cap() <= 64*1024 {
		encodeScratchPool.Put(s)
	}
	return out
}
