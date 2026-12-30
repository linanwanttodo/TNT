// 服务基类：状态持有、初始化门面、生命周期事件与监听器管理。
// Go 无 EventEmitter，这里用轻量监听器表替代，保持事件名与 TS 一致。
//
// 来源：core/services/BaseService.ts
package services

import (
	"fmt"
	"os"
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

// ServiceWithDependencies 是有依赖声明的服务接口。
type ServiceWithDependencies interface {
	GetDependencies() []string
}

// HasDependencies 判断对象是否声明了 getDependencies。
func HasDependencies(service any) bool {
	if service == nil {
		return false
	}
	_, ok := service.(interface{ GetDependencies() []string })
	return ok
}

// BaseService 是所有服务共享的生命周期与事件基类。
type BaseService[T any] struct {
	serviceName   string
	currentState  T
	isInitialized bool
	stateMu       sync.RWMutex
	listenersMu   sync.Mutex
	listeners     map[string][]func(args ...any)
}

// InitBase 设置服务名与初始状态。
func (b *BaseService[T]) InitBase(serviceName string, initialState T) {
	b.serviceName = serviceName
	b.currentState = initialState
}

// ServiceName 返回服务名。
func (b *BaseService[T]) ServiceName() string { return b.serviceName }

// CurrentState 返回当前状态的浅拷贝值。
func (b *BaseService[T]) CurrentState() T {
	b.stateMu.RLock()
	defer b.stateMu.RUnlock()
	return b.currentState
}

// SetCurrentState 写入新状态并发出 stateChanged 事件。
func (b *BaseService[T]) SetCurrentState(next T) {
	b.stateMu.Lock()
	previous := b.currentState
	b.currentState = next
	b.stateMu.Unlock()
	if envNotProduction() {
		util.GetLogger().Debug(b.serviceName + " state updated")
	}
	b.Emit("stateChanged", next, previous)
}

// IsInitialized 返回是否初始化完成。
func (b *BaseService[T]) IsInitialized() bool {
	b.stateMu.RLock()
	defer b.stateMu.RUnlock()
	return b.isInitialized
}

// MarkInitialized 记录初始化完成状态。
func (b *BaseService[T]) MarkInitialized(value bool) {
	b.stateMu.Lock()
	b.isInitialized = value
	b.stateMu.Unlock()
}

func envNotProduction() bool {
	return getenv("NODE_ENV") != "production"
}

// RunInitialize 是 initialize() 的共享包装：记录日志、发事件、存状态并处理错误。
func (b *BaseService[T]) RunInitialize(doInitialize func() (T, error)) (T, error) {
	var zero T
	b.stateMu.RLock()
	wasInitialized := b.isInitialized
	b.stateMu.RUnlock()
	util.GetLogger().Debug("Initializing "+b.serviceName, map[string]any{"wasInitialized": wasInitialized})
	b.Emit("initializing")

	state, err := doInitialize()
	if err != nil {
		util.GetLogger().Debug("Failed to initialize "+b.serviceName+":", err)
		if b.ListenerCount("error") > 0 {
			b.Emit("error", err)
		}
		return zero, err
	}
	b.stateMu.Lock()
	b.currentState = state
	b.isInitialized = true
	b.stateMu.Unlock()
	util.GetLogger().Debug(b.serviceName+" initialized successfully", map[string]any{"isNowInitialized": true})
	b.Emit("initialized", state)
	return state, nil
}

// RunReload 是 reload() 的共享包装。
func (b *BaseService[T]) RunReload(initialize func() (T, error)) (T, error) {
	util.GetLogger().Debug("Reloading " + b.serviceName)
	b.MarkInitialized(false)
	return initialize()
}

// CleanupBase 清空监听器并标记未初始化。
func (b *BaseService[T]) CleanupBase() {
	util.GetLogger().Debug("Cleaning up " + b.serviceName)
	b.RemoveAllListeners()
	b.MarkInitialized(false)
}

// On 注册监听器。
func (b *BaseService[T]) On(event string, listener func(args ...any)) {
	b.listenersMu.Lock()
	defer b.listenersMu.Unlock()
	if b.listeners == nil {
		b.listeners = map[string][]func(args ...any){}
	}
	b.listeners[event] = append(b.listeners[event], listener)
}

// Once 注册一次性监听器。
func (b *BaseService[T]) Once(event string, listener func(args ...any)) {
	var wrapper func(args ...any)
	wrapper = func(args ...any) {
		b.Off(event, wrapper)
		listener(args...)
	}
	b.On(event, wrapper)
}

// Off 移除监听器。
func (b *BaseService[T]) Off(event string, listener func(args ...any)) {
	b.listenersMu.Lock()
	defer b.listenersMu.Unlock()
	entries := b.listeners[event]
	for i := len(entries) - 1; i >= 0; i-- {
		if fmt.Sprintf("%p", entries[i]) == fmt.Sprintf("%p", listener) {
			b.listeners[event] = append(entries[:i], entries[i+1:]...)
			return
		}
	}
}

// ListenerCount 返回某事件的监听器数量。
func (b *BaseService[T]) ListenerCount(event string) int {
	b.listenersMu.Lock()
	defer b.listenersMu.Unlock()
	return len(b.listeners[event])
}

// RemoveAllListeners 移除全部监听器。
func (b *BaseService[T]) RemoveAllListeners() {
	b.listenersMu.Lock()
	defer b.listenersMu.Unlock()
	b.listeners = nil
}

// Emit 触发事件。
func (b *BaseService[T]) Emit(event string, args ...any) {
	b.listenersMu.Lock()
	entries := append([]func(args ...any){}, b.listeners[event]...)
	b.listenersMu.Unlock()
	for _, listener := range entries {
		listener(args...)
	}
}

// NewEventEmitter 供不继承 BaseService 的服务复用监听器逻辑。
func getenv(key string) string {
	return os.Getenv(key)
}
