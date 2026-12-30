// 权限提示与轮次停止的测试：停止信号立即结算挂起提示，以及在提示打开前就停止不批准。
//
// 来源：extensions/cli/src/stream/permissionFlow.abort.test.ts
package stream

import (
	"context"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
	"github.com/linanwanttodo/TNT/internal/core/tools"
)

func pfAskCall(id, name string, args map[string]any) tools.PreprocessedToolCall {
	return tools.PreprocessedToolCall{
		ToolCall: tools.ToolCall{
			ID:        id,
			Name:      name,
			Arguments: args,
		},
	}
}

func pfCallbacks() *corestream.StreamCallbacks {
	return &corestream.StreamCallbacks{
		OnToolPermissionRequest: func(toolName string, toolArgs any, requestID string, preview []core.PermissionPreview, details *corestream.ToolPermissionRequestDetails) {
		},
	}
}

// pfToolPermissionsPort 是测试用的进程级权限端口。
type pfToolPermissionsPort struct {
	mode      permissions.PermissionMode
	headless  bool
	refreshes int
	state     func() engine.ToolPermissionsState
}

func (p *pfToolPermissionsPort) IsHeadless() bool { return p.headless }
func (p *pfToolPermissionsPort) GetState() engine.ToolPermissionsState {
	if p.state != nil {
		return p.state()
	}
	return engine.ToolPermissionsState{CurrentMode: p.mode, IsHeadless: p.headless}
}
func (p *pfToolPermissionsPort) GetCurrentMode() permissions.PermissionMode { return p.mode }
func (p *pfToolPermissionsPort) RefreshFromEngine()                         { p.refreshes++ }
func (p *pfToolPermissionsPort) SwitchMode(mode permissions.PermissionMode) {
	p.mode = mode
}

func pfWaitForPending(t *testing.T, manager *permissions.ToolPermissionManager, count int, timeout time.Duration) []string {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		ids := manager.GetPendingRequestIDs()
		if len(ids) == count {
			return ids
		}
		if time.Now().After(deadline) {
			t.Fatalf("pending requests = %d, want %d", len(ids), count)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestPermissionPromptAndTurnStop(t *testing.T) {
	t.Run("settles a pending prompt immediately when the turn is stopped", func(t *testing.T) {
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
		ctx, cancel := context.WithCancel(context.Background())
		timeout := 300_000
		resultCh := make(chan bool, 1)
		go func() {
			resultCh <- corestream.RequestUserPermission(context.Background(), pfAskCall("call_1", "writeFile", map[string]any{
				"filepath": "/a.txt", "content": "data",
			}), pfCallbacks(), nil, corestream.RequestUserPermissionOptions{
				PermissionManager: manager,
				TimeoutMs:         &timeout,
				Signal:            ctx,
			})
		}()

		pfWaitForPending(t, manager, 1, time.Second)
		cancel()

		select {
		case approved := <-resultCh:
			if approved {
				t.Fatalf("approved = true, want false")
			}
		case <-time.After(time.Second):
			t.Fatalf("request did not settle after abort")
		}
		if len(manager.GetPendingRequestIDs()) != 0 {
			t.Fatalf("pending requests = %d, want 0", len(manager.GetPendingRequestIDs()))
		}
	})

	t.Run("does not approve when the stop lands before the prompt opens", func(t *testing.T) {
		manager := permissions.NewToolPermissionManager(permissions.ToolPermissionManagerOptions{})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		timeout := 300_000
		approved := corestream.RequestUserPermission(context.Background(), pfAskCall("call_1", "writeFile", map[string]any{
			"filepath": "/a.txt", "content": "data",
		}), pfCallbacks(), nil, corestream.RequestUserPermissionOptions{
			PermissionManager: manager,
			TimeoutMs:         &timeout,
			Signal:            ctx,
		})
		if approved {
			t.Fatalf("approved = true, want false")
		}
		if len(manager.GetPendingRequestIDs()) != 0 {
			t.Fatalf("pending requests = %d, want 0", len(manager.GetPendingRequestIDs()))
		}
	})
}

func TestLinkedAbortContext(t *testing.T) {
	t.Run("follows the parent signal", func(t *testing.T) {
		parent, cancelParent := context.WithCancel(context.Background())
		child, cancelChild := tools.LinkedAbortContext(parent)
		defer cancelChild()
		if child.Err() != nil {
			t.Fatalf("child already aborted")
		}
		cancelParent()
		if child.Err() == nil {
			t.Fatalf("child did not follow the parent")
		}
	})

	t.Run("starts aborted when the parent already aborted", func(t *testing.T) {
		parent, cancelParent := context.WithCancel(context.Background())
		cancelParent()
		aborted, cancelAborted := tools.LinkedAbortContext(parent)
		defer cancelAborted()
		if aborted.Err() == nil {
			t.Fatalf("child of aborted parent is not aborted")
		}
		fresh, cancelFresh := tools.LinkedAbortContext(nil)
		defer cancelFresh()
		if fresh.Err() != nil {
			t.Fatalf("child of nil parent aborted")
		}
	})
}
