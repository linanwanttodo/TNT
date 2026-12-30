// 文件说明：水平扩展模式的跨实例总线抽象，统一发布订阅事件与在线状态、会话路由键的存取接口。
package bus

import (
	"context"
	"encoding/json"
	"time"
)

// 跨实例共享时使用的频道与键前缀。
const (
	// EventsChannel 是所有实例共同订阅的广播事件频道。
	EventsChannel = "barezen:events"
	// PresencePrefix 是用户在线状态键前缀，完整格式为 barezen:presence:<邮箱>:<实例ID>。
	PresencePrefix = "barezen:presence:"
	// RoutePrefix 是会话路由键前缀，完整格式为 barezen:route:session:<会话ID>。
	RoutePrefix = "barezen:route:session:"
)

// Envelope 是发布到事件频道的消息信封，携带来源实例与原始事件。
type Envelope struct {
	Origin string          `json:"origin"`
	Event  json.RawMessage `json:"event"`
}

// PresenceKey 构造指定实例上某用户的在线状态键。
func PresenceKey(email, instanceID string) string {
	return PresencePrefix + email + ":" + instanceID
}

// RouteKey 构造指定会话的路由键。
func RouteKey(sessionID string) string {
	return RoutePrefix + sessionID
}

// Bus 是水平扩展所需的发布订阅与键值存储接口。
// 未启用 Redis 时 Hub 不持有 Bus，保持单进程内存行为。
type Bus interface {
	// Publish 向指定频道发布一条消息。
	Publish(ctx context.Context, channel string, payload []byte) error
	// Subscribe 订阅频道，每条消息都会调用 handler；ctx 取消后停止投递。
	Subscribe(ctx context.Context, channel string, handler func(payload []byte)) error
	// Set 写入带过期时间的键值。
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	// Get 读取键值，键不存在时返回空字符串。
	Get(ctx context.Context, key string) (string, error)
	// Delete 删除若干键。
	Delete(ctx context.Context, keys ...string) error
	// Keys 按通配模式列出当前存在的键。
	Keys(ctx context.Context, pattern string) ([]string, error)
	// Close 释放底层连接资源。
	Close() error
}
