// 远程辅助函数测试：历史比较的廉价判定与待处理权限的稳定展示。
//
// 来源：extensions/cli/src/ui/hooks/useChat.remote.helpers.test.ts
package hooks

import (
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/services"
	"github.com/linanwanttodo/TNT/internal/core"
)

func remoteItem(content string) core.ChatHistoryItem {
	return core.ChatHistoryItem{Message: core.ChatMessage{Role: "user", Content: content}}
}

func TestHistoriesEqualSameTailUnchanged(t *testing.T) {
	current := []core.ChatHistoryItem{remoteItem("one"), remoteItem("two")}
	next := []core.ChatHistoryItem{remoteItem("one"), remoteItem("two")}
	if !HistoriesEqual(current, next) {
		t.Fatalf("expected unchanged")
	}
}

func TestHistoriesEqualDifferentLengthChanged(t *testing.T) {
	current := []core.ChatHistoryItem{remoteItem("one")}
	next := []core.ChatHistoryItem{remoteItem("one"), remoteItem("two")}
	if HistoriesEqual(current, next) {
		t.Fatalf("expected changed")
	}
}

func TestHistoriesEqualDifferentTailChanged(t *testing.T) {
	current := []core.ChatHistoryItem{remoteItem("one"), remoteItem("two")}
	next := []core.ChatHistoryItem{remoteItem("one"), remoteItem("changed")}
	if HistoriesEqual(current, next) {
		t.Fatalf("expected changed")
	}
}

func TestHistoriesEqualTwoEmptyUnchanged(t *testing.T) {
	if !HistoriesEqual([]core.ChatHistoryItem{}, []core.ChatHistoryItem{}) {
		t.Fatalf("expected unchanged")
	}
}

func TestUpdateStateFromRemoteShowsPendingPermissionAgainAfterFailedAnswer(t *testing.T) {
	var active *ActivePermissionRequest
	handlers := RemoteStateHandlers{
		SetIsWaitingForResponse: func(bool) {},
		SetResponseStartTime:    func(updater func(prev *int64) *int64) { updater(nil) },
		SetActivePermissionRequest: func(updater func(current *ActivePermissionRequest) *ActivePermissionRequest) {
			active = updater(active)
		},
		PermissionRef: &PermissionRef{},
	}
	state := func(requestID string) RemoteServerState {
		result := RemoteServerState{IsProcessing: true}
		if requestID != "" {
			result.PendingPermission = &RemotePendingPermission{
				RequestID: requestID,
				ToolName:  "bash",
				ToolArgs:  map[string]any{"command": "ls"},
			}
		}
		return result
	}

	UpdateStateFromRemote(state("req-1"), handlers)
	if active == nil || active.RequestID != "req-1" {
		t.Fatalf("expected req-1 active, got %+v", active)
	}

	// 用户已应答但 POST 失败，界面清掉提示而服务端仍挂着同一个请求。
	active = nil
	UpdateStateFromRemote(state("req-1"), handlers)
	if active == nil || active.RequestID != "req-1" {
		t.Fatalf("expected req-1 shown again, got %+v", active)
	}
	_ = services.Services
}
