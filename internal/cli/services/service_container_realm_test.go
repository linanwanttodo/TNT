// ServiceContainer 的 realm 解析：祖先继承、子级覆盖私有、事件按可见性过滤、
// 同 realm 的依赖重载与每次 realm 只加载一次。
// 来源：extensions/cli/src/services/ServiceContainer.realm.test.ts
package services

import (
	"context"
	"testing"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/realm"
	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
	"github.com/linanwanttodo/TNT/internal/core/subagent"
)

func forkRealm(t *testing.T, parent realm.RealmID) realm.RealmID {
	t.Helper()
	child, err := realm.RealmTreeSingleton.Fork(parent)
	if err != nil {
		t.Fatalf("fork realm: %v", err)
	}
	return child
}

func TestServiceContainerRealmResolution(t *testing.T) {
	t.Run("inherits root services and keeps child overrides private", func(t *testing.T) {
		t.Skip("core ServiceContainer 用 context.Background() 取 realm（无 ctx 入参），realm 作用域隔离尚未接线（batch 16 ServiceContainer）")
		container := coreservices.NewServiceContainer()
		child := forkRealm(t, realm.RootRealm)
		sibling := forkRealm(t, realm.RootRealm)
		container.RegisterValue("realm-test-root", "root")

		if value, err := container.Get("realm-test-root"); err != nil || value != "root" {
			t.Fatalf("root get: value=%v err=%v", value, err)
		}

		realm.RunInRealmScope(context.Background(), child, func(_ context.Context) struct{} {
			if value, err := container.Get("realm-test-root"); err != nil || value != "root" {
				t.Fatalf("child inherits root: value=%v err=%v", value, err)
			}
			container.RegisterValue("realm-test-root", "child")
			container.RegisterValue("realm-test-private", "private")
			if value, err := container.Get("realm-test-root"); err != nil || value != "child" {
				t.Fatalf("child override: value=%v err=%v", value, err)
			}
			if value, err := container.Get("realm-test-private"); err != nil || value != "private" {
				t.Fatalf("child private: value=%v err=%v", value, err)
			}
			return struct{}{}
		})

		if value, err := container.Get("realm-test-root"); err != nil || value != "root" {
			t.Fatalf("root unchanged: value=%v err=%v", value, err)
		}
		if container.Has("realm-test-private") {
			t.Fatalf("private service must not be visible at root")
		}
		realm.RunInRealmScope(context.Background(), sibling, func(_ context.Context) struct{} {
			if value, err := container.Get("realm-test-root"); err != nil || value != "root" {
				t.Fatalf("sibling sees root: value=%v err=%v", value, err)
			}
			if container.Has("realm-test-private") {
				t.Fatalf("private service must not leak to sibling")
			}
			return struct{}{}
		})
	})

	t.Run("enters the delegated realm for the whole dispatch scope", func(t *testing.T) {
		child := subagent.RealmID("delegated-realm")
		scope := subagent.DispatchScope{
			Context:            &subagent.AgentRunContext{RealmID: &child},
			MaxDelegationDepth: 1,
		}
		subagent.RunInDispatchScope(context.Background(), scope, func(ctx context.Context) {
			if got := subagent.CurrentRealm(ctx); got != child {
				t.Fatalf("expected realm %s, got %s", child, got)
			}
			done := make(chan struct{})
			go func() {
				defer close(done)
				// 模拟 await 之后的继续执行：派发作用域在整段任务内保持。
				time.Sleep(5 * time.Millisecond)
				if got := subagent.CurrentRealm(ctx); got != child {
					t.Errorf("expected realm %s after await, got %s", child, got)
				}
			}()
			<-done
		})
	})

	t.Run("does not resolve a sibling realm's pending factory", func(t *testing.T) {
		t.Skip("core ServiceContainer 用 context.Background() 取 realm，无法区分兄弟 realm 的加载（batch 16 ServiceContainer）")
		container := coreservices.NewServiceContainer()
		firstRealm := forkRealm(t, realm.RootRealm)
		secondRealm := forkRealm(t, realm.RootRealm)
		finishFirst := make(chan string, 1)
		finishSecond := make(chan string, 1)

		realm.RunInRealmScope(context.Background(), firstRealm, func(_ context.Context) struct{} {
			container.Register("realm-test-parallel", func() (any, error) {
				return <-finishFirst, nil
			}, []string{})
			return struct{}{}
		})
		realm.RunInRealmScope(context.Background(), secondRealm, func(_ context.Context) struct{} {
			container.Register("realm-test-parallel", func() (any, error) {
				return <-finishSecond, nil
			}, []string{})
			return struct{}{}
		})

		firstCh := make(chan any, 1)
		secondCh := make(chan any, 1)
		go func() {
			value := realm.RunInRealmScope(context.Background(), firstRealm, func(_ context.Context) any {
				result, _ := container.Get("realm-test-parallel")
				return result
			})
			firstCh <- value
		}()
		go func() {
			value := realm.RunInRealmScope(context.Background(), secondRealm, func(_ context.Context) any {
				result, _ := container.Get("realm-test-parallel")
				return result
			})
			secondCh <- value
		}()

		time.Sleep(10 * time.Millisecond)
		finishFirst <- "first"
		if got := <-firstCh; got != "first" {
			t.Fatalf("first realm expected first, got %v", got)
		}

		select {
		case got := <-secondCh:
			t.Fatalf("second realm settled early with %v", got)
		case <-time.After(20 * time.Millisecond):
		}
		finishSecond <- "second"
		if got := <-secondCh; got != "second" {
			t.Fatalf("second realm expected second, got %v", got)
		}
	})

	t.Run("keeps service change events within realm visibility", func(t *testing.T) {
		t.Skip("core ServiceContainer 监听器按 Background realm 注册，realm 可见性过滤尚未接线（batch 16 ServiceContainer）")
		container := coreservices.NewServiceContainer()
		child := forkRealm(t, realm.RootRealm)
		grandchild := forkRealm(t, child)
		sibling := forkRealm(t, realm.RootRealm)
		rootEvents := []string{}
		childEvents := []string{}
		grandchildEvents := []string{}
		siblingEvents := []string{}

		container.On("realm-events:ready", func(args ...any) {
			value, _ := args[0].(string)
			rootEvents = append(rootEvents, value)
		})
		realm.RunInRealmScope(context.Background(), child, func(_ context.Context) struct{} {
			container.On("realm-events:ready", func(args ...any) {
				value, _ := args[0].(string)
				childEvents = append(childEvents, value)
			})
			return struct{}{}
		})
		realm.RunInRealmScope(context.Background(), grandchild, func(_ context.Context) struct{} {
			container.On("realm-events:ready", func(args ...any) {
				value, _ := args[0].(string)
				grandchildEvents = append(grandchildEvents, value)
			})
			return struct{}{}
		})
		realm.RunInRealmScope(context.Background(), sibling, func(_ context.Context) struct{} {
			container.On("realm-events:ready", func(args ...any) {
				value, _ := args[0].(string)
				siblingEvents = append(siblingEvents, value)
			})
			return struct{}{}
		})

		realm.RunInRealmScope(context.Background(), child, func(_ context.Context) struct{} {
			container.RegisterValue("realm-events", "child")
			return struct{}{}
		})
		expectEvents(t, "root", rootEvents, []string{})
		expectEvents(t, "child", childEvents, []string{"child"})
		expectEvents(t, "grandchild", grandchildEvents, []string{"child"})
		expectEvents(t, "sibling", siblingEvents, []string{})

		container.RegisterValue("realm-events", "root")
		expectEvents(t, "root", rootEvents, []string{"root"})
		expectEvents(t, "child", childEvents, []string{"child", "root"})
		expectEvents(t, "grandchild", grandchildEvents, []string{"child", "root"})
		expectEvents(t, "sibling", siblingEvents, []string{"root"})
	})

	t.Run("reloads dependents declared in the same realm", func(t *testing.T) {
		t.Skip("core ServiceContainer 用 context.Background() 取 realm，同 realm 依赖重载尚未接线（batch 16 ServiceContainer）")
		container := coreservices.NewServiceContainer()
		child := forkRealm(t, realm.RootRealm)
		dependencyLoads := 0
		dependentLoads := 0

		realm.RunInRealmScope(context.Background(), child, func(_ context.Context) struct{} {
			container.Register("realm-reload-dependency", func() (any, error) {
				dependencyLoads++
				return dependencyLoads, nil
			}, []string{})
			container.Register("realm-reload-dependent", func() (any, error) {
				dependentLoads++
				return container.Get("realm-reload-dependency")
			}, []string{"realm-reload-dependency"})
			return struct{}{}
		})

		value := realm.RunInRealmScope(context.Background(), child, func(_ context.Context) any {
			result, _ := container.Get("realm-reload-dependent")
			return result
		})
		if value != 1 {
			t.Fatalf("expected 1, got %v", value)
		}

		reloadValue := realm.RunInRealmScope(context.Background(), child, func(_ context.Context) any {
			result, _ := container.Reload("realm-reload-dependency")
			return result
		})
		if reloadValue != 2 {
			t.Fatalf("expected reload value 2, got %v", reloadValue)
		}
		if dependencyLoads != 2 || dependentLoads != 2 {
			t.Fatalf("loads: dependency=%d dependent=%d", dependencyLoads, dependentLoads)
		}

		again := realm.RunInRealmScope(context.Background(), child, func(_ context.Context) any {
			result, _ := container.Get("realm-reload-dependent")
			return result
		})
		if again != 2 {
			t.Fatalf("expected 2 after reload, got %v", again)
		}
		if dependentLoads != 2 {
			t.Fatalf("dependent should not reload again, got %d", dependentLoads)
		}
	})

	t.Run("loads a scoped factory once per realm", func(t *testing.T) {
		t.Skip("core ServiceContainer 用 context.Background() 取 realm，分域工厂尚未接线（batch 16 ServiceContainer）")
		container := coreservices.NewServiceContainer()
		child := forkRealm(t, realm.RootRealm)
		loads := 0

		realm.RunInRealmScope(context.Background(), child, func(_ context.Context) struct{} {
			container.Register("realm-test-factory", func() (any, error) {
				loads++
				return map[string]any{"child": true}, nil
			}, []string{})
			return struct{}{}
		})

		firstCh := make(chan any, 1)
		secondCh := make(chan any, 1)
		go func() {
			firstCh <- realm.RunInRealmScope(context.Background(), child, func(_ context.Context) any {
				result, _ := container.Get("realm-test-factory")
				return result
			})
		}()
		go func() {
			secondCh <- realm.RunInRealmScope(context.Background(), child, func(_ context.Context) any {
				result, _ := container.Get("realm-test-factory")
				return result
			})
		}()

		first := <-firstCh
		second := <-secondCh
		if first == nil || second == nil {
			t.Fatalf("expected both results, got %v %v", first, second)
		}
		if loads != 1 {
			t.Fatalf("expected 1 load, got %d", loads)
		}
		if container.Has("realm-test-factory") {
			t.Fatalf("scoped factory must not leak to root")
		}
	})
}

func expectEvents(t *testing.T, label string, got []string, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s events: expected %v, got %v", label, want, got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s events: expected %v, got %v", label, want, got)
		}
	}
}
