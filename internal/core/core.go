// Package core 提供 TNT 引擎的 Core facade：连接 IDE 与消息通道、分发协议消息。
// 来源：core/core.ts
//
// 移植状态（部分）：core.ts 的构造函数与消息处理器依赖 50 余个分属其它批次的模块
// （config、indexing、nextEdit、tools、scheduled、mcp、history、sessions 等）。
// 本文件先移植不依赖这些模块的结构：消息通道抽象、消息级取消控制器、abort 与 ping
// 处理器、IPC invoke/send 转发；其余 handler 待对应批次落盘后在 RegisterMessageHandlers 补齐。
// shortcut: ConfigHandler/CodebaseIndexer 等字段暂用 any 占位，等待 batch 03/12 的类型。
package core

import (
	"context"
	"errors"
	"sync"
)

// Message 是协议消息信封；MessageID 在 TS 里每次 send 生成。
type Message struct {
	MessageType string
	MessageID   string
	Data        any
}

// Handler 处理一条协议消息。
type Handler func(ctx context.Context, msg Message) (any, error)

// Messenger 是 Core 与宿主之间的双向消息通道。
type Messenger interface {
	Invoke(ctx context.Context, messageType string, data any) (any, error)
	Send(ctx context.Context, messageType string, data any, messageID string) (string, error)
	Request(ctx context.Context, messageType string, data any) (any, error)
	On(messageType string, handler Handler)
	OnError(handler func(msg Message, err error))
}

// Core 是引擎门面，宿主通过 Messenger 访问它。
type Core struct {
	messenger Messenger
	ide       IDE

	// 以下依赖在对应批次落盘后替换为具体类型：
	configHandler      any // batch 03: ConfigHandler
	codeBaseIndexer    any // batch 12: CodebaseIndexer
	completionProvider any // batch 13
	nextEditProvider   any // batch 13
	docsService        any // batch 12
	globalContext      any // batch 02
	llmLogger          any // batch 06

	abortMu                 sync.Mutex
	messageAbortControllers map[string]context.CancelFunc
}

// NewCore 创建 Core 并注册不依赖其它模块的消息处理器。
// TS 构造函数还会同步初始化 ConfigHandler、CodebaseIndexer 等依赖，这些等待对应批次。
func NewCore(messenger Messenger, ide IDE) (*Core, error) {
	if messenger == nil {
		return nil, errors.New("messenger is required")
	}
	c := &Core{
		messenger:               messenger,
		ide:                     ide,
		messageAbortControllers: map[string]context.CancelFunc{},
	}
	c.registerMessageHandlers()
	return c, nil
}

// AddMessageAbortController 为消息建立可取消的 context，abort 时自动清理。
func (c *Core) AddMessageAbortController(id string) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(context.Background())
	c.abortMu.Lock()
	c.messageAbortControllers[id] = cancel
	c.abortMu.Unlock()
	return ctx, func() {
		c.AbortByID(id)
	}
}

// AbortByID 取消指定消息对应的进行中操作。
func (c *Core) AbortByID(messageID string) {
	c.abortMu.Lock()
	cancel := c.messageAbortControllers[messageID]
	delete(c.messageAbortControllers, messageID)
	c.abortMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// Invoke 通过消息通道请求宿主处理一条消息。
func (c *Core) Invoke(ctx context.Context, messageType string, data any) (any, error) {
	return c.messenger.Invoke(ctx, messageType, data)
}

// Send 通过消息通道向宿主发送事件。
func (c *Core) Send(ctx context.Context, messageType string, data any, messageID string) (string, error) {
	return c.messenger.Send(ctx, messageType, data, messageID)
}

// Messenger 返回 Core 使用的消息通道（测试与其它子系统读取）。
func (c *Core) Messenger() Messenger {
	return c.messenger
}

// IDE 返回 Core 绑定的宿主 IDE。
func (c *Core) IDE() IDE {
	return c.ide
}

func (c *Core) registerMessageHandlers() {
	c.messenger.On("abort", func(ctx context.Context, msg Message) (any, error) {
		id := msg.MessageID
		if data, ok := msg.Data.(string); ok && data != "" {
			id = data
		}
		c.AbortByID(id)
		return nil, nil
	})
	c.messenger.On("ping", func(ctx context.Context, msg Message) (any, error) {
		if msg.Data != "ping" {
			return nil, errors.New("ping message incorrect")
		}
		return "pong", nil
	})
}
