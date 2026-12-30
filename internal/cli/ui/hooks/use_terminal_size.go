// 终端尺寸 hook：每条流只挂一个 resize 监听并扇出给全部消费者。
// 每个消费者各自挂监听会越过 Node 的 10 个监听器默认上限，而 MaxListeners 警告
// 会打到 stdout，覆盖正在绘制的 composer。
//
// 来源：extensions/cli/src/ui/hooks/useTerminalSize.ts
package hooks

import (
	"sync"
	"time"
)

const defaultTerminalRows = 24
const defaultTerminalCols = 80

// TerminalSizeStream 是终端尺寸来源（对应 Ink 的 stdout 流）。
type TerminalSizeStream interface {
	// Size 返回当前列/行数；缺失（0）时由 hook 使用默认值。
	Size() (columns, rows int)
	// SubscribeResize 注册 resize 监听并返回退订函数。
	SubscribeResize(listener func()) func()
}

// TerminalSize 是 useTerminalSize 的返回快照。
type TerminalSize struct {
	Columns    int
	Rows       int
	IsResizing bool
}

type sharedResize struct {
	listeners map[int]func()
	unsub     func()
	nextID    int
}

var (
	sharedResizeMu sync.Mutex
	sharedResizes  = map[TerminalSizeStream]*sharedResize{}
)

func subscribeResize(stream TerminalSizeStream, listener func()) func() {
	sharedResizeMu.Lock()
	entry := sharedResizes[stream]
	if entry == nil {
		entry = &sharedResize{listeners: map[int]func(){}}
		entry.unsub = stream.SubscribeResize(func() {
			sharedResizeMu.Lock()
			current := sharedResizes[stream]
			if current == nil {
				sharedResizeMu.Unlock()
				return
			}
			callbacks := make([]func(), 0, len(current.listeners))
			for _, cb := range current.listeners {
				callbacks = append(callbacks, cb)
			}
			sharedResizeMu.Unlock()
			for _, cb := range callbacks {
				cb()
			}
		})
		sharedResizes[stream] = entry
	}
	entry.nextID++
	id := entry.nextID
	entry.listeners[id] = listener
	sharedResizeMu.Unlock()
	return func() {
		sharedResizeMu.Lock()
		current := sharedResizes[stream]
		if current == nil {
			sharedResizeMu.Unlock()
			return
		}
		delete(current.listeners, id)
		if len(current.listeners) == 0 {
			unsub := current.unsub
			delete(sharedResizes, stream)
			sharedResizeMu.Unlock()
			if unsub != nil {
				unsub()
			}
			return
		}
		sharedResizeMu.Unlock()
	}
}

// TerminalSizeState 是 hook 的可观察状态；宿主在 OnChange / 定时器中使用。
type TerminalSizeState struct {
	mu         sync.Mutex
	stream     TerminalSizeStream
	debounceMs int
	columns    int
	rows       int
	resizing   bool
	unsub      func()
	timer      *time.Timer
	onChange   func(TerminalSize)
}

// UseTerminalSize 订阅终端尺寸；debounce 单位毫秒，默认 100。
func UseTerminalSize(stream TerminalSizeStream, debounceMs ...int) *TerminalSizeState {
	debounce := 100
	if len(debounceMs) > 0 {
		debounce = debounceMs[0]
	}
	state := &TerminalSizeState{stream: stream, debounceMs: debounce}
	cols, rows := 0, 0
	if stream != nil {
		cols, rows = stream.Size()
	}
	if cols == 0 {
		cols = defaultTerminalCols
	}
	if rows == 0 {
		rows = defaultTerminalRows
	}
	state.columns, state.rows = cols, rows
	if stream != nil {
		state.unsub = subscribeResize(stream, state.handleResize)
	}
	return state
}

func (s *TerminalSizeState) handleResize() {
	s.mu.Lock()
	s.resizing = true
	if s.timer != nil {
		s.timer.Stop()
	}
	s.timer = time.AfterFunc(time.Duration(s.debounceMs)*time.Millisecond, func() {
		s.mu.Lock()
		cols, rows := 0, 0
		if s.stream != nil {
			cols, rows = s.stream.Size()
		}
		if cols == 0 {
			cols = defaultTerminalCols
		}
		if rows == 0 {
			rows = defaultTerminalRows
		}
		s.columns = cols
		s.rows = rows
		s.resizing = false
		snapshot := TerminalSize{Columns: s.columns, Rows: s.rows, IsResizing: s.resizing}
		cb := s.onChange
		s.mu.Unlock()
		if cb != nil {
			cb(snapshot)
		}
	})
	snapshot := TerminalSize{Columns: s.columns, Rows: s.rows, IsResizing: s.resizing}
	cb := s.onChange
	s.mu.Unlock()
	if cb != nil {
		cb(snapshot)
	}
}

// OnChange 注册状态变化回调（对应宿主重渲染）。
func (s *TerminalSizeState) OnChange(callback func(TerminalSize)) {
	s.mu.Lock()
	s.onChange = callback
	s.mu.Unlock()
}

// Size 返回当前尺寸快照。
func (s *TerminalSizeState) Size() TerminalSize {
	s.mu.Lock()
	defer s.mu.Unlock()
	return TerminalSize{Columns: s.columns, Rows: s.rows, IsResizing: s.resizing}
}

// Close 退订 resize 监听并取消计时器（对应卸载清理）。
func (s *TerminalSizeState) Close() {
	s.mu.Lock()
	unsub := s.unsub
	s.unsub = nil
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.mu.Unlock()
	if unsub != nil {
		unsub()
	}
}
