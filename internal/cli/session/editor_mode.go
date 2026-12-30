// 输入模式（composer 是否响应 vim 键）的会话级外部状态：默认值来自持久化设置，
// 同一进程内由 /vim 命令与 composer 通过订阅保持同步。
//
// 来源：extensions/cli/src/session/editorMode.ts
package session

import (
	"strings"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/settings"
)

// EditorMode 是输入模式："default" 或 "vim"。
type EditorMode string

const (
	EditorModeDefault EditorMode = "default"
	EditorModeVim     EditorMode = "vim"
)

const settingsKeyEditorMode = "editorMode"

var (
	editorModeMu     sync.Mutex
	editorMode       *EditorMode
	editorModeListen = map[int]func(){}
	editorModeNextID int
)

// ParseEditorMode 解析 `/vim` 参数或持久化设置；未知值返回空串（对应 undefined）。
func ParseEditorMode(value string) EditorMode {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch normalized {
	case "vim":
		return EditorModeVim
	case "default", "off":
		return EditorModeDefault
	}
	return ""
}

func editorModeListenersLocked() []func() {
	listeners := make([]func(), 0, len(editorModeListen))
	for _, listener := range editorModeListen {
		listeners = append(listeners, listener)
	}
	return listeners
}

// SubscribeEditorMode 订阅模式变化，返回取消订阅函数。
func SubscribeEditorMode(listener func()) func() {
	editorModeMu.Lock()
	editorModeNextID++
	id := editorModeNextID
	editorModeListen[id] = listener
	editorModeMu.Unlock()
	return func() {
		editorModeMu.Lock()
		delete(editorModeListen, id)
		editorModeMu.Unlock()
	}
}

// GetEditorMode 返回当前生效的模式；首次读取时读取持久化设置，默认 default。
func GetEditorMode() EditorMode {
	editorModeMu.Lock()
	defer editorModeMu.Unlock()
	if editorMode == nil {
		persisted, ok := settings.ReadSettingsString(settingsKeyEditorMode, "", "")
		parsed := EditorMode("")
		if ok && persisted != "" {
			parsed = ParseEditorMode(persisted)
		}
		if parsed == "" {
			parsed = EditorModeDefault
		}
		editorMode = &parsed
	}
	return *editorMode
}

// IsVimEnabled 报告是否处于 vim 模式。
func IsVimEnabled() bool {
	return GetEditorMode() == EditorModeVim
}

// SetEditorMode 设置模式并通知订阅者。
func SetEditorMode(next EditorMode) {
	editorModeMu.Lock()
	editorMode = &next
	listeners := editorModeListenersLocked()
	editorModeMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}

// ResetEditorModeForTests 清除内存中的值，让下一次读取重新回到设置。
func ResetEditorModeForTests() {
	editorModeMu.Lock()
	editorMode = nil
	listeners := editorModeListenersLocked()
	editorModeMu.Unlock()
	for _, listener := range listeners {
		listener()
	}
}
