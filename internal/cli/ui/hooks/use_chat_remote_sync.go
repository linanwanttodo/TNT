// 远程 TUI 与 `tnt serve` 对齐：读取初始快照、跟随 SSE 流、流断开时按
// 退避重连并在重连后重读 /state；慢轮询作为漏事件的兜底。
//
// 来源：extensions/cli/src/ui/hooks/useChat.remote.sync.ts
package hooks

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"strings"
	"sync"
	"time"
)

// SetupRemoteSyncOptions 是远程同步的参数。
type SetupRemoteSyncOptions struct {
	RemoteURL                  string
	Token                      string
	SetIsWaitingForResponse    func(bool)
	SetResponseStartTime       func(updater func(prev *int64) *int64)
	SetActivePermissionRequest func(updater func(current *ActivePermissionRequest) *ActivePermissionRequest)
	OnConnectionChange         func(connected bool)
	// RetryInitialMs / RetryMaxMs 是重连退避上下界。
	RetryInitialMs int
	RetryMaxMs     int
	// FallbackPollMs 是 SSE 健康时的慢速安全轮询。
	FallbackPollMs int
	// RefreshDebounceMs 合并事件触发的快照刷新。
	RefreshDebounceMs int
}

// deltaEvents 是内容增量：它们本身不改变 /state 快照。
var deltaEvents = map[string]bool{
	"content.delta":   true,
	"reasoning.delta": true,
}

// ParseSseBlock 解析一个 SSE 块：读取事件名与 JSON 载荷，忽略保活注释。
func ParseSseBlock(block string, onEvent func(eventType string, data any)) {
	eventType := ""
	dataLines := []string{}
	// TS 用 /\r?\n/ 切行。
	separator := regexp.MustCompile(`\r?\n`)
	for _, line := range separator.Split(block, -1) {
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if strings.HasPrefix(line, "event:") {
			eventType = strings.TrimSpace(line[len("event:"):])
		} else if strings.HasPrefix(line, "data:") {
			dataLines = append(dataLines, strings.TrimLeft(line[len("data:"):], " \t\r"))
		}
	}
	if len(dataLines) == 0 {
		return
	}
	raw := strings.Join(dataLines, "\n")
	var data any = raw
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		// 保留原始载荷，给只关心"有事件到达"的监听者。
		data = raw
	}
	eventName := eventType
	if eventName == "" {
		if object, ok := data.(map[string]any); ok {
			if value, exists := object["type"]; exists && value != nil {
				if text, ok := value.(string); ok {
					eventName = text
				} else {
					eventName = strings.TrimSpace(toStringValue(value))
				}
			}
		}
	}
	onEvent(eventName, data)
}

func toStringValue(value any) string {
	if text, ok := value.(string); ok {
		return text
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	return string(encoded)
}

var sseBlockSeparator = regexp.MustCompile(`\r?\n\r?\n`)

// consumeSseBody 持续读响应体并按空行切块解析。
func consumeSseBody(body io.Reader, onEvent func(eventType string, data any)) {
	reader := bufio.NewReader(body)
	buffer := ""
	for {
		chunk := make([]byte, 4096)
		n, err := reader.Read(chunk)
		if n > 0 {
			buffer += string(chunk[:n])
			for {
				location := sseBlockSeparator.FindStringIndex(buffer)
				if location == nil {
					break
				}
				block := buffer[:location[0]]
				buffer = buffer[location[1]:]
				ParseSseBlock(block, onEvent)
			}
		}
		if err != nil {
			break
		}
	}
	// 末尾可能还有没有空行结束的最后一块。
	if strings.TrimSpace(buffer) != "" {
		ParseSseBlock(buffer, onEvent)
	}
}

// SetupRemoteSync 启动远程同步，返回停止函数。
func SetupRemoteSync(options SetupRemoteSyncOptions) func() {
	retryInitialMs := options.RetryInitialMs
	if retryInitialMs == 0 {
		retryInitialMs = 1000
	}
	retryMaxMs := options.RetryMaxMs
	if retryMaxMs == 0 {
		retryMaxMs = 15000
	}
	fallbackPollMs := options.FallbackPollMs
	if fallbackPollMs == 0 {
		fallbackPollMs = 5000
	}
	refreshDebounceMs := options.RefreshDebounceMs
	if refreshDebounceMs == 0 {
		refreshDebounceMs = 50
	}

	var mu sync.Mutex
	disposed := false
	retryDelay := retryInitialMs
	refreshing := false
	refreshQueued := false
	var streamCancel context.CancelFunc
	var reconnectTimer *time.Timer
	var refreshTimer *time.Timer
	permissionRef := &PermissionRef{}
	handlers := RemoteStateHandlers{
		SetIsWaitingForResponse:    options.SetIsWaitingForResponse,
		SetResponseStartTime:       options.SetResponseStartTime,
		SetActivePermissionRequest: options.SetActivePermissionRequest,
		PermissionRef:              permissionRef,
	}

	isDisposed := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return disposed
	}

	var refreshState func()
	refreshState = func() {
		if isDisposed() {
			return
		}
		mu.Lock()
		if refreshing {
			refreshQueued = true
			mu.Unlock()
			return
		}
		refreshing = true
		mu.Unlock()

		state := PollRemoteServerState(options.RemoteURL, options.Token)
		if state != nil && !isDisposed() {
			UpdateStateFromRemote(*state, handlers)
		}

		mu.Lock()
		refreshing = false
		shouldRefresh := refreshQueued && !disposed
		if shouldRefresh {
			refreshQueued = false
		}
		mu.Unlock()
		if shouldRefresh {
			refreshState()
		}
	}

	var scheduleRefresh func()
	var scheduleReconnect func()
	var connectEvents func()

	scheduleRefresh = func() {
		mu.Lock()
		if disposed || refreshTimer != nil {
			mu.Unlock()
			return
		}
		refreshTimer = time.AfterFunc(time.Duration(refreshDebounceMs)*time.Millisecond, func() {
			mu.Lock()
			refreshTimer = nil
			mu.Unlock()
			go refreshState()
		})
		mu.Unlock()
	}

	scheduleReconnect = func() {
		mu.Lock()
		if disposed {
			mu.Unlock()
			return
		}
		delay := retryDelay
		retryDelay = min(retryDelay*2, retryMaxMs)
		reconnectTimer = time.AfterFunc(time.Duration(delay)*time.Millisecond, func() {
			mu.Lock()
			reconnectTimer = nil
			mu.Unlock()
			go connectEvents()
		})
		mu.Unlock()
	}

	connectEvents = func() {
		if isDisposed() {
			return
		}
		streamCtx, cancel := context.WithCancel(context.Background())
		mu.Lock()
		streamCancel = cancel
		mu.Unlock()
		opened := false
		response, err := OpenRemoteEventStream(streamCtx, options.RemoteURL, options.Token)
		if err == nil && response != nil && response.StatusCode >= 200 && response.StatusCode < 300 && response.Body != nil {
			opened = true
			mu.Lock()
			retryDelay = retryInitialMs
			mu.Unlock()
			if options.OnConnectionChange != nil {
				options.OnConnectionChange(true)
			}
			// 快照是权威：每次新流都重新同步。
			go refreshState()
			consumeSseBody(response.Body, func(eventType string, _ any) {
				if !deltaEvents[eventType] {
					scheduleRefresh()
				}
			})
			_ = response.Body.Close()
		}
		mu.Lock()
		streamCancel = nil
		mu.Unlock()
		if isDisposed() {
			return
		}
		if opened && options.OnConnectionChange != nil {
			options.OnConnectionChange(false)
		}
		scheduleReconnect()
	}

	go refreshState()
	go connectEvents()
	ticker := time.NewTicker(time.Duration(fallbackPollMs) * time.Millisecond)
	go func() {
		for range ticker.C {
			if isDisposed() {
				return
			}
			go refreshState()
		}
	}()

	return func() {
		mu.Lock()
		disposed = true
		if reconnectTimer != nil {
			reconnectTimer.Stop()
			reconnectTimer = nil
		}
		if refreshTimer != nil {
			refreshTimer.Stop()
			refreshTimer = nil
		}
		cancel := streamCancel
		streamCancel = nil
		mu.Unlock()
		ticker.Stop()
		if cancel != nil {
			cancel()
		}
	}
}
