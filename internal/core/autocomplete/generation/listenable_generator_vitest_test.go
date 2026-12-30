// ListenableGenerator 行为测试（翻译自 core/autocomplete/generation/ListenableGenerator.vitest.ts）。
//
// 来源：core/autocomplete/generation/ListenableGenerator.vitest.ts
package generation

import (
	"errors"
	"iter"
	"reflect"
	"sync"
	"testing"
	"time"
)

// delayedBeforeSeq 按 TS 测试里 asyncGenerator 的行为：先等待 delay 再产出每个值。
func delayedBeforeSeq[T any](values []T, delay time.Duration) iter.Seq[T] {
	return func(yield func(T) bool) {
		for _, value := range values {
			if delay > 0 {
				time.Sleep(delay)
			}
			if !yield(value) {
				return
			}
		}
	}
}

func collectSeq[T any](seq iter.Seq[T]) []T {
	var out []T
	for value := range seq {
		out = append(out, value)
	}
	return out
}

func TestListenableGeneratorYieldsValuesFromSourceViaTee(t *testing.T) {
	values := []int{1, 2, 3}
	var mu sync.Mutex
	var errorsSeen []error
	onError := func(err error) {
		mu.Lock()
		errorsSeen = append(errorsSeen, err)
		mu.Unlock()
	}

	lg := NewListenableGenerator(delayedBeforeSeq(values, 0), onError, nil)
	result := collectSeq(lg.Tee())

	if !reflect.DeepEqual(result, values) {
		t.Fatalf("result = %v, want %v", result, values)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(errorsSeen) != 0 {
		t.Fatalf("onError called %d times, want 0", len(errorsSeen))
	}
}

func TestListenableGeneratorAllowsListenersToReceiveValues(t *testing.T) {
	values := []int{1, 2, 3}
	lg := NewListenableGenerator(delayedBeforeSeq(values, 10*time.Millisecond), func(error) {}, nil)

	done := make(chan struct{})
	var got []any
	listener := func(value *int) {
		if value == nil {
			got = append(got, nil)
			close(done)
			return
		}
		got = append(got, *value)
	}

	// 延迟订阅，模拟晚加入的监听者
	time.AfterFunc(15*time.Millisecond, func() { lg.Listen(listener) })

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not receive end notification")
	}

	want := []any{1, 2, 3, nil}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("listener got %v, want %v", got, want)
	}
}

func TestListenableGeneratorBuffersValuesForLaterListeners(t *testing.T) {
	values := []int{1, 2, 3}
	lg := NewListenableGenerator(delayedBeforeSeq(values, 10*time.Millisecond), func(error) {}, nil)

	var mu sync.Mutex
	records := [][]any{{}, {}}
	dones := []chan struct{}{make(chan struct{}), make(chan struct{})}
	makeListener := func(index int) func(*int) {
		return func(value *int) {
			mu.Lock()
			defer mu.Unlock()
			if value == nil {
				records[index] = append(records[index], nil)
				close(dones[index])
				return
			}
			records[index] = append(records[index], *value)
		}
	}

	lg.Listen(makeListener(0))
	time.Sleep(15 * time.Millisecond)
	lg.Listen(makeListener(1))

	for i := range dones {
		select {
		case <-dones[i]:
		case <-time.After(2 * time.Second):
			t.Fatalf("listener %d did not receive end notification", i)
		}
	}

	want := []any{1, 2, 3, nil}
	mu.Lock()
	defer mu.Unlock()
	for i, record := range records {
		if !reflect.DeepEqual(record, want) {
			t.Fatalf("listener %d got %v, want %v", i, record, want)
		}
	}
}

func TestListenableGeneratorHandlesCancellation(t *testing.T) {
	values := []int{1, 2, 3, 4, 5}
	var stopOnce sync.Once
	lg := NewListenableGenerator(delayedBeforeSeq(values, 10*time.Millisecond), func(error) {}, func() { stopOnce.Do(func() {}) })

	var result []int
	for value := range lg.Tee() {
		result = append(result, value)
		if value == 3 {
			lg.Cancel()
		}
	}

	if !reflect.DeepEqual(result, []int{1, 2, 3}) {
		t.Fatalf("result = %v, want [1 2 3]", result)
	}
	lg.mu.Lock()
	ended := lg.isEnded
	lg.mu.Unlock()
	if !ended {
		t.Fatal("isEnded = false, want true")
	}
}

func TestListenableGeneratorCallsOnErrorWhenSourceThrows(t *testing.T) {
	wantErr := errors.New("Test error")
	source := func(yield func(int) bool) {
		if !yield(1) {
			return
		}
		panic(wantErr)
	}

	errCh := make(chan error, 1)
	onError := func(err error) { errCh <- err }
	lg := NewListenableGenerator(source, onError, nil)

	result := collectSeq(lg.Tee())

	if !reflect.DeepEqual(result, []int{1}) {
		t.Fatalf("result = %v, want [1]", result)
	}
	select {
	case err := <-errCh:
		if err == nil || err.Error() != "Test error" {
			t.Fatalf("onError got %v, want %q", err, "Test error")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("onError was not called")
	}
}

func TestListenableGeneratorNotifiesListenersWhenGeneratorEnds(t *testing.T) {
	values := []int{1, 2, 3}
	lg := NewListenableGenerator(delayedBeforeSeq(values, 0), func(error) {}, nil)

	done := make(chan struct{})
	var got []any
	lg.Listen(func(value *int) {
		if value == nil {
			got = append(got, nil)
			close(done)
			return
		}
		got = append(got, *value)
	})

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("listener did not receive end notification")
	}

	want := []any{1, 2, 3, nil}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("listener got %v, want %v", got, want)
	}
}
