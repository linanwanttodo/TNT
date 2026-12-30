// 文件用途：Status 工具：把任务当前状态（PLANNING/WORKING/DONE/BLOCKED 等）上报到平台 API，
// DONE/FAILED 时顺带把 agent 标记为完成（非关键，失败只记日志）。
//
// 来源：core/tools/status.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/util"
	coreutils "github.com/linanwanttodo/TNT/internal/core/utils"
)

func getAgentIDFromArgs() string {
	return coreutils.GetAgentIDFromArgs()
}

// statusTool 是 Status 工具定义。
var statusTool = &Tool{
	Name:        "Status",
	DisplayName: "Status",
	Description: `Set the current status of your task for the user to see

The default available statuses are:
- PLANNING: You are creating a plan before beginning implementation
- WORKING: The task is in progress
- DONE: The task is complete
- BLOCKED: You need further information from the user in order to proceed

However, if the user explicitly specifies in their prompt to use one or more different statuses, you can use those as well.

You should use this tool to notify the user whenever the state of your work changes. By default, the status is assumed to be "PLANNING" prior to you setting a different status.`,
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"status"},
		Properties: map[string]ParameterSchema{
			"status": {
				Type:        "string",
				Description: "The status value to set",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runContext *ToolRunContext) (ToolRunResult, error) {
		status, _ := args["status"].(string)
		logger := util.GetLogger()

		agentID := getAgentIDFromArgs()
		if agentID == "" {
			errorMessage := "Agent ID is required. Please use the --id flag with tnt serve."
			logger.Error(errorMessage)
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, errorMessage)
		}

		_, err := coreutils.Post[any](context.Background(), "agents/"+agentID+"/status", map[string]any{"status": status}, nil)
		if err != nil {
			var tntErr *util.TntError
			if errors.As(err, &tntErr) {
				return nil, tntErr
			}
			var authErr *coreutils.AuthenticationRequiredError
			if errors.As(err, &authErr) {
				logger.Error(authErr.Error())
				return nil, errors.New(toolText("tools.authRequired", "Error: Authentication required", nil))
			}
			var apiErr *coreutils.ApiRequestError
			if errors.As(err, &apiErr) {
				detail := apiErr.Response
				if detail == "" {
					detail = apiErr.StatusText
				}
				params := map[string]any{"status": apiErr.Status, "detail": detail}
				return nil, errors.New(toolText("tools.setStatusFailedStatus", "Error setting status: {status} {detail}", params))
			}
			errorMessage := err.Error()
			logger.Error("Error setting status: " + errorMessage)
			return nil, errors.New(toolText("tools.setStatusFailed", "Error setting status: {message}", map[string]any{"message": errorMessage}))
		}

		logger.Info(fmt.Sprintf("Status: %s", status))

		// DONE/FAILED 时把 agent 标记为完成（非关键：失败只记日志，不影响状态上报结果）。
		normalized := strings.ToUpper(status)
		if normalized == "DONE" || normalized == "FAILED" {
			coreutils.UpdateAgentMetadata(nil, true)
			logger.Debug(fmt.Sprintf("Marked agent as complete due to status: %s", status))
		}

		return fmt.Sprintf("Status set: %s", status), nil
	},
}

// StatusTool 导出 Status 工具（对应 TS 的 statusTool）。
var StatusTool = statusTool
