// useTerminalSize 测试：多个消费者共享同一条 resize 监听。
// composer、状态栏、横幅与浮层都会订阅；每个消费者各挂监听会越过 Node 的
// 10 个监听器默认上限，把警告打进正在运行的 TUI、覆盖 composer。
//
// 来源：extensions/cli/src/ui/hooks/useTerminalSize.test.tsx
package hooks

import (
	"sync"
	"testing"
)

type fakeResizeStream struct {
	mu        sync.Mutex
	columns   int
	rows      int
	nextID    int
	listeners map[int]func()
}

func newFakeResizeStream() *fakeResizeStream {
	return &fakeResizeStream{columns: 80, rows: 24, listeners: map[int]func(){}}
}

func (s *fakeResizeStream) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.columns, s.rows
}

func (s *fakeResizeStream) SubscribeResize(listener func()) func() {
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	s.listeners[id] = listener
	s.mu.Unlock()
	return func() {
		s.mu.Lock()
		delete(s.listeners, id)
		s.mu.Unlock()
	}
}

func (s *fakeResizeStream) listenerCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.listeners)
}

func TestUseTerminalSizeSharesOneResizeListener(t *testing.T) {
	stream := newFakeResizeStream()
	first := UseTerminalSize(stream, 0)
	oneConsumer := stream.listenerCount()
	if oneConsumer != 1 {
		t.Fatalf("one consumer listenerCount = %d, want 1", oneConsumer)
	}

	states := []*TerminalSizeState{first}
	for i := 0; i < 12; i++ {
		states = append(states, UseTerminalSize(stream, 0))
	}
	if got := stream.listenerCount(); got != oneConsumer {
		t.Fatalf("12 consumers listenerCount = %d, want %d", got, oneConsumer)
	}

	for _, state := range states {
		state.Close()
	}
	if got := stream.listenerCount(); got != 0 {
		t.Fatalf("after close listenerCount = %d, want 0", got)
	}
}
