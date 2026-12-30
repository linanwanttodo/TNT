// 自动补全防抖测试（翻译自 core/autocomplete/util/AutocompleteDebouncer.vitest.ts）。
//
// 来源：core/autocomplete/util/AutocompleteDebouncer.vitest.ts
package util

import (
	"reflect"
	"testing"
	"time"
)

// waitForRequestRegistration 等待 currentRequestID 变为不同于 previous 的新值。
func waitForRequestRegistration(t *testing.T, d *AutocompleteDebouncer, previous string) string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		d.mu.Lock()
		id := d.currentRequestID
		d.mu.Unlock()
		if id != "" && id != previous {
			return id
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("timed out waiting for request registration")
	return ""
}

func TestAutocompleteDebouncerLetsSingleRequestThroughAfterDelay(t *testing.T) {
	d := &AutocompleteDebouncer{}
	result := d.DelayAndShouldDebounce(20 * time.Millisecond)
	if result {
		t.Fatal("single request was debounced, want false")
	}
}

func TestAutocompleteDebouncerRapidConsecutiveTriggersOnlyLetLastThrough(t *testing.T) {
	d := &AutocompleteDebouncer{}
	sent := make([]int, 0)
	results := make([]bool, 5)

	done := make(chan int, 5)
	previousID := ""
	for i := 0; i < 5; i++ {
		index := i
		go func() {
			shouldDebounce := d.DelayAndShouldDebounce(100 * time.Millisecond)
			results[index] = shouldDebounce
			if !shouldDebounce {
				done <- index
			} else {
				done <- -1
			}
		}()
		// 逐个等待注册，保证后一个请求确实取代前一个
		previousID = waitForRequestRegistration(t, d, previousID)
	}

	// 前四个被取代的请求应立即返回 true
	for i := 0; i < 4; i++ {
		select {
		case idx := <-done:
			if idx != -1 {
				t.Fatalf("unexpected non-debounced request index %d", idx)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("superseded request did not resolve")
		}
	}

	select {
	case idx := <-done:
		if idx >= 0 {
			sent = append(sent, idx)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("last request did not resolve")
	}
	if !reflect.DeepEqual(results, []bool{true, true, true, true, false}) {
		t.Fatalf("results = %v, want [true true true true false]", results)
	}
	if !reflect.DeepEqual(sent, []int{4}) {
		t.Fatalf("sent = %v, want [4]", sent)
	}
}

func TestAutocompleteDebouncerTriggerAfterPreviousFiredIsNotDebounced(t *testing.T) {
	d := &AutocompleteDebouncer{}
	if d.DelayAndShouldDebounce(20 * time.Millisecond) {
		t.Fatal("first request was debounced")
	}
	if d.DelayAndShouldDebounce(20 * time.Millisecond) {
		t.Fatal("second request was debounced")
	}
}
