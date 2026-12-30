// 文件说明：内存实现的 Bus 桩，用于单元测试模拟多实例共享的总线与键值存储。
package bus

import (
	"context"
	"path"
	"sync"
	"time"
)

// memoryEntry 表示内存键值及其过期时间。
type memoryEntry struct {
	value   string
	expires time.Time
}

// Memory 是进程内的 Bus 实现，发布消息时同步调用所有订阅者。
type Memory struct {
	mu       sync.Mutex
	entries  map[string]memoryEntry
	handlers map[string]map[int]func([]byte)
	nextID   int
}

// NewMemory 创建空的内存总线。
func NewMemory() *Memory {
	return &Memory{
		entries:  map[string]memoryEntry{},
		handlers: map[string]map[int]func([]byte){},
	}
}

// Publish 同步分发给当前频道的所有订阅者。
func (m *Memory) Publish(ctx context.Context, channel string, payload []byte) error {
	m.mu.Lock()
	subs := m.handlers[channel]
	list := make([]func([]byte), 0, len(subs))
	for _, fn := range subs {
		list = append(list, fn)
	}
	m.mu.Unlock()
	// 复制负载，避免调用方复用一个可变切片。
	cp := append([]byte(nil), payload...)
	for _, fn := range list {
		if ctx.Err() != nil {
			break
		}
		fn(cp)
	}
	return nil
}

// Subscribe 注册频道回调，ctx 取消时自动注销。
func (m *Memory) Subscribe(ctx context.Context, channel string, handler func(payload []byte)) error {
	m.mu.Lock()
	m.nextID++
	id := m.nextID
	if m.handlers[channel] == nil {
		m.handlers[channel] = map[int]func([]byte){}
	}
	m.handlers[channel][id] = handler
	m.mu.Unlock()
	go func() {
		<-ctx.Done()
		m.mu.Lock()
		delete(m.handlers[channel], id)
		m.mu.Unlock()
	}()
	return nil
}

// Set 写入键值并记录过期时间，ttl 为 0 表示永不过期。
func (m *Memory) Set(_ context.Context, key, value string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry := memoryEntry{value: value}
	if ttl > 0 {
		entry.expires = time.Now().Add(ttl)
	}
	m.entries[key] = entry
	return nil
}

// Get 读取未过期的键值，不存在或已过期时返回空字符串。
func (m *Memory) Get(_ context.Context, key string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	entry, ok := m.entries[key]
	if !ok {
		return "", nil
	}
	if !entry.expires.IsZero() && time.Now().After(entry.expires) {
		delete(m.entries, key)
		return "", nil
	}
	return entry.value, nil
}

// Delete 删除指定键。
func (m *Memory) Delete(_ context.Context, keys ...string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, key := range keys {
		delete(m.entries, key)
	}
	return nil
}

// Keys 按通配模式返回未过期的键列表。
func (m *Memory) Keys(_ context.Context, pattern string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	out := make([]string, 0)
	for key, entry := range m.entries {
		if !entry.expires.IsZero() && now.After(entry.expires) {
			delete(m.entries, key)
			continue
		}
		if ok, _ := path.Match(pattern, key); ok {
			out = append(out, key)
		}
	}
	return out, nil
}

// Close 清空内存状态，满足 Bus 接口。
func (m *Memory) Close() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.entries = map[string]memoryEntry{}
	m.handlers = map[string]map[int]func([]byte){}
	return nil
}
