// 宿主端远程中继接线：轮询 `tnt --remote` 写入的中继授权，匹配当前 TUI 会话后
// 建立 WebSocket 中继循环；手机消息进入同一 HandleUserMessage 回合流程，
// 会话 AgentEvent 与快照回传给手机，并把手机在线状态反馈给 TUI 状态栏。
package hooks

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/protocol"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreSession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/relay"
)

const relayHostPollInterval = 500 * time.Millisecond

// setupRemoteRelayHost 启动 TUI 侧远程中继管理；返回清理函数。
func setupRemoteRelayHost(controller *ChatController) func() {
	ctx, cancel := context.WithCancel(context.Background())
	runtimeID := "tui-" + strconv.Itoa(os.Getpid())
	protocol.LiveHubSingleton.Bind(&protocol.LiveRuntime{
		RuntimeID:         runtimeID,
		HandleUserMessage: func(text string) { go controller.HandleUserMessage(text, nil) },
		Session: func() protocol.LiveSessionInfo {
			cwd, _ := os.Getwd()
			return protocol.LiveSessionInfo{SessionID: coreSession.GetCurrentSessionID(), WorkspaceDirectory: cwd}
		},
		WorkingDir:   func() string { cwd, _ := os.Getwd(); return cwd },
		ProviderInfo: func() (string, string) { return "", "" },
	})

	var stateMu sync.Mutex
	var host *relay.Host
	var hostCancel context.CancelFunc
	hostSID := ""
	hostSessionID := ""
	phoneConnected := false

	currentHost := func() *relay.Host {
		stateMu.Lock()
		defer stateMu.Unlock()
		return host
	}

	snapshotPayload := func(sessionID string) map[string]any {
		history := controller.ChatHistory
		messages := make([]map[string]any, 0, len(history))
		for _, item := range history {
			role := item.Message.Role
			if role == "system" {
				continue
			}
			messages = append(messages, map[string]any{"role": role, "content": item.Message.Content})
		}
		status := "idle"
		if controller.IsWaitingForResponse || controller.IsCompacting {
			status = "running"
		}
		stateMu.Lock()
		connected := phoneConnected
		stateMu.Unlock()
		return map[string]any{
			"sessionId":      sessionID,
			"status":         status,
			"phoneConnected": connected,
			"messages":       messages,
			"acpSessions":    relay.ACPSessions(),
		}
	}

	sendState := func(target *relay.Host, sessionID string) {
		if target == nil {
			return
		}
		target.Send(relay.Frame{Type: relay.TypeState, Payload: snapshotPayload(sessionID)})
	}

	eventsStop := protocol.SubscribeAgentEvents(func(event protocol.AgentEvent) {
		stateMu.Lock()
		target := host
		sid := hostSessionID
		stateMu.Unlock()
		if target == nil {
			return
		}
		if event.SessionID != "" && sid != "" && event.SessionID != sid {
			return
		}
		payload := map[string]any{}
		if raw, err := json.Marshal(event); err == nil {
			_ = json.Unmarshal(raw, &payload)
		}
		target.Send(relay.Frame{Type: relay.TypeEvent, Payload: payload})
		if event.Type == "turn.completed" || event.Type == "turn.failed" || event.Type == "turn.interrupted" {
			// 等历史写回后再推一次快照，手机端拿到最终状态与完整消息。
			go func(h *relay.Host, sessionID string) {
				time.Sleep(150 * time.Millisecond)
				sendState(h, sessionID)
			}(target, sid)
		}
	})

	stopHost := func() {
		stateMu.Lock()
		previous := host
		previousCancel := hostCancel
		host = nil
		hostCancel = nil
		hostSID = ""
		hostSessionID = ""
		phoneConnected = false
		stateMu.Unlock()
		if previousCancel != nil {
			previousCancel()
		}
		if previous != nil {
			previous.Close()
		}
		controller.SetRemoteHostState(false, false)
	}

	startHost := func(grant relay.Grant, sessionID string) {
		hostCtx, stop := context.WithCancel(ctx)
		var active *relay.Host
		active = relay.NewHost(grant, relay.HostCallbacks{
			OnUserMessage: func(text string) {
				active.Send(relay.Frame{Type: relay.TypeUserMessage, Payload: map[string]any{"text": text}})
				go controller.HandleUserMessage(text, nil)
			},
			OnPhonePresence: func(connected bool) {
				stateMu.Lock()
				phoneConnected = connected
				stateMu.Unlock()
				controller.SetRemoteHostState(true, connected)
				if connected {
					sendState(active, sessionID)
				}
			},
			OnConnected: func() {
				stateMu.Lock()
				connected := phoneConnected
				stateMu.Unlock()
				controller.SetRemoteHostState(true, connected)
				sendState(active, sessionID)
			},
			OnStateRequest: func() { sendState(active, sessionID) },
		})
		stateMu.Lock()
		host = active
		hostCancel = stop
		hostSID = grant.SID
		hostSessionID = sessionID
		phoneConnected = false
		stateMu.Unlock()
		controller.SetRemoteHostState(true, false)
		go active.Run(hostCtx)
	}

	go func() {
		ticker := time.NewTicker(relayHostPollInterval)
		defer ticker.Stop()
		lastPointerSession := ""
		lastPointerAt := time.Time{}
		for {
			select {
			case <-ctx.Done():
				stopHost()
				return
			case <-ticker.C:
			}
			sessionID := coreSession.GetCurrentSessionID()
			if sessionID != "" && (sessionID != lastPointerSession || time.Since(lastPointerAt) > 30*time.Second) {
				if relay.WriteSessionPointer(sessionID) == nil {
					lastPointerSession = sessionID
					lastPointerAt = time.Now()
				}
			}
			grant, ok := relay.ReadGrant()
			if !ok || sessionID == "" || (grant.SessionID != "" && grant.SessionID != sessionID) {
				if currentHost() != nil {
					stopHost()
				}
				continue
			}
			stateMu.Lock()
			activeSID := hostSID
			activeSession := hostSessionID
			hasHost := host != nil
			stateMu.Unlock()
			if hasHost && activeSID == grant.SID && activeSession == sessionID {
				continue
			}
			stopHost()
			startHost(grant, sessionID)
		}
	}()

	return func() {
		eventsStop()
		cancel()
		stopHost()
		protocol.LiveHubSingleton.Unbind(runtimeID)
		relay.ClearSessionPointer()
	}
}

// relayStatusText 生成状态栏展示文案；未托管远程时返回空串。
func relayStatusText(active, phoneConnected bool) string {
	if !active {
		return ""
	}
	if phoneConnected {
		return i18n.T("uiHooks.phoneConnected", nil)
	}
	return i18n.T("uiHooks.phoneDisconnected", nil)
}
