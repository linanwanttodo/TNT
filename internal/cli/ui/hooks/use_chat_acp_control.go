// 内置 ACP 控制端接线：TUI 启动即监听本机控制 socket，把当前会话暴露给外部
// ACP 客户端（手机端远程会话表、编辑器），提示词送进同一个 HandleUserMessage 回合流程。
package hooks

import (
	"os"
	"strings"

	acp "github.com/linanwanttodo/TNT/internal/cli/acp"
	coreSession "github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// setupACPControl 启动内置 ACP 控制端；TNT_ACP_CONTROL=0/false/off 时关闭。返回清理函数。
func setupACPControl(controller *ChatController) func() {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("TNT_ACP_CONTROL"))) {
	case "0", "false", "off":
		return func() {}
	}
	host, err := acp.StartControlHost(acp.LiveControlSource{
		Session: func() acp.ControlSession {
			id := coreSession.GetCurrentSessionID()
			if id == "" {
				return acp.ControlSession{}
			}
			current := coreSession.GetCurrentSession()
			cwd := current.WorkspaceDirectory
			if cwd == "" {
				cwd, _ = os.Getwd()
			}
			return acp.ControlSession{
				SessionID: id,
				Title:     current.Title,
				CWD:       cwd,
				Kind:      "live",
			}
		},
		Cancel: func() { controller.HandleInterrupt() },
	})
	if err != nil {
		util.Logger.Debug("acp control host unavailable", map[string]any{"error": err.Error()})
		return func() {}
	}
	return func() { host.Close() }
}
