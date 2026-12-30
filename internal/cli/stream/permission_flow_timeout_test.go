// 请求用户权限的并发配对与超时测试。
//
// 来源：extensions/cli/src/stream/permissionFlow.timeout.test.ts
package stream

import (
	"context"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestRequestUserPermissionFlow(t *testing.T) {
	t.Run("pairs a concurrent same-name request with its own call id", func(t *testing.T) {
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
		seen := make(chan string, 2)
		callbacks := &corestream.StreamCallbacks{
			OnToolPermissionRequest: func(toolName string, toolArgs any, requestID string, preview []core.PermissionPreview, details *corestream.ToolPermissionRequestDetails) {
				seen <- requestID
			},
		}

		firstResult := make(chan bool, 1)
		go func() {
			firstResult <- corestream.RequestUserPermission(context.Background(), pfAskCall("call_1", "writeFile", map[string]any{
				"filepath": "/a.txt", "content": "data",
			}), callbacks, nil, corestream.RequestUserPermissionOptions{PermissionManager: manager})
		}()
		firstID := <-seen

		secondResult := make(chan bool, 1)
		go func() {
			secondResult <- corestream.RequestUserPermission(context.Background(), pfAskCall("call_2", "writeFile", map[string]any{
				"filepath": "/b.txt", "content": "data",
			}), callbacks, nil, corestream.RequestUserPermissionOptions{PermissionManager: manager})
		}()
		secondID := <-seen

		if firstID != "tool-request-1" || secondID != "tool-request-2" {
			t.Fatalf("seen request ids = %q,%q, want tool-request-1,tool-request-2", firstID, secondID)
		}

		pendingIDs := pfWaitForPending(t, manager, 2, time.Second)
		manager.ApproveRequest(pendingIDs[1], false)
		manager.RejectRequest(pendingIDs[0], false)

		if approved := <-firstResult; approved {
			t.Fatalf("first approved = true, want false")
		}
		if approved := <-secondResult; !approved {
			t.Fatalf("second approved = false, want true")
		}
	})

	t.Run("fails closed when no surface answers within the timeout", func(t *testing.T) {
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
		// 真实计时器替代 fake timer：用 20ms 超时代替推进 300s，语义一致。
		timeout := 20
		approved := corestream.RequestUserPermission(context.Background(), pfAskCall("call_1", "writeFile", map[string]any{
			"filepath": "/a.txt", "content": "data",
		}), pfCallbacks(), nil, corestream.RequestUserPermissionOptions{
			PermissionManager: manager,
			TimeoutMs:         &timeout,
		})
		if approved {
			t.Fatalf("approved = true, want false")
		}
		if len(manager.GetPendingRequestIDs()) != 0 {
			t.Fatalf("pending requests = %d, want 0", len(manager.GetPendingRequestIDs()))
		}
	})

	t.Run("keeps the request pending when the timeout is not reached", func(t *testing.T) {
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
		result := make(chan bool, 1)
		go func() {
			result <- corestream.RequestUserPermission(context.Background(), pfAskCall("call_1", "writeFile", map[string]any{
				"filepath": "/a.txt", "content": "data",
			}), pfCallbacks(), nil, corestream.RequestUserPermissionOptions{PermissionManager: manager})
		}()

		pendingIDs := pfWaitForPending(t, manager, 1, time.Second)
		manager.ApproveRequest(pendingIDs[0], false)
		if approved := <-result; !approved {
			t.Fatalf("approved = false, want true")
		}
		if len(manager.GetPendingRequestIDs()) != 0 {
			t.Fatalf("pending requests = %d, want 0", len(manager.GetPendingRequestIDs()))
		}
	})
}
