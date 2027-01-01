// TUIChat 双模式测试辅助：同一用例分别以 local / remote 跑一遍。
//
// 来源：extensions/cli/test-utils/TUIChat.dualModeHelper.tsx
package test_utils

import (
	"sync"
	"testing"

	"github.com/linanwanttodo/TNT/internal/cli/ui"
)

// TestMode 是运行模式。
type TestMode string

const (
	TestModeLocal  TestMode = "local"
	TestModeRemote TestMode = "remote"
)

// RenderedTree 是一次渲染结果的替身（Go 无 ink-testing-library）。
type RenderedTree struct {
	mu     sync.Mutex
	model  *ui.AppRootModel
	frames []string
}

// WriteKey 写一次按键（Go 的 Bubble Tea 模型不接裸 stdin，保留空实现供接口使用）。
func (r *RenderedTree) WriteKey(string) {}

// LastFrame 返回最近一帧。
func (r *RenderedTree) LastFrame() (string, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.frames) == 0 {
		if r.model == nil {
			return "", false
		}
		return r.model.View().Content, true
	}
	return r.frames[len(r.frames)-1], true
}

// Rerender 用新 props 重建根模型并记录一帧。
func (r *RenderedTree) Rerender(props ui.AppRootProps) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.model = ui.NewAppRootModel(props)
	r.frames = append(r.frames, r.model.View().Content)
}

// Unmount 丢弃模型。
func (r *RenderedTree) Unmount() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.model = nil
}

var (
	mountedMu sync.Mutex
	mounted   []*RenderedTree
)

// unmountAll 卸载所有已挂载的树。
//
// AppRoot 挂载整个 TUI，内部每个组件都订阅共享服务容器；一个用例不卸载自己
// 的树，就会把这些 handler 留给同一 worker 的后续用例，几个文件就够占满
// 容器五十个 handler 的额度。
func unmountAll() {
	mountedMu.Lock()
	trees := append([]*RenderedTree{}, mounted...)
	mounted = nil
	mountedMu.Unlock()
	for _, tree := range trees {
		tree.Unmount()
	}
}

// RunBothModes 在 local 与 remote 两种模式下各跑一遍用例。
// 名字不是 Test 前缀：Go 要求 _test.go 里 TestXxx 只能是标准测试签名。
func RunBothModes(t *testing.T, name string, testFn func(t *testing.T, mode TestMode)) {
	for _, mode := range []TestMode{TestModeLocal, TestModeRemote} {
		suffix := "LOCAL MODE"
		if mode == TestModeRemote {
			suffix = "REMOTE MODE"
		}
		t.Run(name+" ["+suffix+"]", func(t *testing.T) {
			context := CreateUITestContext(UITestContextOptions{
				AllServicesReady: true,
				ServiceState:     "ready",
			})
			defer func() {
				unmountAll()
				context.Cleanup()
			}()
			if mode == TestModeLocal {
				t.Run("works in local mode", func(t *testing.T) { testFn(t, mode) })
			} else {
				t.Run("works in remote mode", func(t *testing.T) { testFn(t, mode) })
			}
		})
	}
}

// RenderInMode 按指定模式渲染 TUIChat。
func RenderInMode(mode TestMode, props ui.AppRootProps) *RenderedTree {
	if mode == TestModeRemote && props.RemoteURL == "" {
		props.RemoteURL = "http://localhost:3000"
	}
	tree := &RenderedTree{model: ui.NewAppRootModel(props)}
	tree.frames = []string{tree.model.View().Content}
	mountedMu.Lock()
	mounted = append(mounted, tree)
	mountedMu.Unlock()
	return tree
}

// RunSingleMode 只在一个模式下跑用例。
func RunSingleMode(t *testing.T, name string, mode TestMode, testFn func(t *testing.T)) {
	suffix := "LOCAL MODE ONLY"
	if mode == TestModeRemote {
		suffix = "REMOTE MODE ONLY"
	}
	t.Run(name+" ["+suffix+"]", func(t *testing.T) {
		context := CreateUITestContext(UITestContextOptions{
			AllServicesReady: true,
			ServiceState:     "ready",
		})
		defer func() {
			unmountAll()
			context.Cleanup()
		}()
		t.Run("works in "+string(mode)+" mode", testFn)
	})
}
