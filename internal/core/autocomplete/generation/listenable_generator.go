// 可监听、可多路 tee 的生成器包装：后台消费上游流并缓存，供监听者与多个迭代器共享。
// 来源：core/autocomplete/generation/ListenableGenerator.ts
package generation

import (
	"fmt"
	"iter"
	"sync"
)

// ListenableGenerator 包装一个上游迭代器：构造后立即在后台消费；
// 已产出的值会缓存并回放给后加入的监听者，Tee 可从缓存开头重新读取完整流。
type ListenableGenerator[T any] struct {
	source   iter.Seq[T]
	onError  func(error)
	cancelFn func()

	mu           sync.Mutex
	cond         *sync.Cond
	buffer       []T
	listeners    map[int]func(*T)
	nextListener int
	isEnded      bool
}

// NewListenableGenerator 创建并启动后台消费；cancel 对应 TS 的 AbortController.abort。
func NewListenableGenerator[T any](source iter.Seq[T], onError func(error), cancel func()) *ListenableGenerator[T] {
	lg := &ListenableGenerator[T]{
		source:    source,
		onError:   onError,
		cancelFn:  cancel,
		listeners: map[int]func(*T){},
	}
	lg.cond = sync.NewCond(&lg.mu)
	go lg.start()
	return lg
}

// Cancel 中止上游请求并将流标记为结束。
func (g *ListenableGenerator[T]) Cancel() {
	if g.cancelFn != nil {
		g.cancelFn()
	}
	g.mu.Lock()
	g.isEnded = true
	g.cond.Broadcast()
	g.mu.Unlock()
}

func (g *ListenableGenerator[T]) snapshotListenersLocked() []func(*T) {
	listeners := make([]func(*T), 0, len(g.listeners))
	// 按注册顺序通知，和 Set 的插入顺序一致。
	ids := make([]int, 0, len(g.listeners))
	for id := range g.listeners {
		ids = append(ids, id)
	}
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j] < ids[j-1]; j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
	for _, id := range ids {
		listeners = append(listeners, g.listeners[id])
	}
	return listeners
}

func (g *ListenableGenerator[T]) start() {
	defer func() {
		if r := recover(); r != nil {
			if g.onError != nil {
				if err, ok := r.(error); ok {
					g.onError(err)
				} else {
					g.onError(fmt.Errorf("%v", r))
				}
			}
		}
		g.mu.Lock()
		g.isEnded = true
		listeners := g.snapshotListenersLocked()
		g.cond.Broadcast()
		g.mu.Unlock()
		for _, listener := range listeners {
			listener(nil)
		}
	}()
	if g.source == nil {
		return
	}
	g.source(func(value T) bool {
		g.mu.Lock()
		if g.isEnded {
			g.mu.Unlock()
			return false
		}
		g.buffer = append(g.buffer, value)
		listeners := g.snapshotListenersLocked()
		g.cond.Broadcast()
		g.mu.Unlock()
		for _, listener := range listeners {
			v := value
			listener(&v)
		}
		return true
	})
}

// Listen 注册监听者并回放已缓存值；流结束时以 nil 通知（对应 TS 的 null）。
func (g *ListenableGenerator[T]) Listen(listener func(*T)) {
	g.mu.Lock()
	id := g.nextListener
	g.nextListener++
	g.listeners[id] = listener
	buffered := append([]T(nil), g.buffer...)
	ended := g.isEnded
	g.mu.Unlock()

	for i := range buffered {
		v := buffered[i]
		listener(&v)
	}
	if ended {
		listener(nil)
	}
}

// Tee 返回一个从缓存开头读取的迭代器，流未结束时等待后续值。
func (g *ListenableGenerator[T]) Tee() iter.Seq[T] {
	return func(yield func(T) bool) {
		i := 0
		for {
			g.mu.Lock()
			for i >= len(g.buffer) && !g.isEnded {
				g.cond.Wait()
			}
			if i >= len(g.buffer) {
				g.mu.Unlock()
				return
			}
			value := g.buffer[i]
			i++
			g.mu.Unlock()
			if !yield(value) {
				return
			}
		}
	}
}
