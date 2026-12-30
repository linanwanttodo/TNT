// 审批管理器：请求 ID、待处理明细、批准/拒绝/记住、事件广播与并发请求。
// 来源：extensions/cli/src/permissions/permissionManager.test.ts
package permissions

import (
	"testing"
	"time"

	coreperm "github.com/linanwanttodo/TNT/internal/core/permissions"
)

func newTestManager(t *testing.T) *coreperm.ToolPermissionManager {
	t.Helper()
	// 管理器会把决定写入审计日志；测试隔离到临时全局目录，避免污染用户目录。
	t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
	return coreperm.NewToolPermissionManager(coreperm.ToolPermissionManagerOptions{})
}

func startPermissionRequest(m *coreperm.ToolPermissionManager, call coreperm.ToolCallRequest) <-chan coreperm.PermissionRequestResult {
	result := make(chan coreperm.PermissionRequestResult, 1)
	go func() {
		result <- m.RequestPermission(call, coreperm.DefaultPermissionTimeoutMs, coreperm.PermissionRequestOptions{})
	}()
	return result
}

func waitForPendingIDs(t *testing.T, m *coreperm.ToolPermissionManager, count int) []string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		ids := m.GetPendingRequestIDs()
		if len(ids) >= count {
			return ids
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending ids = %v, want %d", ids, count)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestPermissionManagerGeneratesUniqueRequestIDs(t *testing.T) {
	manager := newTestManager(t)
	first := startPermissionRequest(manager, coreperm.ToolCallRequest{Name: "readFile", Arguments: map[string]any{"path": "/test1.txt"}})
	ids := waitForPendingIDs(t, manager, 1)
	second := startPermissionRequest(manager, coreperm.ToolCallRequest{Name: "readFile", Arguments: map[string]any{"path": "/test2.txt"}})
	ids = waitForPendingIDs(t, manager, 2)

	if ids[0] == ids[1] {
		t.Fatalf("request ids should be unique: %v", ids)
	}

	manager.ApproveRequest(ids[0], false)
	manager.ApproveRequest(ids[1], false)
	<-first
	<-second
}

func TestPermissionManagerStoresPendingDetails(t *testing.T) {
	manager := newTestManager(t)
	call := coreperm.ToolCallRequest{Name: "writeFile", Arguments: map[string]any{"path": "/test.txt", "content": "data"}}
	done := startPermissionRequest(manager, call)
	ids := waitForPendingIDs(t, manager, 1)

	pending := manager.GetPendingRequest(ids[0])
	if pending == nil {
		t.Fatal("pending request should exist")
	}
	if pending.ToolCall.Name != call.Name || pending.ToolCall.Arguments["path"] != "/test.txt" || pending.ToolCall.Arguments["content"] != "data" {
		t.Errorf("pending toolCall = %#v, want %#v", pending.ToolCall, call)
	}

	manager.ApproveRequest(ids[0], false)
	<-done
}

func TestPermissionManagerRemovesRequestAfterApproval(t *testing.T) {
	manager := newTestManager(t)
	done := startPermissionRequest(manager, coreperm.ToolCallRequest{Name: "readFile", Arguments: map[string]any{"path": "/test.txt"}})
	requestID := waitForPendingIDs(t, manager, 1)[0]
	if manager.GetPendingRequest(requestID) == nil {
		t.Fatal("pending request should exist before approval")
	}
	if !manager.ApproveRequest(requestID, false) {
		t.Fatal("approve should return true")
	}
	result := <-done
	if !result.Approved {
		t.Error("result should be approved")
	}
	if manager.GetPendingRequest(requestID) != nil {
		t.Error("request should be removed")
	}
	if len(manager.GetPendingRequestIDs()) != 0 {
		t.Errorf("pending ids = %v, want empty", manager.GetPendingRequestIDs())
	}
}

func TestPermissionManagerRemovesRequestAfterRejection(t *testing.T) {
	manager := newTestManager(t)
	done := startPermissionRequest(manager, coreperm.ToolCallRequest{Name: "runTerminalCommand", Arguments: map[string]any{"command": "rm -rf /"}})
	requestID := waitForPendingIDs(t, manager, 1)[0]
	if !manager.RejectRequest(requestID, false) {
		t.Fatal("reject should return true")
	}
	result := <-done
	if result.Approved {
		t.Error("result should not be approved")
	}
	if manager.GetPendingRequest(requestID) != nil {
		t.Error("request should be removed")
	}
}

func TestPermissionManagerHandlesMissingRequests(t *testing.T) {
	manager := newTestManager(t)
	if manager.ApproveRequest("non-existent-id", false) {
		t.Error("approve of missing request should be false")
	}
	if manager.RejectRequest("non-existent-id", false) {
		t.Error("reject of missing request should be false")
	}
}

func TestPermissionManagerSupportsRemember(t *testing.T) {
	manager := newTestManager(t)
	done := startPermissionRequest(manager, coreperm.ToolCallRequest{Name: "writeFile", Arguments: map[string]any{"path": "/test.txt"}})
	requestID := waitForPendingIDs(t, manager, 1)[0]
	manager.ApproveRequest(requestID, true)
	result := <-done
	if !result.Approved || !result.Remember {
		t.Errorf("result = %#v, want approved+remember", result)
	}
}

func TestPermissionManagerEmitsPermissionRequested(t *testing.T) {
	manager := newTestManager(t)
	seen := make(chan map[string]any, 1)
	manager.On("permissionRequested", func(event map[string]any) {
		select {
		case seen <- event:
		default:
		}
	})
	call := coreperm.ToolCallRequest{Name: "readFile", Arguments: map[string]any{"path": "/test.txt"}}
	done := startPermissionRequest(manager, call)
	select {
	case event := <-seen:
		if event["requestId"] == nil || event["requestId"] == "" {
			t.Errorf("requestId missing in event %#v", event)
		}
		requestedCall, ok := event["toolCall"].(coreperm.ToolCallRequest)
		if !ok || requestedCall.Name != call.Name {
			t.Errorf("toolCall in event = %#v, want %#v", event["toolCall"], call)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("permissionRequested was not emitted")
	}
	ids := waitForPendingIDs(t, manager, 1)
	manager.ApproveRequest(ids[0], false)
	<-done
}

func TestPermissionManagerEmitsPermissionResponseOnApproveAndReject(t *testing.T) {
	for _, approve := range []bool{true, false} {
		manager := newTestManager(t)
		responses := make(chan map[string]any, 1)
		manager.On("permissionResponse", func(event map[string]any) {
			select {
			case responses <- event:
			default:
			}
		})
		done := startPermissionRequest(manager, coreperm.ToolCallRequest{Name: "readFile", Arguments: map[string]any{"path": "/test.txt"}})
		requestID := waitForPendingIDs(t, manager, 1)[0]
		if approve {
			manager.ApproveRequest(requestID, false)
		} else {
			manager.RejectRequest(requestID, false)
		}
		select {
		case event := <-responses:
			if event["approved"] != approve {
				t.Errorf("approved = %v, want %v", event["approved"], approve)
			}
			if event["requestId"] == nil || event["requestId"] == "" {
				t.Errorf("requestId missing in event %#v", event)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("permissionResponse was not emitted (approve=%v)", approve)
		}
		<-done
	}
}

func TestPermissionManagerEmitsResponseForMissingRequest(t *testing.T) {
	manager := newTestManager(t)
	responses := make(chan map[string]any, 1)
	manager.On("permissionResponse", func(event map[string]any) {
		select {
		case responses <- event:
		default:
		}
	})
	manager.ApproveRequest("fake-id", false)
	select {
	case event := <-responses:
		if event["approved"] != true {
			t.Errorf("approved = %v, want true", event["approved"])
		}
		if event["requestId"] != "fake-id" {
			t.Errorf("requestId = %v, want fake-id", event["requestId"])
		}
	case <-time.After(2 * time.Second):
		t.Fatal("permissionResponse was not emitted for missing request")
	}
}

func TestPermissionManagerHandlesConcurrentRequests(t *testing.T) {
	manager := newTestManager(t)
	calls := []coreperm.ToolCallRequest{
		{Name: "readFile", Arguments: map[string]any{"path": "/file1.txt"}},
		{Name: "writeFile", Arguments: map[string]any{"path": "/file2.txt", "content": "data1"}},
		{Name: "runTerminalCommand", Arguments: map[string]any{"command": "ls"}},
	}
	results := make([]<-chan coreperm.PermissionRequestResult, len(calls))
	var ids []string
	for i, call := range calls {
		results[i] = startPermissionRequest(manager, call)
		// 逐个启动并等待登记，请求 id 的顺序才与 results 一一对应。
		ids = waitForPendingIDs(t, manager, i+1)
	}
	if len(ids) != 3 {
		t.Fatalf("pending ids = %v, want 3", ids)
	}
	manager.ApproveRequest(ids[0], false)
	manager.RejectRequest(ids[1], false)
	manager.ApproveRequest(ids[2], false)

	if got := (<-results[0]).Approved; !got {
		t.Error("first request should be approved")
	}
	if got := (<-results[1]).Approved; got {
		t.Error("second request should be rejected")
	}
	if got := (<-results[2]).Approved; !got {
		t.Error("third request should be approved")
	}
	if len(manager.GetPendingRequestIDs()) != 0 {
		t.Errorf("pending ids = %v, want empty", manager.GetPendingRequestIDs())
	}
}

func TestPermissionManagerHandlesEmptyAndComplexArguments(t *testing.T) {
	manager := newTestManager(t)
	empty := startPermissionRequest(manager, coreperm.ToolCallRequest{Name: "exit", Arguments: map[string]any{}})
	requestID := waitForPendingIDs(t, manager, 1)[0]
	manager.ApproveRequest(requestID, false)
	if result := <-empty; !result.Approved {
		t.Error("empty-arguments request should be approved")
	}

	complexArgs := map[string]any{
		"config":   map[string]any{"host": "localhost", "port": 3000},
		"options":  []any{"verbose", "debug"},
		"metadata": map[string]any{"version": "1.0.0"},
	}
	complex := startPermissionRequest(manager, coreperm.ToolCallRequest{Name: "complexTool", Arguments: complexArgs})
	complexID := waitForPendingIDs(t, manager, 1)[0]
	pending := manager.GetPendingRequest(complexID)
	if pending == nil {
		t.Fatal("complex pending request should exist")
	}
	if pending.ToolCall.Arguments["config"].(map[string]any)["port"] != 3000 {
		t.Errorf("complex arguments not stored: %#v", pending.ToolCall.Arguments)
	}
	manager.ApproveRequest(complexID, false)
	<-complex
}
