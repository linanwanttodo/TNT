// BaseService 测试：初始状态、初始化事件与失败、状态监听、重载标记、清理、
// 依赖声明以及浅拷贝语义。
// 来源：extensions/cli/src/services/BaseService.test.ts
package services

import (
	"errors"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

type baseTestState struct {
	Value   int
	Message string
	Data    any
}

type baseTestService struct {
	coreservices.BaseService[baseTestState]
}

func newBaseTestService() *baseTestService {
	base := &baseTestService{}
	base.InitBase("TestService", baseTestState{Value: 0, Message: "initial"})
	return base
}

func (s *baseTestService) initialize(value int, message string) (baseTestState, error) {
	return s.RunInitialize(func() (baseTestState, error) {
		return baseTestState{Value: value, Message: message}, nil
	})
}

func (s *baseTestService) reload(value int, message string) (baseTestState, error) {
	return s.RunReload(func() (baseTestState, error) {
		return s.initialize(value, message)
	})
}

func (s *baseTestService) cleanup() { s.CleanupBase() }

type dependentTestService struct {
	*baseTestService
}

func (d *dependentTestService) GetDependencies() []string { return []string{"auth", "config"} }

type failingTestService struct {
	coreservices.BaseService[baseTestState]
}

func newFailingTestService() *failingTestService {
	base := &failingTestService{}
	base.InitBase("FailingService", baseTestState{Value: 0, Message: "initial"})
	return base
}

func (s *failingTestService) initialize() (baseTestState, error) {
	return s.RunInitialize(func() (baseTestState, error) {
		return baseTestState{}, errors.New("Initialization failed")
	})
}

func TestBaseServiceBasic(t *testing.T) {
	t.Run("has correct initial state", func(t *testing.T) {
		service := newBaseTestService()
		state := service.CurrentState()
		if state.Value != 0 || state.Message != "initial" || service.IsInitialized() {
			t.Fatalf("initial state = %+v initialized=%v", state, service.IsInitialized())
		}
	})
	t.Run("initializes successfully", func(t *testing.T) {
		service := newBaseTestService()
		state, err := service.initialize(42, "initialized")
		if err != nil {
			t.Fatalf("initialize: %v", err)
		}
		if state.Value != 42 || state.Message != "initialized" || !service.IsInitialized() {
			t.Fatalf("state = %+v initialized=%v", state, service.IsInitialized())
		}
	})
	t.Run("emits initialization events", func(t *testing.T) {
		service := newBaseTestService()
		initializing, initialized := 0, 0
		var initializedState baseTestState
		service.On("initializing", func(args ...any) { initializing++ })
		service.On("initialized", func(args ...any) {
			initialized++
			initializedState, _ = args[0].(baseTestState)
		})
		if _, err := service.initialize(42, "initialized"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		if initializing != 1 || initialized != 1 {
			t.Fatalf("events = %d/%d", initializing, initialized)
		}
		if initializedState.Value != 42 || initializedState.Message != "initialized" {
			t.Fatalf("initialized state = %+v", initializedState)
		}
	})
	t.Run("handles initialization failure", func(t *testing.T) {
		service := newFailingTestService()
		errorsSeen := 0
		service.On("error", func(args ...any) { errorsSeen++ })
		if _, err := service.initialize(); err == nil || err.Error() != "Initialization failed" {
			t.Fatalf("err = %v", err)
		}
		if errorsSeen != 1 || service.IsInitialized() {
			t.Fatalf("errors=%d ready=%v", errorsSeen, service.IsInitialized())
		}
	})
}

func TestBaseServiceStateManagement(t *testing.T) {
	t.Run("returns independent state copies", func(t *testing.T) {
		service := newBaseTestService()
		if _, err := service.initialize(42, "test"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		state1 := service.CurrentState()
		state2 := service.CurrentState()
		if state1 != state2 {
			t.Fatalf("states differ: %+v %+v", state1, state2)
		}
	})
	t.Run("returns shallow copy of state", func(t *testing.T) {
		service := newBaseTestService()
		if _, err := service.initialize(42, "test"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		items := []map[string]int{{"id": 1}, {"id": 2}}
		next := service.CurrentState()
		next.Data = items
		service.SetCurrentState(next)
		state := service.CurrentState()
		state.Data.([]map[string]int)[0]["id"] = 999
		again := service.CurrentState()
		if again.Data.([]map[string]int)[0]["id"] != 999 {
			t.Fatal("shallow copy should share nested slice")
		}
	})
	t.Run("emits state change events", func(t *testing.T) {
		service := newBaseTestService()
		if _, err := service.initialize(42, "test"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		calls := 0
		var newState, prevState baseTestState
		service.On("stateChanged", func(args ...any) {
			calls++
			newState, _ = args[0].(baseTestState)
			prevState, _ = args[1].(baseTestState)
		})
		service.SetCurrentState(baseTestState{Value: 100, Message: "test"})
		if calls != 1 || newState.Value != 100 || prevState.Value != 42 {
			t.Fatalf("calls=%d new=%+v prev=%+v", calls, newState, prevState)
		}
	})
}

func TestBaseServiceReloadAndCleanup(t *testing.T) {
	t.Run("reloads service with new parameters", func(t *testing.T) {
		service := newBaseTestService()
		if _, err := service.initialize(42, "first"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		if state := service.CurrentState(); state.Value != 42 || state.Message != "first" {
			t.Fatalf("state = %+v", state)
		}
		if state, err := service.reload(100, "second"); err != nil || state.Value != 100 || state.Message != "second" {
			t.Fatalf("reload = %+v err=%v", state, err)
		}
		if !service.IsInitialized() {
			t.Fatal("service should be ready after reload")
		}
	})
	t.Run("resets isInitialized during reload", func(t *testing.T) {
		service := newBaseTestService()
		if _, err := service.initialize(42, "test"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		wasNotReady := false
		if _, err := service.RunReload(func() (baseTestState, error) {
			wasNotReady = !service.IsInitialized()
			return service.initialize(100, "reloaded")
		}); err != nil {
			t.Fatalf("reload: %v", err)
		}
		if !wasNotReady || !service.IsInitialized() {
			t.Fatalf("wasNotReady=%v ready=%v", wasNotReady, service.IsInitialized())
		}
	})
	t.Run("cleans up resources", func(t *testing.T) {
		service := newBaseTestService()
		if _, err := service.initialize(42, "test"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		calls := 0
		listener := func(args ...any) { calls++ }
		service.On("test-event", listener)
		service.cleanup()
		if service.IsInitialized() {
			t.Fatal("cleanup should mark uninitialized")
		}
		service.Emit("test-event")
		if calls != 0 {
			t.Fatal("listeners should be removed")
		}
	})
	t.Run("identifies services with dependencies", func(t *testing.T) {
		regular := newBaseTestService()
		dependent := &dependentTestService{baseTestService: regular}
		if coreservices.HasDependencies(regular) {
			t.Error("regular should not have dependencies")
		}
		if !coreservices.HasDependencies(dependent) {
			t.Fatal("dependent should have dependencies")
		}
		if deps := dependent.GetDependencies(); len(deps) != 2 || deps[0] != "auth" || deps[1] != "config" {
			t.Fatalf("deps = %v", deps)
		}
	})
}

func TestBaseServiceEventEmitter(t *testing.T) {
	t.Run("supports multiple listeners", func(t *testing.T) {
		service := newBaseTestService()
		first, second := 0, 0
		service.On("initialized", func(args ...any) { first++ })
		service.On("initialized", func(args ...any) { second++ })
		if _, err := service.initialize(42, "test"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		if first != 1 || second != 1 {
			t.Fatalf("listeners = %d/%d", first, second)
		}
	})
	t.Run("supports once listeners", func(t *testing.T) {
		service := newBaseTestService()
		calls := 0
		service.Once("stateChanged", func(args ...any) { calls++ })
		if _, err := service.initialize(42, "test"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		service.SetCurrentState(baseTestState{Value: 100})
		service.SetCurrentState(baseTestState{Value: 200})
		if calls != 1 {
			t.Fatalf("once calls = %d, want 1", calls)
		}
	})
	t.Run("allows removing specific listeners", func(t *testing.T) {
		service := newBaseTestService()
		calls := 0
		listener := func(args ...any) { calls++ }
		service.On("stateChanged", listener)
		if _, err := service.initialize(42, "test"); err != nil {
			t.Fatalf("initialize: %v", err)
		}
		service.SetCurrentState(baseTestState{Value: 100})
		if calls != 1 {
			t.Fatalf("calls = %d", calls)
		}
		service.Off("stateChanged", listener)
		service.SetCurrentState(baseTestState{Value: 200})
		if calls != 1 {
			t.Fatalf("calls after off = %d", calls)
		}
	})
}
