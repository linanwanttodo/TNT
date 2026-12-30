// TUIChat 工具被拒绝时停止流式响应的测试：权限选择器拒绝路径、
// 权限管理器拒绝结算与多个工具调用的取消语义。
// 来源：extensions/cli/src/ui/components/TUIChat.streamStopping.test.tsx
package components

import (
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

func TestToolPermissionRejectionFlow(t *testing.T) {
	t.Run("escape rejects with stop stream", func(t *testing.T) {
		selector := NewToolPermissionSelector("Edit", map[string]any{
			"file_path":  "/test.txt",
			"old_string": "old content",
			"new_string": "new content",
		}, "test-request-123", nil, false)
		response := selector.HandleKey(PermissionKey{Escape: true})
		if response == nil {
			t.Fatalf("expected response")
		}
		if response.RequestID != "test-request-123" || response.Approved || response.CreatePolicy || !response.StopStream {
			t.Fatalf("unexpected response %+v", response)
		}
	})

	t.Run("n key rejects with stop stream", func(t *testing.T) {
		selector := NewToolPermissionSelector("Write", map[string]any{
			"file_path": "/dangerous-file.sh",
			"content":   "rm -rf /",
		}, "dangerous-request", nil, false)
		response := selector.HandleKey(PermissionKey{Input: "n"})
		if response == nil || response.RequestID != "dangerous-request" || response.Approved || response.CreatePolicy || !response.StopStream {
			t.Fatalf("unexpected response %+v", response)
		}
	})

	t.Run("rejection response leads to stream stopping behavior", func(t *testing.T) {
		mockStreamingFunction := func(approved bool) string {
			if !approved {
				return "Partial content before rejection"
			}
			return "Full content with tool results"
		}
		rejectedResult := mockStreamingFunction(false)
		approvedResult := mockStreamingFunction(true)
		if rejectedResult != "Partial content before rejection" {
			t.Fatalf("rejected result = %q", rejectedResult)
		}
		if approvedResult != "Full content with tool results" {
			t.Fatalf("approved result = %q", approvedResult)
		}
		if rejectedResult == approvedResult {
			t.Fatalf("rejection should stop early")
		}
	})

	t.Run("permission manager handles rejection correctly", func(t *testing.T) {
		audit := false
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{Audit: &audit})
		resultCh := make(chan permissions.PermissionRequestResult, 1)
		requestID := "test-request-456"
		go func() {
			resultCh <- manager.RequestPermission(permissions.ToolCallRequest{Name: "Edit", Arguments: map[string]any{}}, 5000, permissions.PermissionRequestOptions{})
		}()
		deadline := time.Now().Add(time.Second)
		for len(manager.GetPendingRequestIDs()) == 0 && time.Now().Before(deadline) {
			time.Sleep(5 * time.Millisecond)
		}
		ids := manager.GetPendingRequestIDs()
		if len(ids) == 0 {
			t.Fatalf("request never became pending")
		}
		if manager.RejectRequest(ids[0], false) != true {
			t.Fatalf("RejectRequest returned false")
		}
		result := <-resultCh
		if result.Approved || result.Decision != permissions.PermissionDecisionDeny || result.Remember || result.StopStream {
			t.Fatalf("unexpected result %+v", result)
		}
		if len(manager.GetPendingRequestIDs()) != 0 {
			t.Fatalf("request should be removed from pending")
		}
		_ = requestID
	})

	t.Run("handles multiple tool calls when first is rejected", func(t *testing.T) {
		type call struct {
			name   string
			status string
			result string
		}
		type recorded struct {
			message string
			name    string
			status  string
		}
		var recordedCalls []recorded
		record := func(message, name, status string) {
			recordedCalls = append(recordedCalls, recorded{message, name, status})
		}
		calls := []call{{name: "Edit"}, {name: "Write"}, {name: "Read"}}
		record("Permission denied by user", calls[0].name, "errored")
		for i := 1; i < len(calls); i++ {
			record("Cancelled due to previous tool rejection", calls[i].name, "canceled")
		}
		if len(recordedCalls) != 3 {
			t.Fatalf("recorded %d, want 3", len(recordedCalls))
		}
		if recordedCalls[0] != (recorded{"Permission denied by user", "Edit", "errored"}) ||
			recordedCalls[1] != (recorded{"Cancelled due to previous tool rejection", "Write", "canceled"}) ||
			recordedCalls[2] != (recorded{"Cancelled due to previous tool rejection", "Read", "canceled"}) {
			t.Fatalf("unexpected recorded calls %+v", recordedCalls)
		}
	})

	t.Run("ensures proper response content in headless mode", func(t *testing.T) {
		mockStreamingBehavior := func(isHeadless bool, finalResponse, content, fullResponse string) string {
			if isHeadless {
				if finalResponse != "" {
					return finalResponse
				}
				return content
			}
			return fullResponse
		}
		if got := mockStreamingBehavior(true, "final content", "current content", "full content"); got != "final content" {
			t.Fatalf("got %q", got)
		}
		if got := mockStreamingBehavior(true, "", "current content", "full content"); got != "current content" {
			t.Fatalf("got %q", got)
		}
		if got := mockStreamingBehavior(false, "final content", "current content", "full content"); got != "full content" {
			t.Fatalf("got %q", got)
		}
	})
}
