// 进程退出回调登记表：监听只挂一次，同一 key 重复登记会替换回调。
// 这样第二个服务实例不会叠加监听，活着的实例才会被清理。
//
// 来源：core/utils/processShutdown.ts
package utils

import (
	"os"
	"os/signal"
	"sync"
	"syscall"

	"github.com/linanwanttodo/TNT/internal/core/util"
)

var (
	shutdownMu        sync.Mutex
	shutdownOrder     []string
	shutdownCallbacks = map[string]func(){}
	shutdownAttached  bool
)

// RunShutdownCallbacks 按登记顺序运行所有回调；单个回调 panic 不影响其余。
func RunShutdownCallbacks() {
	shutdownMu.Lock()
	keys := append([]string{}, shutdownOrder...)
	callbacks := make([]func(), 0, len(keys))
	for _, key := range keys {
		if cb, ok := shutdownCallbacks[key]; ok {
			callbacks = append(callbacks, cb)
		}
	}
	shutdownMu.Unlock()

	for i, cb := range callbacks {
		func(key string, callback func()) {
			defer func() {
				if recovered := recover(); recovered != nil {
					util.GetLogger().Debug("Shutdown callback failed: "+key, recovered)
				}
			}()
			callback()
		}(keys[i], cb)
	}
}

// RegisterShutdownCallback 登记（或替换）退出回调；首次登记时挂上进程信号监听。
func RegisterShutdownCallback(key string, callback func()) {
	shutdownMu.Lock()
	if _, exists := shutdownCallbacks[key]; !exists {
		shutdownOrder = append(shutdownOrder, key)
	}
	shutdownCallbacks[key] = callback

	if shutdownAttached {
		shutdownMu.Unlock()
		return
	}
	shutdownAttached = true
	shutdownMu.Unlock()

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-signals
		RunShutdownCallbacks()
		os.Exit(0)
	}()
}
