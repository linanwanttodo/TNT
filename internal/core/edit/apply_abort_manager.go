// Apply 中止管理器：按 id 复用取消句柄，支持单个中止与全部清空。
//
// 来源：core/edit/applyAbortManager.ts
package edit

import (
	"context"
	"sync"
)

// AbortController 是 TS AbortController 的 Go 对应物：持有可取消的 context。
type AbortController struct {
	mu      sync.Mutex
	ctx     context.Context
	cancel  context.CancelFunc
	aborted bool
}

// NewAbortController 创建一个新的取消句柄。
func NewAbortController() *AbortController {
	ctx, cancel := context.WithCancel(context.Background())
	return &AbortController{ctx: ctx, cancel: cancel}
}

// Signal 返回将被 Abort 取消的 context（对应 TS 的 controller.signal）。
func (a *AbortController) Signal() context.Context {
	return a.ctx
}

// Aborted 报告是否已取消。
func (a *AbortController) Aborted() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.aborted
}

// Abort 取消该句柄。
func (a *AbortController) Abort() {
	a.mu.Lock()
	if !a.aborted {
		a.aborted = true
		a.cancel()
	}
	a.mu.Unlock()
}

// ApplyAbortManager 是单例管理器。
type ApplyAbortManager struct {
	mu          sync.Mutex
	controllers map[string]*AbortController
}

var (
	applyAbortManagerInst *ApplyAbortManager
	applyAbortManagerOnce sync.Once
)

// GetApplyAbortManagerInstance 返回单例。
func GetApplyAbortManagerInstance() *ApplyAbortManager {
	applyAbortManagerOnce.Do(func() {
		applyAbortManagerInst = &ApplyAbortManager{
			controllers: map[string]*AbortController{},
		}
	})
	return applyAbortManagerInst
}

// Get 获取（或创建）id 对应的控制器。
func (m *ApplyAbortManager) Get(id string) *AbortController {
	m.mu.Lock()
	defer m.mu.Unlock()
	controller, ok := m.controllers[id]
	if !ok {
		controller = NewAbortController()
		m.controllers[id] = controller
	}
	return controller
}

// Abort 中止并移除 id 对应的控制器。
func (m *ApplyAbortManager) Abort(id string) {
	m.mu.Lock()
	controller, ok := m.controllers[id]
	if ok {
		delete(m.controllers, id)
	}
	m.mu.Unlock()
	if ok {
		controller.Abort()
	}
}

// Clear 中止并移除所有控制器。
func (m *ApplyAbortManager) Clear() {
	m.mu.Lock()
	controllers := m.controllers
	m.controllers = map[string]*AbortController{}
	m.mu.Unlock()
	for _, controller := range controllers {
		controller.Abort()
	}
}
