// 自动补全防抖：连续触发时只放行最后一次，被取代的请求立即返回“应防抖”。
// 来源：core/autocomplete/util/AutocompleteDebouncer.ts
package util

import (
	"sync"
	"time"

	"github.com/google/uuid"
)

// AutocompleteDebouncer 管理补全请求的防抖计时；零值可用。
type AutocompleteDebouncer struct {
	mu               sync.Mutex
	debounceTimer    *time.Timer
	currentRequestID string
	pendingResolve   chan bool
}

// DelayAndShouldDebounce 等待 debounceDelay 后返回本次请求是否应被防抖丢弃。
func (d *AutocompleteDebouncer) DelayAndShouldDebounce(debounceDelay time.Duration) bool {
	requestID := uuid.NewString()

	d.mu.Lock()
	d.currentRequestID = requestID

	// 新请求取代旧请求：立即把旧请求按“应防抖”放行，避免其永久挂起。
	if d.debounceTimer != nil {
		d.debounceTimer.Stop()
		d.debounceTimer = nil
	}
	if d.pendingResolve != nil {
		resolveSuperseded := d.pendingResolve
		d.pendingResolve = nil
		resolveSuperseded <- true
	}

	result := make(chan bool, 1)
	d.pendingResolve = result
	d.debounceTimer = time.AfterFunc(debounceDelay, func() {
		d.mu.Lock()
		d.debounceTimer = nil
		if d.pendingResolve == result {
			d.pendingResolve = nil
		}
		// 超时触发时检查本次请求是否仍是最新请求
		shouldDebounce := d.currentRequestID != requestID
		if !shouldDebounce {
			d.currentRequestID = ""
		}
		d.mu.Unlock()
		result <- shouldDebounce
	})
	d.mu.Unlock()

	return <-result
}
