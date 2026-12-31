// 中心服务容器：管理服务生命周期、依赖加载与重载，按 realm 作用域提供
// 可见的事件订阅与结果存储。
//
// 来源：core/services/ServiceContainer.ts
package services

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/realm"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

type serviceListener func(args ...any)

type scopedListenerRegistration struct {
	event   string
	realm   realm.RealmID
	wrapper serviceListener
}

// ServiceContainer 是服务生命周期与事件中心。
type ServiceContainer struct {
	mu                 sync.Mutex
	services           map[string]ServiceResult[any]
	factories          map[string]func() (any, error)
	dependencies       map[string][]string
	scopedFactories    map[realm.RealmID]map[string]func() (any, error)
	scopedDependencies map[realm.RealmID]map[string][]string
	scopedListeners    map[uintptr][]scopedListenerRegistration
	listenersMu        sync.Mutex
	listeners          map[string][]serviceListener
	loadingWaiters     map[string][]chan ServiceResult[any]
}

// NewServiceContainer 创建服务容器。
func NewServiceContainer() *ServiceContainer {
	return &ServiceContainer{
		services:           map[string]ServiceResult[any]{},
		factories:          map[string]func() (any, error){},
		dependencies:       map[string][]string{},
		scopedFactories:    map[realm.RealmID]map[string]func() (any, error){},
		scopedDependencies: map[realm.RealmID]map[string][]string{},
		scopedListeners:    map[uintptr][]scopedListenerRegistration{},
		listeners:          map[string][]serviceListener{},
		loadingWaiters:     map[string][]chan ServiceResult[any]{},
	}
}

// ServiceContainerInstance 是全局单例。
var ServiceContainerInstance = NewServiceContainer()

func currentRealm() realm.RealmID {
	return realm.CurrentRealmID(context.Background())
}

// On 注册按 realm 可见性过滤的监听器。
func (c *ServiceContainer) On(event string, listener serviceListener) {
	realmID := currentRealm()
	wrapper := func(args ...any) {
		if !realm.RealmTreeSingleton.VisibleFrom(currentRealm(), realmID) {
			return
		}
		listener(args...)
	}
	key := listenerKey(listener)
	c.listenersMu.Lock()
	c.scopedListeners[key] = append(c.scopedListeners[key], scopedListenerRegistration{event: event, realm: realmID, wrapper: wrapper})
	c.listeners[event] = append(c.listeners[event], wrapper)
	c.listenersMu.Unlock()
}

// Once 注册一次性按 realm 过滤的监听器。
func (c *ServiceContainer) Once(event string, listener serviceListener) {
	var wrapper serviceListener
	wrapper = func(args ...any) {
		c.Off(event, wrapper)
		listener(args...)
	}
	c.On(event, wrapper)
}

// Off 移除监听器。
func (c *ServiceContainer) Off(event string, listener serviceListener) {
	c.listenersMu.Lock()
	defer c.listenersMu.Unlock()
	entries := c.listeners[event]
	for i := len(entries) - 1; i >= 0; i-- {
		if listenerKey(entries[i]) == listenerKey(listener) {
			c.listeners[event] = append(entries[:i], entries[i+1:]...)
			return
		}
	}
}

// RemoveListener 是 Off 的别名。
func (c *ServiceContainer) RemoveListener(event string, listener serviceListener) {
	c.Off(event, listener)
}

func (c *ServiceContainer) emit(event string, args ...any) {
	c.listenersMu.Lock()
	entries := append([]serviceListener{}, c.listeners[event]...)
	c.listenersMu.Unlock()
	for _, listener := range entries {
		listener(args...)
	}
}

func listenerKey(listener serviceListener) uintptr {
	return funcPointer(listener)
}

func funcPointer(fn any) uintptr {
	return reflect.ValueOf(fn).Pointer()
}

// Register 注册服务工厂与依赖。
func (c *ServiceContainer) Register(serviceName string, factory func() (any, error), deps []string) {
	realmID := currentRealm()
	c.mu.Lock()
	if realmID == realm.RootRealm {
		c.factories[serviceName] = factory
		c.dependencies[serviceName] = deps
		if _, ok := c.services[serviceName]; !ok {
			c.services[serviceName] = ServiceResult[any]{Value: nil, State: ServiceStateIdle}
		}
	} else {
		if c.scopedFactories[realmID] == nil {
			c.scopedFactories[realmID] = map[string]func() (any, error){}
		}
		if c.scopedDependencies[realmID] == nil {
			c.scopedDependencies[realmID] = map[string][]string{}
		}
		c.scopedFactories[realmID][serviceName] = factory
		c.scopedDependencies[realmID][serviceName] = deps
	}
	c.mu.Unlock()
	util.GetLogger().Debug("Registered service: "+serviceName, map[string]any{"dependencies": deps})
}

// RegisterValue 立即写入服务值。
func (c *ServiceContainer) RegisterValue(serviceName string, value any) {
	c.setServiceValue(serviceName, value)
	util.GetLogger().Debug("Registered service with immediate value: " + serviceName)
}

// Has 判断服务是否已注册工厂或值。
func (c *ServiceContainer) Has(serviceName string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.findResultLocked(serviceName); ok {
		return true
	}
	if _, ok := c.scopedFactories[currentRealm()][serviceName]; ok {
		return true
	}
	_, ok := c.factories[serviceName]
	return ok
}

// GetSync 同步读取服务结果；不存在时返回 error 结果。
func (c *ServiceContainer) GetSync(serviceName string) ServiceResult[any] {
	c.mu.Lock()
	if result, ok := c.findResultLocked(serviceName); ok {
		c.mu.Unlock()
		return result
	}
	if _, ok := c.scopedFactories[currentRealm()][serviceName]; ok {
		c.mu.Unlock()
		return ServiceResult[any]{Value: nil, State: ServiceStateIdle}
	}
	c.mu.Unlock()
	util.GetLogger().Warn("Service not found: " + serviceName)
	return ServiceResult[any]{Value: nil, State: ServiceStateError, Error: fmt.Errorf("Service '%s' not registered", serviceName)}
}

// Get 读取服务值，必要时加载。
func (c *ServiceContainer) Get(serviceName string) (any, error) {
	current := c.GetSync(serviceName)
	if current.State == ServiceStateReady && current.Value != nil {
		return current.Value, nil
	}
	if current.State == ServiceStateLoading {
		realmID := currentRealm()
		if realmID != realm.RootRealm {
			resultCh := make(chan ServiceResult[any], 1)
			unsubscribe := realm.ServiceTableSingleton.On(serviceName+":provided", func(payload any) {
				entry, ok := payload.(map[string]any)
				if !ok {
					return
				}
				if entryRealm, ok := entry["realm"].(realm.RealmID); !ok || entryRealm != realmID {
					return
				}
				value, _ := entry["value"].(ServiceResult[any])
				select {
				case resultCh <- value:
				default:
				}
			})
			defer unsubscribe()
			if latest, ok := realm.ServiceTableSingleton.Get(serviceName, realmID).(ServiceResult[any]); ok && latest.State != ServiceStateLoading {
				return valueOrError(latest)
			}
			return valueOrError(<-resultCh)
		}
		// 在锁内复查状态并登记等待者：否则服务可能在 GetSync 之后、
		// 监听器注册之前就已完成，通知丢失后这里会永久阻塞。
		c.mu.Lock()
		if latest, ok := c.findResultLocked(serviceName); ok && latest.State != ServiceStateLoading {
			c.mu.Unlock()
			return valueOrError(latest)
		}
		waitCh := make(chan ServiceResult[any], 1)
		c.loadingWaiters[serviceName] = append(c.loadingWaiters[serviceName], waitCh)
		c.mu.Unlock()
		return valueOrError(<-waitCh)
	}
	return c.Load(serviceName)
}

func firstArg(args []any) any {
	if len(args) > 0 {
		return args[0]
	}
	return nil
}

func valueOrError(result ServiceResult[any]) (any, error) {
	if result.State == ServiceStateReady && result.Value != nil {
		return result.Value, nil
	}
	if result.Error != nil {
		return nil, result.Error
	}
	return nil, errors.New("service failed to load")
}

// Load 加载一个服务并先加载其依赖。
func (c *ServiceContainer) Load(serviceName string) (any, error) {
	realmID := currentRealm()
	c.mu.Lock()
	var factory func() (any, error)
	if scoped := c.scopedFactories[realmID]; scoped != nil {
		factory = scoped[serviceName]
	}
	if factory == nil {
		factory = c.factories[serviceName]
	}
	if factory == nil {
		err := fmt.Errorf("No factory registered for service '%s'", serviceName)
		c.mu.Unlock()
		c.setServiceError(serviceName, err)
		return nil, err
	}
	if current, ok := c.findResultLocked(serviceName); ok {
		if current.State == ServiceStateReady && current.Value != nil {
			c.mu.Unlock()
			return current.Value, nil
		}
		if current.State == ServiceStateLoading {
			c.mu.Unlock()
			return c.Get(serviceName)
		}
	}
	deps := c.dependencies[serviceName]
	if scoped := c.scopedDependencies[realmID]; scoped != nil {
		if scopedDeps, ok := scoped[serviceName]; ok {
			deps = scopedDeps
		}
	}
	// 状态检查与置 Loading 在同一临界区：并发 Load 只有一个会执行工厂，其余等待结果。
	if realmID == realm.RootRealm {
		now := nowTime()
		c.services[serviceName] = ServiceResult[any]{Value: nil, State: ServiceStateLoading, LastUpdated: &now}
	}
	c.mu.Unlock()

	util.GetLogger().Debug("Loading service: " + serviceName)
	if realmID == realm.RootRealm {
		c.emit(serviceName + ":loading")
	} else {
		c.setServiceState(serviceName, ServiceStateLoading)
	}
	for _, dep := range deps {
		if _, err := c.Load(dep); err != nil {
			c.setServiceError(serviceName, err)
			return nil, err
		}
	}
	value, err := factory()
	if err != nil {
		util.GetLogger().Debug("Failed to load service '"+serviceName+"':", err)
		c.setServiceError(serviceName, err)
		return nil, err
	}
	c.setServiceValue(serviceName, value)
	util.GetLogger().Debug("Service loaded successfully: " + serviceName)
	return value, nil
}

// Reload 重载服务及其全部传递依赖者。
func (c *ServiceContainer) Reload(serviceName string) (any, error) {
	util.GetLogger().Debug("Reloading service: " + serviceName)
	dependents := c.findAllDependents(serviceName)
	c.resetService(serviceName)
	for _, dep := range dependents {
		c.resetService(dep)
	}
	all := append([]string{serviceName}, dependents...)
	results := make([]any, len(all))
	errs := make([]error, len(all))
	var wg sync.WaitGroup
	for i, name := range all {
		wg.Add(1)
		go func(index int, target string) {
			defer wg.Done()
			results[index], errs[index] = c.Load(target)
		}(i, name)
	}
	wg.Wait()
	if errs[0] != nil {
		return nil, errs[0]
	}
	return results[0], nil
}

func (c *ServiceContainer) findAllDependents(serviceName string) []string {
	result := []string{}
	visited := map[string]struct{}{}
	var findDeps func(name string)
	findDeps = func(name string) {
		if _, ok := visited[name]; ok {
			return
		}
		visited[name] = struct{}{}
		direct := []string{}
		c.mu.Lock()
		for depName, deps := range c.dependencies {
			if contains(deps, name) {
				direct = append(direct, depName)
			}
		}
		for depName, deps := range c.scopedDependencies[currentRealm()] {
			if contains(deps, name) {
				direct = append(direct, depName)
			}
		}
		c.mu.Unlock()
		sort.Strings(direct)
		for _, dependent := range direct {
			if !contains(result, dependent) {
				result = append(result, dependent)
			}
			findDeps(dependent)
		}
	}
	findDeps(serviceName)
	return result
}

func contains(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

// Set 手动写入服务值（测试或外部更新）。
func (c *ServiceContainer) Set(serviceName string, value any) {
	c.setServiceValue(serviceName, value)
}

// IsReady 判断服务是否就绪。
func (c *ServiceContainer) IsReady(serviceName string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, ok := c.findResultLocked(serviceName)
	return ok && result.State == ServiceStateReady && result.Value != nil
}

// IsLoading 判断服务是否加载中。
func (c *ServiceContainer) IsLoading(serviceName string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	result, ok := c.findResultLocked(serviceName)
	return ok && result.State == ServiceStateLoading
}

// InitializeAll 并行加载所有已注册服务；单个失败不阻断其他服务。
func (c *ServiceContainer) InitializeAll() {
	util.GetLogger().Debug("Initializing all registered services")
	c.mu.Lock()
	nameSet := map[string]struct{}{}
	for name := range c.factories {
		nameSet[name] = struct{}{}
	}
	for name := range c.scopedFactories[currentRealm()] {
		nameSet[name] = struct{}{}
	}
	c.mu.Unlock()
	names := make([]string, 0, len(nameSet))
	for name := range nameSet {
		names = append(names, name)
	}
	sort.Strings(names)
	var wg sync.WaitGroup
	for _, name := range names {
		wg.Add(1)
		go func(target string) {
			defer wg.Done()
			if _, err := c.Load(target); err != nil {
				util.GetLogger().Debug("Failed to initialize service "+target+":", err)
			}
		}(name)
	}
	wg.Wait()
	util.GetLogger().Debug("All services initialization complete", map[string]any{"states": c.GetServiceStates()})
}

// GetServiceStates 返回每个服务的状态（调试用）。
func (c *ServiceContainer) GetServiceStates() map[string]ServiceState {
	c.mu.Lock()
	defer c.mu.Unlock()
	states := map[string]ServiceState{}
	for name, result := range c.services {
		states[name] = result.State
	}
	return states
}

func (c *ServiceContainer) findResultLocked(serviceName string) (ServiceResult[any], bool) {
	if entry, ok := realm.ServiceTableSingleton.Get(serviceName, currentRealm()).(ServiceResult[any]); ok {
		return entry, true
	}
	result, ok := c.services[serviceName]
	return result, ok
}

func (c *ServiceContainer) writeResult(serviceName string, result ServiceResult[any]) {
	if currentRealm() == realm.RootRealm {
		c.mu.Lock()
		c.services[serviceName] = result
		var waiters []chan ServiceResult[any]
		if result.State == ServiceStateReady || result.State == ServiceStateError {
			waiters = c.loadingWaiters[serviceName]
			delete(c.loadingWaiters, serviceName)
		}
		c.mu.Unlock()
		for _, waitCh := range waiters {
			waitCh <- result
		}
		return
	}
	realm.ServiceTableSingleton.Set(serviceName, currentRealm(), result, "ServiceContainer")
}

func (c *ServiceContainer) setServiceState(serviceName string, state ServiceState) {
	now := nowTime()
	c.mu.Lock()
	current, ok := c.findResultLocked(serviceName)
	c.mu.Unlock()
	if !ok {
		current = ServiceResult[any]{Value: nil, State: ServiceStateIdle}
	}
	current.State = state
	current.LastUpdated = &now
	c.writeResult(serviceName, current)
	c.emit(serviceName + ":" + state)
}

func (c *ServiceContainer) setServiceValue(serviceName string, value any) {
	now := nowTime()
	result := ServiceResult[any]{Value: value, State: ServiceStateReady, LastUpdated: &now}
	c.writeResult(serviceName, result)
	c.emit(serviceName+":ready", value)
	c.emit(serviceName+":changed", value)
}

func (c *ServiceContainer) setServiceError(serviceName string, err error) {
	now := nowTime()
	result := ServiceResult[any]{Value: nil, State: ServiceStateError, Error: err, LastUpdated: &now}
	c.writeResult(serviceName, result)
	c.emit(serviceName+":error", err)
}

func (c *ServiceContainer) resetService(serviceName string) {
	c.writeResult(serviceName, ServiceResult[any]{Value: nil, State: ServiceStateIdle})
}

func nowTime() time.Time { return time.Now() }

var _ = strings.TrimSpace
