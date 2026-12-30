// ReportFailure 工具：报告任务因不可恢复错误失败，并上报平台控制面。
// 来源：core/tools/reportFailure.ts
package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// reportFailureTool 是 ReportFailure 工具。
var reportFailureTool = Tool{
	Name:        "ReportFailure",
	DisplayName: "Report Failure",
	Description: "Report that the task has failed due to an unrecoverable error. Include a succinct explanation for the user.",
	Parameters: ToolParametersSchema{
		Type:     "object",
		Required: []string{"errorMessage"},
		Properties: map[string]ParameterSchema{
			"errorMessage": {
				Type:        "string",
				Description: "Explain what went wrong and why you cannot continue.",
			},
		},
	},
	Readonly:      true,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		ctx := context.Background()
		if runCtx != nil && runCtx.Signal != nil {
			ctx = runCtx.Signal
		}
		errorMessage, _ := args["errorMessage"].(string)
		trimmedMessage := strings.TrimSpace(errorMessage)
		if trimmedMessage == "" {
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, "errorMessage is required to report a failure.")
		}

		agentID := utils.GetAgentIDFromArgs()
		if agentID == "" {
			msg := "Agent ID is required. Please use the --id flag with tnt serve."
			util.SessionLog.Error(msg, nil)
			return nil, util.NewTntError(util.TntErrorReasonUnspecified, msg)
		}

		if _, err := utils.Post[any](ctx, "agents/"+agentID+"/status", map[string]any{
			"status":       "FAILED",
			"errorMessage": trimmedMessage,
		}, nil); err != nil {
			var tntErr *util.TntError
			if errors.As(err, &tntErr) {
				return nil, tntErr
			}
			var authErr *utils.AuthenticationRequiredError
			if errors.As(err, &authErr) {
				util.SessionLog.Error(authErr.Message, nil)
				return nil, errors.New(i18n.T("tools.authRequired", nil))
			}
			var apiErr *utils.ApiRequestError
			if errors.As(err, &apiErr) {
				detail := apiErr.Response
				if detail == "" {
					detail = apiErr.StatusText
				}
				return nil, errors.New(i18n.T("tools.reportFailureStatus", map[string]any{
					"status": apiErr.Status,
					"detail": detail,
				}))
			}
			util.SessionLog.Error(fmt.Sprintf("Error reporting failure: %s", err.Error()), nil)
			return nil, errors.New(i18n.T("tools.reportFailure", map[string]any{"message": err.Error()}))
		}

		// 失败后把 agent 标记为完成（非关键，失败只记调试日志）。
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.SessionLog.Debug("Failed to update completion metadata (non-critical)", map[string]any{"error": fmt.Sprint(recovered)})
				}
			}()
			utils.UpdateAgentMetadata(nil, true)
			util.SessionLog.Debug("Marked agent as complete due to failure")
		}()

		util.SessionLog.Info(fmt.Sprintf("Failure reported: %s", trimmedMessage))
		return "Failure reported to user.", nil
	},
}
