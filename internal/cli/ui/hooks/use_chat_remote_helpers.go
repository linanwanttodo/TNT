// 远程模式（tnt --remote）的 HTTP 辅助：历史比较、状态轮询、SSE 连接、
// 远程消息/暂停/权限应答、远程 exit/diff/apply。
//
// 来源：extensions/cli/src/ui/hooks/useChat.remote.helpers.ts
package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	coreutil "github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

// HistoriesEqual 比较两份历史：远程轮询每 500 毫秒一次，所以必须廉价——
// 长度加最后一条的 JSON 就足够跳过冗余的 setState。远程历史只在尾部增长，
// 已接受的前面条目不可变，所以同长度同尾部视为不变。
func HistoriesEqual(a, b []core.ChatHistoryItem) bool {
	if len(a) != len(b) {
		return false
	}
	if len(a) == 0 {
		return true
	}
	aJSON, errA := json.Marshal(a[len(a)-1])
	bJSON, errB := json.Marshal(b[len(b)-1])
	if errA != nil || errB != nil {
		return false
	}
	return string(aJSON) == string(bJSON)
}

// RemoteServeHeaders 返回受 token 保护的 serve 实例需要的请求头：
// 回环服务器不加 token，只有设置了与服务端相同的环境变量 TNT_SERVE_TOKEN 才带。
func RemoteServeHeaders(token string) map[string]string {
	value := strings.TrimSpace(token)
	if value == "" {
		value = strings.TrimSpace(os.Getenv("TNT_SERVE_TOKEN"))
	}
	if value != "" {
		return map[string]string{"Authorization": "Bearer " + value}
	}
	return map[string]string{}
}

// PollRemoteServerState 拉取远程服务端的完整快照。
func PollRemoteServerState(remoteURL, token string) *RemoteServerState {
	if _, err := coreutil.AssertConfiguredHTTPURL(remoteURL + "/state"); err != nil {
		coreutil.Logger.Error("Failed to poll server state:", err)
		return nil
	}
	request, err := http.NewRequest(http.MethodGet, remoteURL+"/state", nil)
	if err != nil {
		coreutil.Logger.Error("Failed to poll server state:", err)
		return nil
	}
	for key, value := range RemoteServeHeaders(token) {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		coreutil.Logger.Error("Failed to poll server state:", err)
		return nil
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		coreutil.Logger.Error("Failed to poll server state:", fmt.Errorf("%s", i18n.T("uiHooks.fetchStateFailed", map[string]any{"message": httpStatusText(response)})))
		return nil
	}
	var state RemoteServerState
	if err := json.NewDecoder(response.Body).Decode(&state); err != nil {
		coreutil.Logger.Error("Failed to poll server state:", err)
		return nil
	}
	return &state
}

// OpenRemoteEventStream 打开 SSE 流；调用方消费响应体，流关闭或请求被拒即重连。
func OpenRemoteEventStream(ctx context.Context, remoteURL, token string) (*http.Response, error) {
	if _, err := coreutil.AssertConfiguredHTTPURL(remoteURL + "/events"); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, remoteURL+"/events", nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept", "text/event-stream")
	for key, value := range RemoteServeHeaders(token) {
		request.Header.Set(key, value)
	}
	return http.DefaultClient.Do(request)
}

// PermissionRef 对应 TS 的 { current: string | null } 可变引用。
type PermissionRef struct {
	Current *string
}

// RemoteStateHandlers 是远程状态同步写回本地界面的回调。
type RemoteStateHandlers struct {
	SetIsWaitingForResponse    func(bool)
	SetResponseStartTime       func(updater func(prev *int64) *int64)
	SetActivePermissionRequest func(updater func(current *ActivePermissionRequest) *ActivePermissionRequest)
	PermissionRef              *PermissionRef
}

// UpdateStateFromRemote 用远程服务端状态更新本地界面。
func UpdateStateFromRemote(state RemoteServerState, handlers RemoteStateHandlers) {
	// 用服务端会话的 history 更新聊天历史。
	if state.Session != nil && state.Session.History != nil {
		newHistory := state.Session.History
		if !services.Services.ChatHistory.IsRemoteMode() {
			services.Services.ChatHistory.SetRemoteMode(true)
		}
		func() {
			defer func() { _ = recover() }()
			current := services.Services.ChatHistory.GetHistory()
			if !HistoriesEqual(current, newHistory) {
				services.Services.ChatHistory.SetHistory(newHistory)
			}
		}()
	}

	if handlers.SetIsWaitingForResponse != nil {
		handlers.SetIsWaitingForResponse(state.IsProcessing)
	}
	if state.IsProcessing {
		if handlers.SetResponseStartTime != nil {
			handlers.SetResponseStartTime(func(previous *int64) *int64 {
				if previous != nil {
					return previous
				}
				now := time.Now().UnixMilli()
				return &now
			})
		}
	} else if handlers.SetResponseStartTime != nil {
		handlers.SetResponseStartTime(func(*int64) *int64 { return nil })
	}

	// 展示待处理权限请求；在刷新之间保持稳定。更新器与屏上的请求比较，
	// 所以应答没送到服务端的提示会在下一次轮询时再次出现。
	if handlers.SetActivePermissionRequest != nil {
		pending := state.PendingPermission
		if pending != nil {
			if handlers.PermissionRef != nil {
				requestID := pending.RequestID
				handlers.PermissionRef.Current = &requestID
			}
			handlers.SetActivePermissionRequest(func(current *ActivePermissionRequest) *ActivePermissionRequest {
				if current != nil && current.RequestID == pending.RequestID {
					return current
				}
				return &ActivePermissionRequest{
					ToolName:             pending.ToolName,
					ToolArgs:             pending.ToolArgs,
					RequestID:            pending.RequestID,
					ToolCallPreview:      nil,
					HasDynamicEvaluation: false,
				}
			})
		} else {
			if handlers.PermissionRef != nil {
				handlers.PermissionRef.Current = nil
			}
			handlers.SetActivePermissionRequest(func(current *ActivePermissionRequest) *ActivePermissionRequest {
				if current != nil {
					return nil
				}
				return current
			})
		}
	}
}

func addSystemMessageSafe(message string) {
	_ = services.Services.ChatHistory.AddSystemMessage(message)
}

// HandleRemoteExit 处理远程模式的 /exit 命令。
func HandleRemoteExit(remoteURL string, exit func(), token string) {
	if _, err := coreutil.AssertConfiguredHTTPURL(remoteURL + "/exit"); err != nil {
		coreutil.Logger.Error("Failed to send exit request to remote server:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectShutdown", nil))
		return
	}
	request, err := http.NewRequest(http.MethodPost, remoteURL+"/exit", nil)
	if err != nil {
		coreutil.Logger.Error("Failed to send exit request to remote server:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectShutdown", nil))
		return
	}
	for key, value := range RemoteServeHeaders(token) {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		coreutil.Logger.Error("Failed to send exit request to remote server:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectShutdown", nil))
		return
	}
	defer response.Body.Close()
	if response.StatusCode >= 200 && response.StatusCode < 300 {
		addSystemMessageSafe(i18n.T("uiHooks.remoteShuttingDown", nil))
		time.AfterFunc(time.Second, func() {
			if exit != nil {
				exit()
			}
		})
		return
	}
	var body bytes.Buffer
	_, _ = body.ReadFrom(response.Body)
	coreutil.Logger.Error("Remote shutdown failed:", body.String())
	addSystemMessageSafe(i18n.T("uiHooks.remoteShutdownFailed", nil))
}

// HandleRemoteMessageOptions 是远程消息发送参数。
type HandleRemoteMessageOptions struct {
	RemoteURL      string
	MessageContent string
	Token          string
}

// HandleRemoteMessage 把消息发给远程服务端。
func HandleRemoteMessage(options HandleRemoteMessageOptions) {
	if _, err := coreutil.AssertConfiguredHTTPURL(options.RemoteURL + "/message"); err != nil {
		coreutil.Logger.Error("Failed to send message to remote server:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectFailed", nil))
		return
	}
	payload, _ := json.Marshal(map[string]any{"message": options.MessageContent})
	request, err := http.NewRequest(http.MethodPost, options.RemoteURL+"/message", bytes.NewReader(payload))
	if err != nil {
		coreutil.Logger.Error("Failed to send message to remote server:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectFailed", nil))
		return
	}
	request.Header.Set("Content-Type", "application/json")
	for key, value := range RemoteServeHeaders(options.Token) {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		coreutil.Logger.Error("Failed to send message to remote server:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectFailed", nil))
		return
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var errorBody map[string]any
		_ = json.NewDecoder(response.Body).Decode(&errorBody)
		errorMessage, _ := errorBody["error"].(string)
		if errorMessage == "" {
			errorMessage = i18n.T("uiHooks.remoteSendFailed", nil)
		}
		addSystemMessageSafe(i18n.T("chatCli.errorPrefix", map[string]any{"message": errorMessage}))
	}
}

// HandleRemotePause 打断远程服务端在跑的轮次。
// 服务端以 400 拒绝空的 /message；/pause 才是中断路由。
func HandleRemotePause(remoteURL, token string) bool {
	if _, err := coreutil.AssertConfiguredHTTPURL(remoteURL + "/pause"); err != nil {
		coreutil.Logger.Error("Failed to pause remote run:", err)
		return false
	}
	request, err := http.NewRequest(http.MethodPost, remoteURL+"/pause", nil)
	if err != nil {
		coreutil.Logger.Error("Failed to pause remote run:", err)
		return false
	}
	for key, value := range RemoteServeHeaders(token) {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		coreutil.Logger.Error("Failed to pause remote run:", err)
		return false
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var body bytes.Buffer
		_, _ = body.ReadFrom(response.Body)
		coreutil.Logger.Error("Failed to pause remote run:", body.String())
		return false
	}
	return true
}

// HandleRemotePermissionOptions 是远程权限应答参数。
type HandleRemotePermissionOptions struct {
	RemoteURL string
	RequestID string
	Approved  bool
	Token     string
}

// HandleRemotePermissionResponse 应答远程服务端的待处理工具权限请求。
func HandleRemotePermissionResponse(options HandleRemotePermissionOptions) bool {
	if _, err := coreutil.AssertConfiguredHTTPURL(options.RemoteURL + "/permission"); err != nil {
		coreutil.Logger.Error("Failed to answer remote permission request:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectFailed", nil))
		return false
	}
	payload, _ := json.Marshal(map[string]any{"requestId": options.RequestID, "approved": options.Approved})
	request, err := http.NewRequest(http.MethodPost, options.RemoteURL+"/permission", bytes.NewReader(payload))
	if err != nil {
		coreutil.Logger.Error("Failed to answer remote permission request:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectFailed", nil))
		return false
	}
	request.Header.Set("Content-Type", "application/json")
	for key, value := range RemoteServeHeaders(options.Token) {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		coreutil.Logger.Error("Failed to answer remote permission request:", err)
		addSystemMessageSafe(i18n.T("uiHooks.remoteConnectFailed", nil))
		return false
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var errorBody map[string]any
		_ = json.NewDecoder(response.Body).Decode(&errorBody)
		errorMessage, _ := errorBody["error"].(string)
		if errorMessage == "" {
			errorMessage = i18n.T("uiHooks.remoteAnswerFailed", nil)
		}
		addSystemMessageSafe(i18n.T("chatCli.errorPrefix", map[string]any{"message": errorMessage}))
		return false
	}
	return true
}

func fetchRemoteDiffForRemote(remoteURL, token string) (string, error) {
	if _, err := coreutil.AssertConfiguredHTTPURL(remoteURL + "/diff"); err != nil {
		return "", err
	}
	request, err := http.NewRequest(http.MethodGet, remoteURL+"/diff", nil)
	if err != nil {
		return "", err
	}
	for key, value := range RemoteServeHeaders(token) {
		request.Header.Set(key, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return "", fmt.Errorf("Failed to fetch diff: %s", httpStatusText(response))
	}
	var payload map[string]any
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return "", err
	}
	diff, _ := payload["diff"].(string)
	return diff, nil
}

// HandleRemoteDiff 处理远程模式的 /diff 命令。
func HandleRemoteDiff(remoteURL, token string) {
	diffContent, err := fetchRemoteDiffForRemote(remoteURL, token)
	if err != nil {
		coreutil.Logger.Error("Failed to fetch diff from remote server:", err)
		addSystemMessageSafe(i18n.T("uiHooks.fetchDiffFailed", map[string]any{"message": coreutils.FormatError(err)}))
		return
	}
	if strings.TrimSpace(diffContent) == "" {
		addSystemMessageSafe(i18n.T("diff.empty", nil))
		return
	}
	addSystemMessageSafe(i18n.T("uiHooks.remoteDiffPrefix", map[string]any{"diff": diffContent}))
}

// HandleRemoteApply 处理远程模式的 /apply 命令。
func HandleRemoteApply(remoteURL, token string) {
	diffContent, err := fetchRemoteDiffForRemote(remoteURL, token)
	if err != nil {
		coreutil.Logger.Error("Failed to fetch diff from remote server:", err)
		addSystemMessageSafe(i18n.T("uiHooks.fetchDiffFailed", map[string]any{"message": coreutils.FormatError(err)}))
		return
	}
	if strings.TrimSpace(diffContent) == "" {
		addSystemMessageSafe(i18n.T("uiHooks.applyNoChanges", nil))
		return
	}
	command := exec.Command("git", "apply")
	command.Stdin = bytes.NewBufferString(diffContent)
	var stderr bytes.Buffer
	command.Stderr = &stderr
	if err := command.Run(); err != nil {
		message := coreutils.FormatError(err)
		if trimmed := strings.TrimSpace(stderr.String()); trimmed != "" {
			message = trimmed
		}
		addSystemMessageSafe(i18n.T("uiHooks.applyDiffFailed", map[string]any{"message": message}))
		return
	}
	addSystemMessageSafe(i18n.T("uiHooks.applySucceeded", map[string]any{"check": ""}))
}
