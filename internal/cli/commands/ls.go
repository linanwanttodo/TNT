// `tnt ls`：列出最近的聊天会话并允许选择继续。
//
// 来源：extensions/cli/src/commands/ls.ts
package commands

import (
	"encoding/json"
	"fmt"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ListSessionsOptions 是 listSessionsCommand 的参数。
type ListSessionsOptions struct {
	Format string
}

type listedSession struct {
	ID                 string `json:"id"`
	Timestamp          string `json:"timestamp"`
	WorkspaceDirectory string `json:"workspaceDirectory"`
	Title              string `json:"title"`
	FirstUserMessage   string `json:"firstUserMessage"`
	IsRemote           bool   `json:"isRemote"`
	RemoteID           string `json:"remoteId,omitempty"`
}

type listedSessionsDocument struct {
	Sessions []listedSession `json:"sessions"`
}

// listSessionsFn 是取会话列表的替换点（TS 测试 mock 了 core/session 模块）。
var listSessionsFn = session.ListSessions

// SelectSessionFn 是 TUI 会话选择器入口：返回选中的会话 id 与是否选中。
// 由 internal/cli/wire 注入 ui.RunSessionSelector；未注入时命令不做交互。
var SelectSessionFn func(sessions []session.ExtendedSessionMetadata) (sessionID string, selected bool)

// ListSessionsCommand 列出最近会话；JSON 模式直接输出，quiet 模式每行一个会话 id，
// 文本模式交给选择器。
func ListSessionsCommand(options ListSessionsOptions) error {
	if options.Format == "quiet" {
		for _, item := range listSessionsFn(0) {
			fmt.Println(item.SessionID)
		}
		return nil
	}
	if options.Format == "json" {
		sessions := listSessionsFn(0)
		document := listedSessionsDocument{Sessions: make([]listedSession, 0, len(sessions))}
		for _, item := range sessions {
			document.Sessions = append(document.Sessions, listedSession{
				ID:                 item.SessionID,
				Timestamp:          item.DateCreated,
				WorkspaceDirectory: item.WorkspaceDirectory,
				Title:              item.Title,
				FirstUserMessage:   item.FirstUserMessage,
				IsRemote:           item.IsRemote,
				RemoteID:           item.RemoteID,
			})
		}
		encoded, err := json.MarshalIndent(document, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
		return nil
	}

	// TUI 模式多取一些会话，界面按屏幕高度挑选。
	sessions := listSessionsFn(0)
	if len(sessions) == 0 {
		fmt.Println(i18n.T("session.empty", nil))
		return nil
	}
	if SelectSessionFn == nil {
		return nil
	}
	selectedID, selected := SelectSessionFn(sessions)
	if !selected || selectedID == "" {
		return nil
	}
	sessionHistory := session.LoadSessionByID(selectedID)
	if sessionHistory == nil {
		util.SessionLog.Error(i18n.T("ls.sessionLoadFailed", map[string]any{"session": selectedID}), nil)
		return nil
	}
	util.SessionLog.Info(i18n.T("ls.loadingSession", map[string]any{"session": selectedID}), nil)
	return Chat(nil, ChatOptions{Resume: true, Headless: false, SessionID: selectedID})
}
