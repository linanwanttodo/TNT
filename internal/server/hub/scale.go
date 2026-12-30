// 文件说明：水平扩展模式下的跨实例事件总线、用户在线状态键与会话路由键管理。
package hub

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/server/bus"
	"github.com/linanwanttodo/TNT/internal/server/protocol"
)

// busTimeout 限制单次总线键值操作的等待时间，避免 Redis 故障拖慢请求处理。
const busTimeout = 2 * time.Second

// newInstanceID 生成当前进程的唯一实例标识，用于总线事件去重与路由键取值。
func newInstanceID() string {
	host, _ := os.Hostname()
	if host == "" {
		host = "instance"
	}
	return fmt.Sprintf("%s-%d-%d", host, os.Getpid(), time.Now().UnixNano())
}

// InstanceID 返回当前实例标识。
func (h *Hub) InstanceID() string { return h.instanceID }

// AttachBus 将 Hub 接入共享总线：订阅跨实例事件并启动在线状态与会话路由键的续约心跳。
func (h *Hub) AttachBus(b bus.Bus) {
	if b == nil {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	h.mu.Lock()
	if h.busCancel != nil {
		h.busCancel()
	}
	h.bus = b
	h.busCancel = cancel
	h.mu.Unlock()
	if err := b.Subscribe(ctx, bus.EventsChannel, h.handleBusEvent); err != nil {
		Logf("hub: subscribe bus: %v", err)
	}
	go h.heartbeatLoop(ctx)
}

// Close 停止心跳、关闭共享总线连接并关闭存储；未启用总线时仅关闭存储。
func (h *Hub) Close() {
	h.mu.Lock()
	cancel := h.busCancel
	b := h.bus
	h.busCancel = nil
	h.bus = nil
	h.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if b != nil {
		_ = b.Close()
	}
	// 关闭 Hub 持有的 SQLite 存储连接，确保优雅退出时数据落盘释放。
	h.mu.Lock()
	db := h.db
	h.db = nil
	h.mu.Unlock()
	if db != nil {
		_ = db.Close()
	}
}

// handleBusEvent 解码对端实例发布的事件并投递给本地客户端。
// 来源为当前实例的消息会被忽略，避免发布订阅回环造成重复事件。
func (h *Hub) handleBusEvent(payload []byte) {
	var env bus.Envelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return
	}
	if env.Origin == "" || env.Origin == h.instanceID {
		return
	}
	var ev protocol.Event
	if err := json.Unmarshal(env.Event, &ev); err != nil {
		return
	}
	h.deliverEvent(ev, false)
}

// deliverEvent 将事件写入本地事件日志并按频道推送给本地订阅者。
// local 为真表示事件由本实例产生，此时触发事件钩子并发布到共享总线；
// 对端实例转发来的事件只做本地投递，避免回环广播。
func (h *Hub) deliverEvent(ev protocol.Event, local bool) {
	ch := eventChannel(ev)
	h.mu.Lock()
	h.serverSeq++
	h.eventLog = append(h.eventLog, loggedEvent{Seq: h.serverSeq, Channel: ch, Event: ev})
	if len(h.eventLog) > maxEventLog {
		h.eventLog = h.eventLog[len(h.eventLog)-maxEventLog:]
	}
	targets := h.channelTargetsLocked(ch)
	hook := h.eventHook
	h.mu.Unlock()

	// 事件只序列化一次，所有订阅者共享同一份只读字节，避免按客户端重复编码。
	payload := encodeEvent(ev)
	for _, c := range targets {
		c.enqueue(payload)
	}
	if !local {
		return
	}
	if hook != nil {
		hook(ev)
	}
	h.publishEvent(ev)
}

// publishEvent 将事件包装为信封发布到共享总线；未启用总线时直接返回。
func (h *Hub) publishEvent(ev protocol.Event) {
	h.mu.Lock()
	b := h.bus
	h.mu.Unlock()
	if b == nil {
		return
	}
	raw, err := json.Marshal(ev)
	if err != nil {
		return
	}
	payload, err := json.Marshal(bus.Envelope{Origin: h.instanceID, Event: raw})
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), busTimeout)
	defer cancel()
	if err := b.Publish(ctx, bus.EventsChannel, payload); err != nil {
		Logf("hub: publish event: %v", err)
	}
}

// trackPresence 根据本地连接刷新或删除当前实例上的用户在线状态键。
func (h *Hub) trackPresence(email string) {
	if email == "" {
		return
	}
	h.mu.Lock()
	b := h.bus
	online := false
	for c := range h.clients {
		if c.email == email {
			online = true
			break
		}
	}
	ttl := h.presenceTTL
	h.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), busTimeout)
	defer cancel()
	key := bus.PresenceKey(email, h.instanceID)
	if online {
		if err := b.Set(ctx, key, "1", ttl); err != nil {
			Logf("hub: presence set: %v", err)
		}
		return
	}
	if err := b.Delete(ctx, key); err != nil {
		Logf("hub: presence delete: %v", err)
	}
}

// OnlineUsers 返回当前在线用户邮箱列表。
// 启用总线时汇总全部实例的在线状态键，否则仅统计本地连接。
func (h *Hub) OnlineUsers() []string {
	h.mu.Lock()
	b := h.bus
	seen := map[string]bool{}
	for c := range h.clients {
		if c.email != "" {
			seen[c.email] = true
		}
	}
	h.mu.Unlock()
	if b != nil {
		ctx, cancel := context.WithTimeout(context.Background(), busTimeout)
		keys, err := b.Keys(ctx, bus.PresencePrefix+"*")
		cancel()
		if err == nil {
			for _, key := range keys {
				rest := strings.TrimPrefix(key, bus.PresencePrefix)
				// 去掉末尾的 ":<实例ID>" 还原邮箱。
				if i := strings.LastIndex(rest, ":"); i > 0 {
					if email := rest[:i]; email != "" {
						seen[email] = true
					}
				}
			}
		}
	}
	out := make([]string, 0, len(seen))
	for email := range seen {
		out = append(out, email)
	}
	sort.Strings(out)
	return out
}

// touchRoute 写入会话路由键，记录该会话当前由哪个实例承载。
func (h *Hub) touchRoute(sessionID string) {
	if sessionID == "" {
		return
	}
	h.mu.Lock()
	b := h.bus
	if b != nil {
		if h.ownedRoutes == nil {
			h.ownedRoutes = map[string]bool{}
		}
		h.ownedRoutes[sessionID] = true
	}
	ttl := h.routeTTL
	h.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), busTimeout)
	defer cancel()
	if err := b.Set(ctx, bus.RouteKey(sessionID), h.instanceID, ttl); err != nil {
		Logf("hub: route session: %v", err)
	}
}

// dropRoute 删除会话路由键，并停止心跳对该会话的续约。
func (h *Hub) dropRoute(sessionID string) {
	if sessionID == "" {
		return
	}
	h.mu.Lock()
	b := h.bus
	delete(h.ownedRoutes, sessionID)
	h.mu.Unlock()
	if b == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), busTimeout)
	defer cancel()
	if err := b.Delete(ctx, bus.RouteKey(sessionID)); err != nil {
		Logf("hub: drop route: %v", err)
	}
}

// SessionOwner 返回会话所在实例标识。
// 启用总线时优先读取 Redis 路由键，未找到时再判断本地是否存在该会话。
func (h *Hub) SessionOwner(sessionID string) string {
	h.mu.Lock()
	b := h.bus
	_, local := h.sessions[sessionID]
	h.mu.Unlock()
	if b != nil {
		ctx, cancel := context.WithTimeout(context.Background(), busTimeout)
		owner, err := b.Get(ctx, bus.RouteKey(sessionID))
		cancel()
		if err == nil && owner != "" {
			return owner
		}
	}
	if local {
		return h.instanceID
	}
	return ""
}

// heartbeatLoop 定期刷新本实例仍有效的在线状态键与会话路由键，防止 TTL 过期。
func (h *Hub) heartbeatLoop(ctx context.Context) {
	h.mu.Lock()
	every := h.heartbeatEvery
	h.mu.Unlock()
	if every <= 0 {
		every = 10 * time.Second
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.refreshScaleKeys(ctx)
		}
	}
}

// refreshScaleKeys 续约本实例的在线状态键与会话路由键。
func (h *Hub) refreshScaleKeys(ctx context.Context) {
	h.mu.Lock()
	b := h.bus
	if b == nil {
		h.mu.Unlock()
		return
	}
	emails := map[string]bool{}
	for c := range h.clients {
		if c.email != "" {
			emails[c.email] = true
		}
	}
	routes := make([]string, 0, len(h.ownedRoutes))
	for id := range h.ownedRoutes {
		routes = append(routes, id)
	}
	presenceTTL, routeTTL := h.presenceTTL, h.routeTTL
	h.mu.Unlock()
	opCtx, cancel := context.WithTimeout(ctx, busTimeout)
	defer cancel()
	for email := range emails {
		_ = b.Set(opCtx, bus.PresenceKey(email, h.instanceID), "1", presenceTTL)
	}
	for _, id := range routes {
		_ = b.Set(opCtx, bus.RouteKey(id), h.instanceID, routeTTL)
	}
}
