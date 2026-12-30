// 文件用途：连接用户自己启动（带远程调试端口）的浏览器，通过 DevTools 协议发送命令。
// CLI 不启动隐藏浏览器：用户看得见、能接管才是这个工具的意义。
//
// 来源：core/tools/browserClient.ts
package tools

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

const (
	browserDefaultEndpoint    = "http://127.0.0.1:9222"
	browserDiscoveryTimeoutMs = 5_000
	browserCommandTimeoutMs   = 10_000
)

// BrowserClient 是浏览器调试命令发送端口。
type BrowserClient interface {
	Send(method string, params map[string]any) (any, error)
}

type browserTarget struct {
	Type                 string `json:"type"`
	URL                  string `json:"url"`
	WebSocketDebuggerURL string `json:"webSocketDebuggerUrl"`
}

func browserEndpoint() string {
	endpoint := os.Getenv("TNT_BROWSER_ENDPOINT")
	if endpoint == "" {
		endpoint = browserDefaultEndpoint
	}
	return strings.TrimRight(endpoint, "/")
}

func browserPageSocketURL(endpoint string) (string, error) {
	// endpoint 由操作者通过 TNT_BROWSER_ENDPOINT 配置，guard 允许其有意的 loopback 默认值。
	if _, err := util.AssertConfiguredHTTPURL(endpoint + "/json/list"); err != nil {
		return "", err
	}
	client := &http.Client{Timeout: browserDiscoveryTimeoutMs * time.Millisecond}
	response, err := client.Get(endpoint + "/json/list")
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", util.NewTntError(
			util.TntErrorReasonUnspecified,
			fmt.Sprintf("Could not reach the browser at %s: %d %s. Start it with --remote-debugging-port=9222 or set TNT_BROWSER_ENDPOINT.",
				endpoint, response.StatusCode, http.StatusText(response.StatusCode)),
		)
	}
	body, err := io.ReadAll(response.Body)
	if err != nil {
		return "", err
	}
	var targets []browserTarget
	if err := json.Unmarshal(body, &targets); err != nil {
		return "", err
	}
	var chosen *browserTarget
	for i := range targets {
		if targets[i].Type == "page" && targets[i].WebSocketDebuggerURL != "" {
			chosen = &targets[i]
			break
		}
	}
	if chosen == nil {
		for i := range targets {
			if targets[i].WebSocketDebuggerURL != "" {
				chosen = &targets[i]
				break
			}
		}
	}
	if chosen == nil {
		return "", util.NewTntError(
			util.TntErrorReasonUnspecified,
			fmt.Sprintf("The browser at %s exposes no page target.", endpoint),
		)
	}
	return chosen.WebSocketDebuggerURL, nil
}

// BrowserConnection 是已连接的浏览器调试会话。
type BrowserConnection struct {
	socket  *websocket.Conn
	writeMu sync.Mutex

	mu      sync.Mutex
	nextID  int
	pending map[int]chan browserResponse
	closed  bool
}

type browserResponse struct {
	result any
	err    error
}

// ConnectBrowser 连接浏览器调试端口；endpoint 为空时使用环境变量或默认值。
func ConnectBrowser(endpoint string) (*BrowserConnection, error) {
	if endpoint == "" {
		endpoint = browserEndpoint()
	}
	socketURL, err := browserPageSocketURL(endpoint)
	if err != nil {
		return nil, err
	}
	dialer := websocket.Dialer{HandshakeTimeout: browserDiscoveryTimeoutMs * time.Millisecond}
	socket, _, dialErr := dialer.Dial(socketURL, nil)
	if dialErr != nil {
		if strings.Contains(strings.ToLower(dialErr.Error()), "timeout") {
			return nil, fmt.Errorf("Timed out opening the browser socket.")
		}
		return nil, fmt.Errorf("The browser refused the debugging socket.")
	}
	conn := &BrowserConnection{
		socket:  socket,
		nextID:  1,
		pending: make(map[int]chan browserResponse),
	}
	go conn.readLoop()
	return conn, nil
}

func (c *BrowserConnection) readLoop() {
	for {
		_, data, err := c.socket.ReadMessage()
		if err != nil {
			c.failPending("The browser debugging socket failed.")
			return
		}
		var message struct {
			ID     *int            `json:"id"`
			Result json.RawMessage `json:"result"`
			Error  *struct {
				Message string `json:"message"`
			} `json:"error"`
		}
		if json.Unmarshal(data, &message) != nil || message.ID == nil {
			continue
		}
		c.mu.Lock()
		waiter, ok := c.pending[*message.ID]
		if ok {
			delete(c.pending, *message.ID)
		}
		c.mu.Unlock()
		if !ok {
			continue
		}
		if message.Error != nil {
			text := message.Error.Message
			if text == "" {
				text = "Browser command failed"
			}
			waiter <- browserResponse{err: fmt.Errorf("%s", text)}
			continue
		}
		var result any
		if len(message.Result) > 0 {
			_ = json.Unmarshal(message.Result, &result)
		}
		waiter <- browserResponse{result: result}
	}
}

func (c *BrowserConnection) failPending(reason string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	for id, waiter := range c.pending {
		delete(c.pending, id)
		waiter <- browserResponse{err: fmt.Errorf("%s", reason)}
	}
}

// Send 发送一条 DevTools 协议命令并等待结果。
func (c *BrowserConnection) Send(method string, params map[string]any) (any, error) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil, fmt.Errorf("The browser debugging socket failed.")
	}
	id := c.nextID
	c.nextID++
	waiter := make(chan browserResponse, 1)
	c.pending[id] = waiter
	c.mu.Unlock()

	payload := map[string]any{"id": id, "method": method, "params": map[string]any{}}
	if params != nil {
		payload["params"] = params
	}
	encoded, err := json.Marshal(payload)
	if err != nil {
		c.removePending(id)
		return nil, err
	}
	c.writeMu.Lock()
	writeErr := c.socket.WriteMessage(websocket.TextMessage, encoded)
	c.writeMu.Unlock()
	if writeErr != nil {
		c.removePending(id)
		return nil, writeErr
	}

	timer := time.NewTimer(browserCommandTimeoutMs * time.Millisecond)
	defer timer.Stop()
	select {
	case response := <-waiter:
		return response.result, response.err
	case <-timer.C:
		c.removePending(id)
		return nil, fmt.Errorf("Browser command timed out: %s", method)
	}
}

func (c *BrowserConnection) removePending(id int) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

// Close 关闭连接并让所有等待中的命令失败。
func (c *BrowserConnection) Close() {
	c.failPending("The browser connection was closed.")
	_ = c.socket.Close()
}
