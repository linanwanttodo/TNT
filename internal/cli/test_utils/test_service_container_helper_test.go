// 可控的测试服务容器：服务加载停在 pending，由测试按需 resolve/reject。
//
// 来源：extensions/cli/test-utils/testServiceContainer.ts
package test_utils

import (
	"sync"

	"github.com/linanwanttodo/TNT/internal/core/services"
)

type loadOutcome struct {
	value any
	err   error
}

// TestServiceContainer 在真实 ServiceContainer 之上提供可控的加载。
type TestServiceContainer struct {
	*services.ServiceContainer

	mu      sync.Mutex
	pending map[string]chan loadOutcome
}

// NewTestServiceContainer 创建测试容器。
func NewTestServiceContainer() *TestServiceContainer {
	return &TestServiceContainer{
		ServiceContainer: services.NewServiceContainer(),
		pending:          map[string]chan loadOutcome{},
	}
}

// Load 注册一个停在通道上的工厂并启动真实加载，使服务进入 loading 状态。
// 之后由 ResolveService / RejectService 推进到 ready / error。
func (c *TestServiceContainer) Load(serviceName string) (any, error) {
	c.mu.Lock()
	if _, ok := c.pending[serviceName]; ok {
		c.mu.Unlock()
		return nil, nil
	}
	ch := make(chan loadOutcome, 1)
	c.pending[serviceName] = ch
	c.mu.Unlock()

	c.Register(serviceName, func() (any, error) {
		outcome := <-ch
		return outcome.value, outcome.err
	}, nil)
	go func() {
		_, _ = c.ServiceContainer.Load(serviceName)
	}()
	return nil, nil
}

// ResolveService 让等待中的加载成功返回 value；真实容器会写 ready 并发出 `<name>:ready`。
func (c *TestServiceContainer) ResolveService(serviceName string, value any) {
	c.mu.Lock()
	ch := c.pending[serviceName]
	c.mu.Unlock()
	if ch != nil {
		ch <- loadOutcome{value: value}
	}
}

// RejectService 让等待中的加载失败；真实容器会写 error 并发出 `<name>:error`。
func (c *TestServiceContainer) RejectService(serviceName string, err error) {
	c.mu.Lock()
	ch := c.pending[serviceName]
	c.mu.Unlock()
	if ch != nil {
		ch <- loadOutcome{err: err}
	}
}

// WaitForReady 等待若干服务各自结算（ready 或 error 都算）。
// 每个服务只结算一次：两条事件都挂一个 once 监听会留下一个永远不收的监听器，
// 所以收到任意一条后把两条都摘掉。
func (c *TestServiceContainer) WaitForReady(serviceNames ...string) {
	var wg sync.WaitGroup
	for _, name := range serviceNames {
		wg.Add(1)
		go func(serviceName string) {
			defer wg.Done()
			done := make(chan struct{}, 1)
			var onReady, onError func(args ...any)
			settle := func(args ...any) {
				c.Off(serviceName+":ready", onReady)
				c.Off(serviceName+":error", onError)
				select {
				case done <- struct{}{}:
				default:
				}
			}
			onReady = settle
			onError = settle
			c.On(serviceName+":ready", onReady)
			c.On(serviceName+":error", onError)
			<-done
		}(name)
	}
	wg.Wait()
}

// WaitForService 等待某个服务结算并返回它的值（error 时为 error 值）。
func (c *TestServiceContainer) WaitForService(serviceName string) any {
	done := make(chan any, 1)
	var onReady, onError func(args ...any)
	settle := func(args ...any) {
		c.Off(serviceName+":ready", onReady)
		c.Off(serviceName+":error", onError)
		var settled any
		if len(args) > 0 {
			settled = args[0]
		}
		select {
		case done <- settled:
		default:
		}
	}
	onReady = settle
	onError = settle
	c.On(serviceName+":ready", onReady)
	c.On(serviceName+":error", onError)
	return <-done
}
