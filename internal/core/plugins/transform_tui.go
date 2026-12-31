// TUI 插件入口：插件通过 TransformSDK 注册自定义面板或斜杠命令，卸载时随句柄释放。
package plugins

import (
	"strings"
	"sync"
	"sync/atomic"
)

// TUIPanel 是插件注册的自定义面板。
type TUIPanel struct {
	Plugin      string
	Title       string
	Description string
	Render      func(width int) string
}

// TUICommand 是插件注册的自定义 TUI 命令，由斜杠分发执行。
type TUICommand struct {
	Plugin      string
	Name        string
	Description string
	Run         func(args []string) (string, error)
}

type registeredTUIPanel struct {
	id    uint64
	panel TUIPanel
}

type registeredTUICommand struct {
	id      uint64
	command TUICommand
}

var tuiEntrySeq atomic.Uint64

var pluginTUI = struct {
	mu       sync.RWMutex
	panels   []registeredTUIPanel
	commands []registeredTUICommand
}{}

// TUIPanel 注册一个自定义面板；返回只撤销本次注册的 dispose。
func (s *TransformSDK) TUIPanel(panel TUIPanel) func() {
	if panel.Title == "" || panel.Render == nil {
		return func() {}
	}
	if panel.Plugin == "" {
		panel.Plugin = s.plugin.Name
	}
	entry := registeredTUIPanel{id: tuiEntrySeq.Add(1), panel: panel}
	pluginTUI.mu.Lock()
	pluginTUI.panels = append(pluginTUI.panels, entry)
	pluginTUI.mu.Unlock()
	var once sync.Once
	return s.track(func() {
		once.Do(func() {
			pluginTUI.mu.Lock()
			defer pluginTUI.mu.Unlock()
			for i, candidate := range pluginTUI.panels {
				if candidate.id == entry.id {
					pluginTUI.panels = append(pluginTUI.panels[:i], pluginTUI.panels[i+1:]...)
					return
				}
			}
		})
	})
}

// TUICommand 注册一个自定义 TUI 命令；返回只撤销本次注册的 dispose。
func (s *TransformSDK) TUICommand(command TUICommand) func() {
	command.Name = strings.TrimSpace(command.Name)
	if command.Name == "" || command.Run == nil {
		return func() {}
	}
	if command.Plugin == "" {
		command.Plugin = s.plugin.Name
	}
	entry := registeredTUICommand{id: tuiEntrySeq.Add(1), command: command}
	pluginTUI.mu.Lock()
	pluginTUI.commands = append(pluginTUI.commands, entry)
	pluginTUI.mu.Unlock()
	var once sync.Once
	return s.track(func() {
		once.Do(func() {
			pluginTUI.mu.Lock()
			defer pluginTUI.mu.Unlock()
			for i, candidate := range pluginTUI.commands {
				if candidate.id == entry.id {
					pluginTUI.commands = append(pluginTUI.commands[:i], pluginTUI.commands[i+1:]...)
					return
				}
			}
		})
	})
}

// TUIPanels 返回当前已注册的插件面板。
func TUIPanels() []TUIPanel {
	pluginTUI.mu.RLock()
	defer pluginTUI.mu.RUnlock()
	panels := make([]TUIPanel, 0, len(pluginTUI.panels))
	for _, entry := range pluginTUI.panels {
		panels = append(panels, entry.panel)
	}
	return panels
}

// RenderTUIPanels 按注册顺序渲染全部插件面板，每个面板先输出标题行。
func RenderTUIPanels(width int) []string {
	rendered := make([]string, 0)
	for _, panel := range TUIPanels() {
		body := panel.Render(width)
		if body == "" {
			rendered = append(rendered, panel.Title)
			continue
		}
		rendered = append(rendered, panel.Title+"\n"+body)
	}
	return rendered
}

// TUICommands 返回当前已注册的插件 TUI 命令。
func TUICommands() []TUICommand {
	pluginTUI.mu.RLock()
	defer pluginTUI.mu.RUnlock()
	commands := make([]TUICommand, 0, len(pluginTUI.commands))
	for _, entry := range pluginTUI.commands {
		commands = append(commands, entry.command)
	}
	return commands
}

// FindTUICommand 按名查找插件 TUI 命令（大小写不敏感，忽略前导 `/`）。
func FindTUICommand(name string) (TUICommand, bool) {
	key := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "/"))
	if key == "" {
		return TUICommand{}, false
	}
	pluginTUI.mu.RLock()
	defer pluginTUI.mu.RUnlock()
	for _, entry := range pluginTUI.commands {
		if strings.ToLower(entry.command.Name) == key {
			return entry.command, true
		}
	}
	return TUICommand{}, false
}
