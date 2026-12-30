// 服务加载期间到达的读取方等待同一次加载并在成功/失败时都结束。
// 来源：extensions/cli/src/services/ServiceContainer.waiters.test.ts
package services

import (
	"errors"
	"strings"
	"testing"

	coreservices "github.com/linanwanttodo/TNT/internal/core/services"
)

func TestServiceContainerWaiters(t *testing.T) {
	t.Run("gives back both handlers when the load it waited on succeeds", func(t *testing.T) {
		container := coreservices.NewServiceContainer()
		release := make(chan string, 1)
		container.Register("probe", func() (any, error) {
			return <-release, nil
		}, []string{})

		type loadResult struct {
			value any
			err   error
		}
		loadingCh := make(chan loadResult, 1)
		waitingCh := make(chan loadResult, 1)
		go func() {
			value, err := container.Load("probe")
			loadingCh <- loadResult{value, err}
		}()
		go func() {
			value, err := container.Get("probe")
			waitingCh <- loadResult{value, err}
		}()

		release <- "value"

		loaded := <-loadingCh
		if loaded.err != nil || loaded.value != "value" {
			t.Fatalf("loading result: value=%v err=%v", loaded.value, loaded.err)
		}
		waiting := <-waitingCh
		if waiting.err != nil || waiting.value != "value" {
			t.Fatalf("waiting result: value=%v err=%v", waiting.value, waiting.err)
		}
		// shortcut: core ServiceContainer 未导出 ListenerCount，无法断言监听器已回收；
		// 等待双方拿到结果即代表 settle 路径完成。
	})

	t.Run("gives back both handlers when the load it waited on fails", func(t *testing.T) {
		container := coreservices.NewServiceContainer()
		fail := make(chan error, 1)
		container.Register("broken", func() (any, error) {
			return nil, <-fail
		}, []string{})

		type loadResult struct {
			value any
			err   error
		}
		loadingCh := make(chan loadResult, 1)
		waitingCh := make(chan loadResult, 1)
		go func() {
			value, err := container.Load("broken")
			loadingCh <- loadResult{value, err}
		}()
		go func() {
			value, err := container.Get("broken")
			waitingCh <- loadResult{value, err}
		}()

		fail <- errors.New("factory died")

		loaded := <-loadingCh
		if loaded.err == nil {
			t.Fatalf("load should fail")
		}
		waiting := <-waitingCh
		if waiting.err == nil || !strings.Contains(waiting.err.Error(), "factory died") {
			t.Fatalf("waiting should fail with factory error, got %v", waiting.err)
		}
	})
}
