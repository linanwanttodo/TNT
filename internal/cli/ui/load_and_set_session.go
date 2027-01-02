// 加载并切换当前会话的辅助函数。
//
// TS 版通过动态 import 延迟取 session 模块（避免循环依赖）；Go 侧直接调用
// internal/core/session，同时用回调把结果交还给调用方的状态。
//
// 来源：extensions/cli/src/ui/loadAndSetSession.ts
package ui

import (
	"fmt"
	"os"

	"github.com/linanwanttodo/TNT/internal/core"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// LoadAndSetSession 关闭当前屏幕，加载指定会话并把它设为当前会话，
// 然后更新调用方持有的历史、展示会话与欢迎语状态。
func LoadAndSetSession(
	sessionID string,
	closeCurrentScreen func(),
	setChatHistory func(history any),
	setShowIntroMessage func(show bool),
	setDisplayedSession func(session *core.Session),
) {
	defer func() {
		if recovered := recover(); recovered != nil {
			fmt.Fprintln(os.Stderr, i18n.T("chat.sessionLoadFailed", nil), recovered)
		}
	}()

	// Close the session selector
	closeCurrentScreen()

	// Load the session and move the session manager onto it, so later saves
	// append to the conversation on screen.
	loaded := session.SelectSession(sessionID)
	if loaded == nil {
		util.Logger.Error(i18n.T("ui.sessionLoadFailed", map[string]any{"session": sessionID}))
		return
	}

	// Set the chat history from the session
	setChatHistory(loaded.History)

	// Track which session is on screen so a delegated transcript can be
	// labelled and made read-only.
	setDisplayedSession(loaded)

	// Clear the intro message since we're now showing a resumed session
	setShowIntroMessage(false)
}
