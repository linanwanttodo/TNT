// ACP 权限桥：把工具权限请求发给客户端，再把客户端的选择转回权限管理器。
//
// 来源：extensions/cli/src/acp/permissions.ts
package acp

import (
	"context"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
)

// PermissionOptions 是呈现给客户端的固定选项。
var PermissionOptions = []map[string]any{
	{"optionId": "allow_once", "name": "Allow once", "kind": "allow_once"},
	{"optionId": "allow_always", "name": "Allow for this session", "kind": "allow_always"},
	{"optionId": "reject_once", "name": "Reject", "kind": "reject_once"},
}

// ToolPermissionRequest 是一次权限等待。
type ToolPermissionRequest struct {
	Client     ACPClient
	SessionID  string
	ToolName   string
	ToolArgs   any
	RequestID  string
	ToolCallID string
	Signal     context.Context
}

// RequestToolPermission 发送权限请求，并在客户端回答或失败时结算管理器。
// 不阻塞调用方：引擎的权限等待由 permissionManager 持有。
func RequestToolPermission(request ToolPermissionRequest) {
	go func() {
		toolCallID := request.ToolCallID
		if toolCallID == "" {
			toolCallID = request.RequestID
		}
		ctx := request.Signal
		if ctx == nil {
			ctx = context.Background()
		}
		params := map[string]any{
			"sessionId": request.SessionID,
			"toolCall": map[string]any{
				"toolCallId": toolCallID,
				"title":      ToolTitle(request.ToolName, request.ToolArgs),
				"name":       request.ToolName,
				"kind":       ToolKind(request.ToolName),
				"status":     "pending",
				"rawInput":   request.ToolArgs,
			},
			"options": PermissionOptions,
		}
		response, err := request.Client.Request(ctx, "session/request_permission", params)
		if err != nil {
			// 取消或失败的请求是拒绝，绝不当成默许批准。
			permissions.ToolPermissionManagerInstance.RejectRequest(request.RequestID, false)
			return
		}
		optionID := selectedOptionID(response)
		switch optionID {
		case "allow_always":
			permissions.ToolPermissionManagerInstance.ApproveRequest(request.RequestID, true)
		case "allow_once":
			permissions.ToolPermissionManagerInstance.ApproveRequest(request.RequestID, false)
		default:
			permissions.ToolPermissionManagerInstance.RejectRequest(request.RequestID, false)
		}
	}()
}

func selectedOptionID(response any) string {
	record, ok := response.(map[string]any)
	if !ok {
		return ""
	}
	outcome, ok := record["outcome"].(map[string]any)
	if !ok {
		return ""
	}
	if kind, _ := outcome["outcome"].(string); kind != "selected" {
		return ""
	}
	optionID, _ := outcome["optionId"].(string)
	return optionID
}
