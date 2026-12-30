// Exit 工具：以状态码 1 退出当前进程，表示失败或错误；退出前把 agent 标记为完成。
//
// 来源：core/tools/exit.ts
package tools

import (
	"github.com/linanwanttodo/TNT/internal/core/util"
	"github.com/linanwanttodo/TNT/internal/core/utils"
)

// ExitTool 是 Exit 工具定义。
var ExitTool = &Tool{
	Name:        "Exit",
	DisplayName: "Exit",
	Description: "Exit the current process with status code 1, indicating a failure or error",
	Parameters: ToolParametersSchema{
		Type:       "object",
		Properties: map[string]ParameterSchema{},
	},
	Readonly:      false,
	IsBuiltIn:     true,
	Interruptible: ToolInterruptibilityNever,
	Run: func(args map[string]any, runCtx *ToolRunContext) (ToolRunResult, error) {
		// 退出前把 agent 标记为完成；失败不阻塞退出。
		func() {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.GetLogger().Debug("Failed to update completion metadata (non-critical)", recovered)
				}
			}()
			utils.UpdateAgentMetadata(nil, true)
		}()

		utils.GracefulExit(1)
		return "", nil
	},
}
