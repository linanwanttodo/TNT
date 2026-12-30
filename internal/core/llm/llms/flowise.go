// 文件用途：Flowise provider（POST 触发聊天 + Socket.IO 推送 token）。
// 来源：core/llm/llms/Flowise.ts
//
// 说明：TS 版用 socket.io-client；Go 版用已依赖的 gorilla/websocket 实现最小 Engine.IO v4 +
// Socket.IO 默认命名空间客户端（只处理 connect / event / disconnect / error 与 ping）。
package llms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/llm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FlowiseKeyValueProperty 是额外配置/请求头的键值对。
type FlowiseKeyValueProperty struct {
	Key   string
	Value any
}

// FlowiseProviderLLMOptions 是 flowise 专属选项扩展。
type FlowiseProviderLLMOptions struct {
	llm.LLMOptions
	Timeout                        int
	AdditionalHeaders              []FlowiseKeyValueProperty
	AdditionalFlowiseConfiguration []FlowiseKeyValueProperty
}

// Flowise 是 Flowise provider。
type Flowise struct {
	llm.BaseLLM
	timeout                        time.Duration
	additionalHeaders              []FlowiseKeyValueProperty
	additionalFlowiseConfiguration []FlowiseKeyValueProperty
}

// NewFlowise 构造 Flowise provider。
func NewFlowise(options FlowiseProviderLLMOptions) *Flowise {
	f := &Flowise{
		BaseLLM:                        llm.NewBaseLLM("flowise", options.LLMOptions),
		timeout:                        5000 * time.Millisecond,
		additionalHeaders:              options.AdditionalHeaders,
		additionalFlowiseConfiguration: options.AdditionalFlowiseConfiguration,
	}
	if options.Timeout > 0 {
		f.timeout = time.Duration(options.Timeout) * time.Millisecond
	}
	f.StreamCompleteHook = f.streamComplete
	f.StreamChatHook = f.streamChat
	return f
}

func (f *Flowise) getChatURL() string {
	return f.APIBase
}

func (f *Flowise) getSocketURL() string {
	parsed, err := url.Parse(f.getChatURL())
	if err != nil {
		return f.getChatURL()
	}
	return parsed.Scheme + "://" + parsed.Host
}

func (f *Flowise) getHeaders() map[string]string {
	headers := map[string]string{"Content-Type": "application/json"}
	if f.APIKey != "" {
		headers["Authorization"] = "Bearer " + f.APIKey
	}
	for _, header := range f.additionalHeaders {
		headers[header.Key] = fmt.Sprint(header.Value)
	}
	return headers
}

func (f *Flowise) convertArgs(options core.CompletionOptions) map[string]any {
	finalOptions := map[string]any{}
	setPointer(finalOptions, "temperature", options.Temperature)
	setPointer(finalOptions, "maxTokens", options.MaxTokens)
	setPointer(finalOptions, "topP", options.TopP)
	setPointer(finalOptions, "topK", options.TopK)
	setPointer(finalOptions, "presencePenalty", options.PresencePenalty)
	setPointer(finalOptions, "frequencyPenalty", options.FrequencyPenalty)
	for _, cfg := range f.additionalFlowiseConfiguration {
		finalOptions[cfg.Key] = cfg.Value
	}
	return finalOptions
}

func (f *Flowise) getRequestBody(messages []core.ChatMessage, options core.CompletionOptions) map[string]any {
	history := make([]map[string]any, 0, len(messages))
	lastIndex := len(messages) - 1
	for i, m := range messages {
		if i == lastIndex {
			continue
		}
		msgType := "apiMessage"
		if m.Role == "user" {
			msgType = "userMessage"
		}
		history = append(history, map[string]any{"type": msgType, "message": m.Content})
	}
	var question any
	if len(messages) > 0 {
		question = messages[len(messages)-1].Content
	}
	return map[string]any{
		"question":       question,
		"history":        history,
		"overrideConfig": f.convertArgs(options),
	}
}

func (f *Flowise) streamComplete(ctx context.Context, prompt string, options core.CompletionOptions, emit func(string) error) (core.PromptLog, error) {
	message := core.ChatMessage{Role: "user", Content: prompt}
	_, err := f.streamChat(ctx, []core.ChatMessage{message}, options, func(chunk core.ChatMessage) error {
		return emit(util.RenderChatMessage(chunk))
	})
	return core.PromptLog{}, err
}

func (f *Flowise) streamChat(ctx context.Context, messages []core.ChatMessage, options core.CompletionOptions, emit func(core.ChatMessage) error) (core.PromptLog, error) {
	requestBody := f.getRequestBody(messages, options)
	socket, err := f.connectSocket(ctx)
	if err != nil {
		return core.PromptLog{}, err
	}
	defer socket.close()

	requestBody["socketIOClientId"] = socket.id
	resp, err := f.Fetch(ctx, "POST", f.getChatURL(), encodeJSON(requestBody), f.getHeaders())
	if err != nil {
		return core.PromptLog{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 499 {
		return core.PromptLog{}, nil
	}

	// 逐个 token 产出，直到 socket 结束/断开（结束前先把已收的 token 吐完）。
	for {
		message, ok := socket.nextMessage(ctx)
		if !ok {
			break
		}
		if err := emit(core.ChatMessage{Role: "assistant", Content: message}); err != nil {
			return core.PromptLog{}, err
		}
	}
	if socket.socketError() != nil {
		text, err := responseText(resp)
		if err != nil {
			return core.PromptLog{}, emit(core.ChatMessage{Role: "assistant", Content: errorMessageOf(err)})
		}
		return core.PromptLog{}, emit(core.ChatMessage{Role: "assistant", Content: text})
	}
	return core.PromptLog{}, nil
}

// flowiseSocket 是 Flowise 聊天用的极简 Socket.IO 客户端。
type flowiseSocket struct {
	conn        *websocket.Conn
	id          string
	messages    chan string
	closed      chan struct{}
	errMu       sync.Mutex
	err         error
	errFlag     atomic.Bool
	closeOnce   sync.Once
	disconnect  chan struct{}
	timeoutSpec time.Duration
}

func (s *flowiseSocket) socketError() error {
	s.errMu.Lock()
	defer s.errMu.Unlock()
	return s.err
}

func (s *flowiseSocket) setError(err error) {
	s.errMu.Lock()
	if s.err == nil {
		s.err = err
		s.errMu.Unlock()
		s.errFlag.Store(true)
		return
	}
	s.errMu.Unlock()
}

func (s *flowiseSocket) close() {
	s.closeOnce.Do(func() {
		close(s.closed)
		if s.conn != nil {
			_ = s.conn.Close()
		}
	})
}

// nextMessage 取下一个 token；通道关闭后返回 false。
func (s *flowiseSocket) nextMessage(ctx context.Context) (string, bool) {
	select {
	case msg, ok := <-s.messages:
		return msg, ok
	case <-ctx.Done():
		return "", false
	case <-s.closed:
		// 关闭前再非阻塞取一次剩余 token。
		select {
		case msg, ok := <-s.messages:
			return msg, ok
		default:
			return "", false
		}
	}
}

// connectSocket 建立 Engine.IO v4 WebSocket 连接并完成 Socket.IO 默认命名空间握手。
func (f *Flowise) connectSocket(ctx context.Context) (*flowiseSocket, error) {
	socketURL := f.getSocketURL()
	wsURL := strings.Replace(socketURL, "http://", "ws://", 1)
	wsURL = strings.Replace(wsURL, "https://", "wss://", 1)
	wsURL = strings.TrimSuffix(wsURL, "/") + "/socket.io/?EIO=4&transport=websocket"

	dialer := websocket.Dialer{HandshakeTimeout: f.timeout}
	conn, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return nil, fmt.Errorf("Error trying to connect to socket: %s", socketURL)
	}

	s := &flowiseSocket{
		conn:     conn,
		messages: make(chan string, 256),
		closed:   make(chan struct{}),
	}

	connected := make(chan struct{}, 1)
	connectErr := make(chan error, 1)

	go func() {
		defer s.close()
		for {
			_, payload, err := conn.ReadMessage()
			if err != nil {
				s.setError(err)
				close(s.messages)
				select {
				case connectErr <- errors.New("Error trying to connect to socket: " + socketURL):
				default:
				}
				return
			}
			text := string(payload)
			if strings.HasPrefix(text, "0") {
				// engine.io open 包：记录 sid 并发送 socket.io connect。
				var openPayload map[string]any
				if json.Unmarshal([]byte(text[1:]), &openPayload) == nil {
					s.id = str(openPayload["sid"])
				}
				_ = conn.WriteMessage(websocket.TextMessage, []byte("40"))
				select {
				case connected <- struct{}{}:
				default:
				}
				continue
			}
			if text == "2" {
				// engine.io ping → pong。
				_ = conn.WriteMessage(websocket.TextMessage, []byte("3"))
				continue
			}
			if strings.HasPrefix(text, "42") {
				var event []any
				if err := json.Unmarshal([]byte(text[2:]), &event); err != nil || len(event) == 0 {
					continue
				}
				switch str(event[0]) {
				case "token":
					if len(event) > 1 {
						select {
						case s.messages <- fmt.Sprint(event[1]):
						default:
						}
					}
				case "end":
					close(s.messages)
					return
				case "error":
					s.setError(errors.New("socket error"))
					close(s.messages)
					return
				}
				continue
			}
			if strings.HasPrefix(text, "41") {
				// socket.io disconnect。
				s.setError(errors.New("socket disconnected"))
				close(s.messages)
				return
			}
			if strings.HasPrefix(text, "44") {
				s.setError(errors.New("socket namespace error"))
				close(s.messages)
				return
			}
		}
	}()

	select {
	case <-connected:
		return s, nil
	case err := <-connectErr:
		return nil, err
	case <-time.After(f.timeout):
		s.close()
		return nil, fmt.Errorf("Timeout trying to connect to socket: %s", socketURL)
	case <-ctx.Done():
		s.close()
		return nil, ctx.Err()
	}
}

func errorMessageOf(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
