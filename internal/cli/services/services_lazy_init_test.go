// 共享懒初始化（serve daemon 与 app-server 使用）：未注册时拉起、已就绪不重跑、
// 并发调用共享一次初始化、初始化抛错后可重试。
// 来源：extensions/cli/src/services/index.lazyInit.test.ts
package services

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func resetLazyServicesState(t *testing.T) {
	t.Helper()
	lazyServicesMu.Lock()
	lazyServicesRunning = false
	lazyServicesDone = nil
	lazyServicesErr = nil
	lazyServicesMu.Unlock()
	t.Cleanup(func() {
		lazyServicesMu.Lock()
		lazyServicesRunning = false
		lazyServicesDone = nil
		lazyServicesErr = nil
		lazyServicesMu.Unlock()
	})
}

func TestEnsureServicesInitialized(t *testing.T) {
	t.Run("brings the registry up when the model service is not registered", func(t *testing.T) {
		writeMinimalConfig(t)
		swapServiceContainer(t)
		resetLazyServicesState(t)

		if ServiceContainer.IsReady(coreservices.ServiceNameModel) {
			t.Fatalf("model should not be ready before init")
		}

		if err := EnsureServicesInitialized(coreservices.ServiceInitOptions{Headless: true}); err != nil {
			t.Fatalf("ensure failed: %v", err)
		}

		modelResult := ServiceContainer.GetSync(coreservices.ServiceNameModel)
		if modelResult.State != coreservices.ServiceStateReady {
			t.Fatalf("expected ready, got %s", modelResult.State)
		}
		state, ok := modelResult.Value.(coreservices.ModelServiceState)
		if !ok {
			t.Fatalf("unexpected model state type %T", modelResult.Value)
		}
		if state.Model == nil || state.Model.Model != "gpt-4" {
			t.Fatalf("expected gpt-4 model, got %+v", state.Model)
		}
		if state.LlmApi == nil {
			t.Fatalf("expected llmApi defined")
		}
	})

	t.Run("does not re-run initialization once the model is ready", func(t *testing.T) {
		writeMinimalConfig(t)
		swapServiceContainer(t)
		resetLazyServicesState(t)

		if err := EnsureServicesInitialized(coreservices.ServiceInitOptions{Headless: true}); err != nil {
			t.Fatalf("ensure failed: %v", err)
		}

		var calls int32
		original := configInitializeHook
		configInitializeHook = func() { atomic.AddInt32(&calls, 1) }
		t.Cleanup(func() { configInitializeHook = original })

		if err := EnsureServicesInitialized(coreservices.ServiceInitOptions{Headless: true}); err != nil {
			t.Fatalf("second ensure failed: %v", err)
		}
		if atomic.LoadInt32(&calls) != 0 {
			t.Fatalf("config initialize should not be called again")
		}
	})

	t.Run("concurrent callers share a single initialization", func(t *testing.T) {
		writeMinimalConfig(t)
		swapServiceContainer(t)
		resetLazyServicesState(t)

		var calls int32
		original := configInitializeHook
		configInitializeHook = func() { atomic.AddInt32(&calls, 1) }
		t.Cleanup(func() { configInitializeHook = original })

		var wg sync.WaitGroup
		errs := make([]error, 3)
		for i := range errs {
			wg.Add(1)
			go func(index int) {
				defer wg.Done()
				errs[index] = EnsureServicesInitialized(coreservices.ServiceInitOptions{Headless: true})
			}(i)
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("concurrent ensure failed: %v", err)
			}
		}
		if atomic.LoadInt32(&calls) != 1 {
			t.Fatalf("expected config initialize once, got %d", atomic.LoadInt32(&calls))
		}
		if !ServiceContainer.IsReady(coreservices.ServiceNameModel) {
			t.Fatalf("model should be ready")
		}
	})

	t.Run("allows a retry after the initialization itself throws", func(t *testing.T) {
		writeMinimalConfig(t)
		swapServiceContainer(t)
		resetLazyServicesState(t)

		original := initializeServicesFn
		var failed int32
		initializeServicesFn = func(opts coreservices.ServiceInitOptions) error {
			if atomic.CompareAndSwapInt32(&failed, 0, 1) {
				return errors.New("registry unavailable")
			}
			return original(opts)
		}
		t.Cleanup(func() { initializeServicesFn = original })

		if err := EnsureServicesInitialized(coreservices.ServiceInitOptions{Headless: true}); err == nil {
			t.Fatalf("expected first call to fail")
		}
		initializeServicesFn = original

		if err := EnsureServicesInitialized(coreservices.ServiceInitOptions{Headless: true}); err != nil {
			t.Fatalf("retry failed: %v", err)
		}
		if !ServiceContainer.IsReady(coreservices.ServiceNameModel) {
			t.Fatalf("model should be ready after retry")
		}
	})
}
