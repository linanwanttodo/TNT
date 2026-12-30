// 自动模式的权限判定测试：确定性快路径 → 分类器 → 失败闭合/熔断的顺序与行为。
//
// 来源：extensions/cli/src/stream/autoModeApproval.test.ts
package stream

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/engine"
	"github.com/linanwanttodo/TNT/internal/core/permissions"
	corestream "github.com/linanwanttodo/TNT/internal/core/stream"
)

var autoVerdictJSON = regexp.MustCompile(`(?s)\{.*\}`)

// stubAutoClassifier 用返回的 JSON 文本模拟分类模型；返回值计数调用次数。
func stubAutoClassifier(t *testing.T, content func() (string, error)) *int {
	t.Helper()
	calls := new(int)
	previous := corestream.ClassifyAutoActionFn
	corestream.ClassifyAutoActionFn = func(ctx permissions.AutoClassifierContext) permissions.AutoClassifierVerdict {
		*calls++
		text, err := content()
		if err != nil {
			return permissions.AutoClassifierVerdict{Outcome: "unavailable", Reason: err.Error()}
		}
		match := autoVerdictJSON.FindString(text)
		if match == "" {
			return permissions.AutoClassifierVerdict{Outcome: "unavailable", Reason: "no verdict"}
		}
		var parsed struct {
			Allow  bool   `json:"allow"`
			Reason string `json:"reason"`
		}
		if err := json.Unmarshal([]byte(match), &parsed); err != nil {
			return permissions.AutoClassifierVerdict{Outcome: "unavailable", Reason: err.Error()}
		}
		if parsed.Allow {
			return permissions.AutoClassifierVerdict{Outcome: "allow", Reason: parsed.Reason}
		}
		return permissions.AutoClassifierVerdict{Outcome: "block", Reason: parsed.Reason}
	}
	t.Cleanup(func() { corestream.ClassifyAutoActionFn = previous })
	return calls
}

func autoContextWith() *corestream.AutoContext {
	return &corestream.AutoContext{
		LlmAPI:  struct{}{},
		Model:   map[string]any{"model": "test-model"},
		History: []core.ChatHistoryItem{},
	}
}

func autoModeServices(mode permissions.PermissionMode) *engine.EngineServices {
	return &engine.EngineServices{ToolPermissions: &pfToolPermissionsPort{mode: mode}}
}

func autoWriteCall(path string) map[string]any {
	return map[string]any{"filepath": path, "content": "hello"}
}

func autoDeleteCall(path string) map[string]any {
	return map[string]any{"filepath": path}
}

func TestCheckToolPermissionApprovalInAutoMode(t *testing.T) {
	writeAskPolicies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
		{Tool: "Write", Permission: permissions.PermissionAsk},
	}}

	t.Run("allows a workspace edit without asking the classifier", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		calls := stubAutoClassifier(t, func() (string, error) {
			return `{"allow": false, "reason": "should not run"}`, nil
		})
		services := autoModeServices(permissions.PermissionModeAuto)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Write", autoWriteCall("src/in-workspace.txt")), nil, false,
				&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
		})
		if !result.Approved {
			t.Fatalf("approved = false, want true (%+v)", result)
		}
		if *calls != 0 {
			t.Fatalf("classifier called %d times, want 0", *calls)
		}
	})

	t.Run("allows a safe tool without asking the classifier", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		calls := stubAutoClassifier(t, func() (string, error) {
			return `{"allow": false, "reason": "no"}`, nil
		})
		policies := permissions.ToolPermissions{Policies: []permissions.ToolPermissionPolicy{
			{Tool: "Read", Permission: permissions.PermissionAsk},
		}}
		services := autoModeServices(permissions.PermissionModeAuto)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, policies,
				pfAskCall("call-2", "Read", map[string]any{"path": "x.txt"}), nil, false,
				&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
		})
		if !result.Approved {
			t.Fatalf("approved = false, want true (%+v)", result)
		}
		if *calls != 0 {
			t.Fatalf("classifier called %d times, want 0", *calls)
		}
	})

	t.Run("runs the classifier for what is left and allows on its verdict", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		calls := stubAutoClassifier(t, func() (string, error) {
			return `{"allow": true, "reason": "writes the file the user asked for"}`, nil
		})
		services := autoModeServices(permissions.PermissionModeAuto)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Delete", autoDeleteCall("notes.txt")), nil, false,
				&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
		})
		if !result.Approved {
			t.Fatalf("approved = false, want true (%+v)", result)
		}
		if *calls != 1 {
			t.Fatalf("classifier called %d times, want 1", *calls)
		}
	})

	t.Run("denies on a blocking verdict with the classifier's reason", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		stubAutoClassifier(t, func() (string, error) {
			return `{"allow": false, "reason": "overwrites a file outside the workspace"}`, nil
		})
		services := autoModeServices(permissions.PermissionModeAuto)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Delete", autoDeleteCall("notes.txt")), nil, false,
				&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
		})
		if result.Approved {
			t.Fatalf("approved = true, want false")
		}
		if result.Message == nil || !strings.Contains(*result.Message, "overwrites a file outside the workspace") {
			t.Fatalf("message = %v, want classifier reason", result.Message)
		}
	})

	t.Run("asks the human instead of the classifier for a call outside the workspace", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		calls := stubAutoClassifier(t, func() (string, error) {
			return `{"allow": true, "reason": "allowed"}`, nil
		})
		services := autoModeServices(permissions.PermissionModeAuto)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Write", autoWriteCall("../outside.txt")), nil, false,
				&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
		})
		if result.Approved {
			t.Fatalf("approved = true, want false")
		}
		if *calls != 0 {
			t.Fatalf("classifier called %d times, want 0", *calls)
		}
	})

	t.Run("fails closed in headless when the classifier is unavailable", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		stubAutoClassifier(t, func() (string, error) {
			return "", errors.New("network down")
		})
		services := autoModeServices(permissions.PermissionModeAuto)

		var result corestream.PermissionApprovalResult
		engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
			result = corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
				pfAskCall("call-1", "Delete", autoDeleteCall("notes.txt")), nil, true,
				&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
		})
		if result.Approved {
			t.Fatalf("approved = true, want false")
		}
		if result.DenialReason != "policy" {
			t.Fatalf("denialReason = %q, want policy", result.DenialReason)
		}
	})

	t.Run("stops consulting the classifier after the denial limits", func(t *testing.T) {
		t.Setenv("TNT_GLOBAL_DIR", t.TempDir())
		permissions.ResetAutoDenialState()
		calls := stubAutoClassifier(t, func() (string, error) {
			return `{"allow": false, "reason": "blocked"}`, nil
		})
		services := autoModeServices(permissions.PermissionModeAuto)

		ask := func() corestream.PermissionApprovalResult {
			var result corestream.PermissionApprovalResult
			engine.RunWithEngineServices(context.Background(), services, func(ctx context.Context) {
				result = corestream.CheckToolPermissionApproval(ctx, writeAskPolicies,
					pfAskCall("call-1", "Delete", autoDeleteCall("notes.txt")), nil, true,
					&corestream.CheckToolPermissionOptions{AutoContext: autoContextWith()})
			})
			return result
		}

		for i := 0; i < 3; i++ {
			if ask().Approved {
				t.Fatalf("round %d approved = true, want false", i)
			}
		}
		if *calls != 3 {
			t.Fatalf("classifier called %d times, want 3", *calls)
		}

		breaker := ask()
		if breaker.Approved {
			t.Fatalf("breaker approved = true, want false")
		}
		// 熔断后未再调用分类器。
		if *calls != 3 {
			t.Fatalf("classifier called %d times after breaker, want 3", *calls)
		}
	})
}
