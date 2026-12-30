// requestUserPermission 的记住处理测试：会话级记住与单次批准的作用域。
//
// 来源：extensions/cli/src/stream/permissionFlow.remember.test.ts
package stream

import (
	"context"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

func TestRequestUserPermissionRememberHandling(t *testing.T) {
	t.Cleanup(func() { permissions.CLIClearSessionApprovals("") })

	t.Run("holds the approval for the session when the answer carries remember", func(t *testing.T) {
		permissions.CLIClearSessionApprovals("")
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
		result := make(chan bool, 1)
		call := pfAskCall("call_1", "Write", map[string]any{"filepath": "/a.txt", "content": "data"})
		go func() {
			result <- corestream.RequestUserPermission(context.Background(), call, pfCallbacks(), nil, corestream.RequestUserPermissionOptions{PermissionManager: manager})
		}()

		requestID := pfWaitForPending(t, manager, 1, time.Second)[0]
		manager.ApproveRequest(requestID, true)

		if approved := <-result; !approved {
			t.Fatalf("approved = false, want true")
		}
		if !permissions.CLIHasSessionApproval("Write", map[string]any{"filepath": "/a.txt"}) {
			t.Fatalf("session approval not held for Write /a.txt")
		}
	})

	t.Run("does not hold an approval when the answer is remember-once", func(t *testing.T) {
		permissions.CLIClearSessionApprovals("")
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
		result := make(chan bool, 1)
		call := pfAskCall("call_1", "Write", map[string]any{"filepath": "/a.txt", "content": "data"})
		go func() {
			result <- corestream.RequestUserPermission(context.Background(), call, pfCallbacks(), nil, corestream.RequestUserPermissionOptions{PermissionManager: manager})
		}()

		requestID := pfWaitForPending(t, manager, 1, time.Second)[0]
		manager.ApproveRequest(requestID, false)

		if approved := <-result; !approved {
			t.Fatalf("approved = false, want true")
		}
		// TS 检查的是另一个工具名 writeFile 没有会话批准；这里保持同一断言。
		if permissions.CLIHasSessionApproval("writeFile", map[string]any{"filepath": "/a.txt"}) {
			t.Fatalf("session approval unexpectedly held for writeFile /a.txt")
		}
	})
}
