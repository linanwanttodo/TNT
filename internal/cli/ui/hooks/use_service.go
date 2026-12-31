// 响应式服务消费：订阅容器事件并维护加载/错误状态。TS 版是 React hook；
// Go 版是带锁的状态对象，调用方通过 Result/State 读取，改变时由监听回调通知宿主。
//
// 来源：extensions/cli/src/ui/hooks/useService.ts
package hooks

import (
	"sync"
	"time"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

// ServiceHook 是单个服务的响应式状态（对应 useService 的返回值 + reload）。
type ServiceHook[T any] struct {
	mu          sync.RWMutex
	container   *coreservices.ServiceContainer
	serviceName string
	result      coreservices.ServiceResult[T]
	unsubs      []func()
	onChange    func(coreservices.ServiceResult[T])
}

func convertServiceResult[T any](raw coreservices.ServiceResult[any]) coreservices.ServiceResult[T] {
	out := coreservices.ServiceResult[T]{
		State:       raw.State,
		Error:       raw.Error,
		LastUpdated: raw.LastUpdated,
	}
	if raw.Value != nil {
		if value, ok := raw.Value.(T); ok {
			out.Value = value
		}
	}
	return out
}

func serviceHookTime() *time.Time {
	now := time.Now()
	return &now
}

func (h *ServiceHook[T]) setResult(next coreservices.ServiceResult[T]) {
	h.mu.Lock()
	h.result = next
	cb := h.onChange
	snapshot := h.result
	h.mu.Unlock()
	if cb != nil {
		cb(snapshot)
	}
}

func (h *ServiceHook[T]) update(mutate func(coreservices.ServiceResult[T]) coreservices.ServiceResult[T]) {
	h.mu.Lock()
	next := mutate(h.result)
	h.result = next
	cb := h.onChange
	snapshot := next
	h.mu.Unlock()
	if cb != nil {
		cb(snapshot)
	}
}

// UseService 创建某个服务的状态订阅对象；container 为 nil 时使用进程级单例。
func UseService[T any](container *coreservices.ServiceContainer, serviceName string, onChange ...func(coreservices.ServiceResult[T])) *ServiceHook[T] {
	if container == nil {
		container = coreservices.ServiceContainerInstance
	}
	hook := &ServiceHook[T]{container: container, serviceName: serviceName}
	if len(onChange) > 0 {
		hook.onChange = onChange[0]
	}
	initial := convertServiceResult[T](container.GetSync(serviceName))
	hook.result = initial

	// 空闲则自动加载；错误由容器记录并触发 error 事件。
	if initial.State == coreservices.ServiceStateIdle {
		go func() { _, _ = container.Load(serviceName) }()
	}

	onLoading := func(args ...any) {
		hook.update(func(prev coreservices.ServiceResult[T]) coreservices.ServiceResult[T] {
			prev.State = coreservices.ServiceStateLoading
			prev.Error = nil
			return prev
		})
	}
	onReady := func(args ...any) {
		var value T
		if len(args) > 0 && args[0] != nil {
			if typed, ok := args[0].(T); ok {
				value = typed
			}
		}
		hook.setResult(coreservices.ServiceResult[T]{
			Value:       value,
			State:       coreservices.ServiceStateReady,
			Error:       nil,
			LastUpdated: serviceHookTime(),
		})
	}
	onError := func(args ...any) {
		var err error
		if len(args) > 0 {
			if typed, ok := args[0].(error); ok {
				err = typed
			}
		}
		hook.update(func(prev coreservices.ServiceResult[T]) coreservices.ServiceResult[T] {
			prev.State = coreservices.ServiceStateError
			prev.Error = err
			prev.LastUpdated = serviceHookTime()
			return prev
		})
	}
	onChanged := func(args ...any) {
		var value T
		if len(args) > 0 && args[0] != nil {
			if typed, ok := args[0].(T); ok {
				value = typed
			}
		}
		hook.update(func(prev coreservices.ServiceResult[T]) coreservices.ServiceResult[T] {
			prev.Value = value
			prev.Error = nil
			prev.LastUpdated = serviceHookTime()
			return prev
		})
	}

	container.On(serviceName+":loading", onLoading)
	container.On(serviceName+":ready", onReady)
	container.On(serviceName+":error", onError)
	container.On(serviceName+":changed", onChanged)
	hook.unsubs = append(hook.unsubs,
		func() {
			container.Off(serviceName+":loading", onLoading)
			container.Off(serviceName+":ready", onReady)
			container.Off(serviceName+":error", onError)
			container.Off(serviceName+":changed", onChanged)
		},
	)
	return hook
}

// Result 返回当前服务结果。
func (h *ServiceHook[T]) Result() coreservices.ServiceResult[T] {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.result
}

// Reload 重载服务（对应 hook 返回的 reload）。
func (h *ServiceHook[T]) Reload() error {
	_, err := h.container.Reload(h.serviceName)
	return err
}

// Close 退订全部事件（对应组件卸载清理）。
func (h *ServiceHook[T]) Close() {
	for _, unsub := range h.unsubs {
		unsub()
	}
	h.unsubs = nil
}

// ServicesHookState 是 useServices 的聚合状态。
type ServicesHookState struct {
	Error    error
	Services map[string]any
	Loading  bool
	AllReady bool
}

// ServicesHook 订阅多个服务并把状态聚合给宿主。
type ServicesHook struct {
	mu           sync.RWMutex
	container    *coreservices.ServiceContainer
	serviceNames []string
	services     map[string]any
	loading      bool
	err          error
	unsubs       []func()
	onChange     func(ServicesHookState)
}

// UseServices 创建多服务订阅对象；container 为 nil 时使用进程级单例。
func UseServices(container *coreservices.ServiceContainer, serviceNames []string, onChange ...func(ServicesHookState)) *ServicesHook {
	if container == nil {
		container = coreservices.ServiceContainerInstance
	}
	hook := &ServicesHook{
		container:    container,
		serviceNames: append([]string(nil), serviceNames...),
		loading:      true,
		services:     map[string]any{},
	}
	if len(onChange) > 0 {
		hook.onChange = onChange[0]
	}
	hook.services = hook.collect().services

	for _, rawName := range hook.serviceNames {
		name := rawName
		onAnyChange := func(args ...any) {
			state := hook.collect()
			hook.mu.Lock()
			hook.loading = state.hasLoading
			hook.err = state.hasError
			hook.services = state.services
			cb := hook.onChange
			snapshot := ServicesHookState{
				Services: appendServicesMap(state.services),
				Loading:  state.hasLoading,
				Error:    state.hasError,
				AllReady: hook.allReadyLocked(),
			}
			hook.mu.Unlock()
			if cb != nil {
				cb(snapshot)
			}
		}

		container.On(name+":loading", onAnyChange)
		container.On(name+":ready", onAnyChange)
		container.On(name+":error", onAnyChange)
		container.On(name+":changed", onAnyChange)
		hook.unsubs = append(hook.unsubs, func() {
			container.Off(name+":loading", onAnyChange)
			container.Off(name+":ready", onAnyChange)
			container.Off(name+":error", onAnyChange)
			container.Off(name+":changed", onAnyChange)
		})
	}
	return hook
}

type collectedServices struct {
	hasLoading bool
	hasError   error
	services   map[string]any
}

func (h *ServicesHook) collect() collectedServices {
	out := collectedServices{services: map[string]any{}}
	for _, name := range h.serviceNames {
		result := h.container.GetSync(name)
		switch result.State {
		case coreservices.ServiceStateLoading:
			out.hasLoading = true
		case coreservices.ServiceStateError:
			out.hasError = result.Error
		case coreservices.ServiceStateIdle:
			go func(target string) { _, _ = h.container.Load(target) }(name)
		case coreservices.ServiceStateReady:
			if result.Value != nil {
				out.services[name] = result.Value
			}
		}
	}
	return out
}

func appendServicesMap(source map[string]any) map[string]any {
	out := make(map[string]any, len(source))
	for k, v := range source {
		out[k] = v
	}
	return out
}

func (h *ServicesHook) allReadyLocked() bool {
	for _, name := range h.serviceNames {
		if !h.container.IsReady(name) {
			return false
		}
	}
	return true
}

// State 返回聚合状态快照。
func (h *ServicesHook) State() ServicesHookState {
	h.mu.RLock()
	services := appendServicesMap(h.services)
	loading := h.loading
	err := h.err
	h.mu.RUnlock()
	return ServicesHookState{
		Services: services,
		Loading:  loading,
		Error:    err,
		AllReady: h.AllReady(),
	}
}

// AllReady 报告全部服务是否已就绪。
func (h *ServicesHook) AllReady() bool {
	for _, name := range h.serviceNames {
		if !h.container.IsReady(name) {
			return false
		}
	}
	return true
}

// Close 退订全部服务事件。
func (h *ServicesHook) Close() {
	for _, unsub := range h.unsubs {
		unsub()
	}
	h.unsubs = nil
}
