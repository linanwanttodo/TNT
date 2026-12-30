// ACP 权限桥测试：allow_once、allow_always 与取消/失败都映射到权限管理器。
//
// 来源：extensions/cli/src/acp/permissions.test.ts
package acp

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

type fakePermissionClient struct {
	mu        sync.Mutex
	method    string
	params    any
	response  any
	err       error
	callCount int
}

func (f *fakePermissionClient) Request(ctx context.Context, method string, params any) (any, error) {
	f.mu.Lock()
	f.method = method
	f.params = params
	f.callCount++
	response, err := f.response, f.err
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}
	return response, nil
}

func (f *fakePermissionClient) Notify(ctx context.Context, method string, params any) error {
	return nil
}

type pendingPermission struct {
	requestID string
	result    chan permissions.PermissionRequestResult
}

func startPendingPermission(t *testing.T) pendingPermission {
	t.Helper()
	events := make(chan string, 1)
	permissions.ToolPermissionManagerInstance.On("permissionRequested", func(payload map[string]any) {
		requestID, _ := payload["requestId"].(string)
		select {
		case events <- requestID:
		default:
		}
	})
	result := make(chan permissions.PermissionRequestResult, 1)
	go func() {
		result <- permissions.ToolPermissionManagerInstance.RequestPermission(
			permissions.ToolCallRequest{Name: "Write", Arguments: map[string]any{"filepath": "notes.txt"}},
			0,
			permissions.PermissionRequestOptions{},
		)
	}()
	select {
	case requestID := <-events:
		return pendingPermission{requestID: requestID, result: result}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for permission request")
		return pendingPermission{}
	}
}

func waitPermission(t *testing.T, pending pendingPermission) permissions.PermissionRequestResult {
	t.Helper()
	select {
	case result := <-pending.result:
		return result
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for permission result")
		return permissions.PermissionRequestResult{}
	}
}

func TestACPPermissionBridge(t *testing.T) {
	t.Cleanup(func() {
		permissions.CLIClearSessionApprovals("")
		permissions.ToolPermissionManagerInstance.CancelAll("aborted")
	})

	t.Run("maps allow_once to an approval and forwards the tool call id", func(t *testing.T) {
		client := &fakePermissionClient{response: map[string]any{
			"outcome": map[string]any{"outcome": "selected", "optionId": "allow_once"},
		}}
		pending := startPendingPermission(t)
		RequestToolPermission(ToolPermissionRequest{
			Client: client, SessionID: "session-1", ToolName: "Write",
			ToolArgs:  map[string]any{"filepath": "notes.txt"},
			RequestID: pending.requestID, ToolCallID: "call-1", Signal: context.Background(),
		})
		result := waitPermission(t, pending)
		if !result.Approved || result.Decision != permissions.PermissionDecisionOnce || result.Remember || result.StopStream {
			t.Fatalf("unexpected result: %+v", result)
		}
		client.mu.Lock()
		defer client.mu.Unlock()
		if client.method != "session/request_permission" {
			t.Fatalf("method = %q", client.method)
		}
		params := client.params.(map[string]any)
		if params["sessionId"] != "session-1" {
			t.Fatalf("params = %+v", params)
		}
		toolCall := params["toolCall"].(map[string]any)
		if toolCall["toolCallId"] != "call-1" || toolCall["kind"] != "edit" || toolCall["status"] != "pending" {
			t.Fatalf("toolCall = %+v", toolCall)
		}
	})

	t.Run("maps allow_always to a session approval", func(t *testing.T) {
		client := &fakePermissionClient{response: map[string]any{
			"outcome": map[string]any{"outcome": "selected", "optionId": "allow_always"},
		}}
		pending := startPendingPermission(t)
		RequestToolPermission(ToolPermissionRequest{
			Client: client, SessionID: "session-1", ToolName: "Write",
			ToolArgs:  map[string]any{"filepath": "notes.txt"},
			RequestID: pending.requestID, ToolCallID: "call-1", Signal: context.Background(),
		})
		result := waitPermission(t, pending)
		if !result.Approved || result.Decision != permissions.PermissionDecisionSession || !result.Remember || result.StopStream {
			t.Fatalf("unexpected result: %+v", result)
		}
		if permissions.CLIHasSessionApproval("Write", map[string]any{"filepath": "notes.txt"}) {
			t.Fatal("bridge must not store the session approval itself")
		}
	})

	t.Run("treats a cancelled or failed request as a rejection", func(t *testing.T) {
		cancelled := startPendingPermission(t)
		RequestToolPermission(ToolPermissionRequest{
			Client: &fakePermissionClient{response: map[string]any{
				"outcome": map[string]any{"outcome": "cancelled"},
			}},
			SessionID: "session-1", ToolName: "Write", ToolArgs: map[string]any{},
			RequestID: cancelled.requestID, Signal: context.Background(),
		})
		result := waitPermission(t, cancelled)
		if result.Approved || result.Decision != permissions.PermissionDecisionDeny || result.Remember || result.StopStream {
			t.Fatalf("unexpected cancel result: %+v", result)
		}

		failed := startPendingPermission(t)
		RequestToolPermission(ToolPermissionRequest{
			Client:    &fakePermissionClient{err: errors.New("client went away")},
			SessionID: "session-1", ToolName: "Write", ToolArgs: map[string]any{},
			RequestID: failed.requestID, Signal: context.Background(),
		})
		result = waitPermission(t, failed)
		if result.Approved || result.Decision != permissions.PermissionDecisionDeny || result.Remember || result.StopStream {
			t.Fatalf("unexpected failure result: %+v", result)
		}
	})
}
