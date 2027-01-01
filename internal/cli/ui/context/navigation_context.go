// 界面导航状态：同一时刻只有一个屏幕处于活动状态。
// TS 版用 React reducer + context；Go 版用带订阅的状态容器实现同一套状态转换。
//
// 来源：extensions/cli/src/ui/context/NavigationContext.tsx
package context

import "sync"

// NavigationScreen 是可切换的界面 id，与 TS 联合类型一一对应。
type NavigationScreen string

const (
	ScreenChat      NavigationScreen = "chat"
	ScreenModel     NavigationScreen = "model"
	ScreenThinking  NavigationScreen = "thinking"
	ScreenAddModel  NavigationScreen = "addModel"
	ScreenMCP       NavigationScreen = "mcp"
	ScreenMCPMarket NavigationScreen = "mcpMarket"
	ScreenPlugins   NavigationScreen = "plugins"
	ScreenSkills    NavigationScreen = "skills"
	ScreenSession   NavigationScreen = "session"
	ScreenSubagents NavigationScreen = "subagents"
	ScreenTree      NavigationScreen = "tree"
	ScreenDiff      NavigationScreen = "diff"
	ScreenUpdate    NavigationScreen = "update"
	ScreenEdit      NavigationScreen = "edit"
	ScreenJobs      NavigationScreen = "jobs"
	ScreenTaskBoard NavigationScreen = "taskBoard"
	ScreenTeamTasks NavigationScreen = "teamTasks"
	ScreenExport    NavigationScreen = "export"
	ScreenTheme     NavigationScreen = "theme"
	ScreenConfig    NavigationScreen = "config"
	ScreenPalette   NavigationScreen = "palette"
	ScreenUsage     NavigationScreen = "usage"
)

// NavigationState 是当前导航状态。
type NavigationState struct {
	CurrentScreen NavigationScreen
	ScreenData    any
}

// Navigation 持有导航状态与订阅者（对应 NavigationContext + Provider）。
type Navigation struct {
	mu      sync.RWMutex
	nextSub int
	state   NavigationState
	subs    map[int]func()
}

// NewNavigation 创建初始处于 chat 屏幕的导航状态。
func NewNavigation() *Navigation {
	return &Navigation{
		state: NavigationState{CurrentScreen: ScreenChat, ScreenData: nil},
		subs:  map[int]func(){},
	}
}

func (n *Navigation) emit() {
	n.mu.RLock()
	listeners := make([]func(), 0, len(n.subs))
	for _, l := range n.subs {
		listeners = append(listeners, l)
	}
	n.mu.RUnlock()
	for _, l := range listeners {
		l()
	}
}

func (n *Navigation) update(next NavigationState) {
	n.mu.Lock()
	n.state = next
	n.mu.Unlock()
	n.emit()
}

// NavigateTo 切换到指定屏幕；data 省略时清空 screenData。
func (n *Navigation) NavigateTo(screen NavigationScreen, data ...any) {
	var value any
	if len(data) > 0 {
		value = data[0]
	}
	n.update(NavigationState{CurrentScreen: screen, ScreenData: value})
}

// CloseCurrentScreen 回到 chat 并清空 screenData。
func (n *Navigation) CloseCurrentScreen() {
	n.update(NavigationState{CurrentScreen: ScreenChat, ScreenData: nil})
}

// State 返回当前状态快照。
func (n *Navigation) State() NavigationState {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.state
}

// IsScreenActive 报告指定屏幕是否处于活动状态。
func (n *Navigation) IsScreenActive(screen NavigationScreen) bool {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.state.CurrentScreen == screen
}

// Subscribe 订阅状态变化，返回取消订阅函数。
func (n *Navigation) Subscribe(listener func()) func() {
	n.mu.Lock()
	n.nextSub++
	id := n.nextSub
	n.subs[id] = listener
	n.mu.Unlock()
	return func() {
		n.mu.Lock()
		delete(n.subs, id)
		n.mu.Unlock()
	}
}
