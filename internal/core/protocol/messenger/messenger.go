// 进程内协议消息通道：按消息类型注册处理器、发送与请求响应。
// 来源：core/protocol/messenger/index.ts
package messenger

import (
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/linanwanttodo/TNT/internal/core/protocol"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// Message 是协议消息信封。
type Message struct {
	MessageType string `json:"messageType"`
	MessageID   string `json:"messageId"`
	Data        any    `json:"data"`
}

// Handler 处理一条入站消息并返回响应。
type Handler func(message Message) (any, error)

// IMessenger 是双向消息通道接口。
type IMessenger interface {
	OnError(handler func(message Message, err error))
	Send(messageType string, data any, messageID string) string
	On(messageType string, handler Handler)
	Request(messageType string, data any) (any, error)
	Invoke(messageType string, data any, messageID string) (any, error)
}

// InProcessMessenger 是同进程内 Core 与另一侧之间的消息通道。
type InProcessMessenger struct {
	mu sync.Mutex

	// myTypeListeners 是本侧（当前总是 Core）注册的处理器。
	myTypeListeners map[string]Handler
	// externalTypeListeners 是协议另一侧定义的处理器。
	externalTypeListeners map[string]Handler
	onErrorHandlers       []func(message Message, err error)
}

// NewInProcessMessenger 创建进程内消息通道。
func NewInProcessMessenger() *InProcessMessenger {
	return &InProcessMessenger{
		myTypeListeners:       map[string]Handler{},
		externalTypeListeners: map[string]Handler{},
	}
}

// OnError 注册错误处理回调。
func (m *InProcessMessenger) OnError(handler func(message Message, err error)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onErrorHandlers = append(m.onErrorHandlers, handler)
}

// Invoke 同步调用本侧处理器；没有处理器时返回 nil, nil。
func (m *InProcessMessenger) Invoke(messageType string, data any, messageID string) (any, error) {
	m.mu.Lock()
	listener := m.myTypeListeners[messageType]
	m.mu.Unlock()
	if listener == nil {
		return nil, nil
	}
	if messageID == "" {
		messageID = uuid.NewString()
	}
	msg := Message{MessageType: messageType, MessageID: messageID, Data: data}
	result, err := listener(msg)
	if err != nil {
		util.GetLogger().Error(err, map[string]any{"messageType": messageType, "messageId": msg.MessageID})
		return nil, err
	}
	return result, nil
}

// Send 把消息发给另一侧的处理器并返回消息 id。
func (m *InProcessMessenger) Send(messageType string, data any, messageID string) string {
	if messageID == "" {
		messageID = uuid.NewString()
	}
	msg := Message{MessageType: messageType, MessageID: messageID, Data: data}
	m.mu.Lock()
	listener := m.externalTypeListeners[messageType]
	m.mu.Unlock()
	if listener != nil {
		_, _ = listener(msg)
	}
	return messageID
}

// On 注册本侧处理器。
func (m *InProcessMessenger) On(messageType string, handler Handler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.myTypeListeners[messageType] = handler
}

// Request 向另一侧发请求并等待响应；没有处理器时报错。
func (m *InProcessMessenger) Request(messageType string, data any) (any, error) {
	messageID := uuid.NewString()
	m.mu.Lock()
	listener := m.externalTypeListeners[messageType]
	m.mu.Unlock()
	if listener == nil {
		return nil, fmt.Errorf("No handler for message type %q", messageType)
	}
	response, err := listener(Message{MessageType: messageType, MessageID: messageID, Data: data})
	if err != nil {
		util.GetLogger().Error(err, map[string]any{"messageType": messageType, "messageId": messageID})
		return nil, err
	}
	return response, nil
}

// ExternalOn 注册协议另一侧的处理器。
func (m *InProcessMessenger) ExternalOn(messageType string, handler Handler) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.externalTypeListeners[messageType] = handler
}

// ExternalRequest 由另一侧发起请求给本侧处理器。
func (m *InProcessMessenger) ExternalRequest(messageType string, data any, messageID string) (any, error) {
	if messageID == "" {
		messageID = uuid.NewString()
	}
	m.mu.Lock()
	listener := m.myTypeListeners[messageType]
	m.mu.Unlock()
	if listener == nil {
		return nil, fmt.Errorf("No handler for message type %q", messageType)
	}
	response, err := listener(Message{MessageType: messageType, MessageID: messageID, Data: data})
	if err != nil {
		util.GetLogger().Error(err, map[string]any{"messageType": messageType, "messageId": messageID})
		return nil, err
	}
	return response, nil
}

// 确保类型别名可用。
var _ = protocol.Protocol{}
