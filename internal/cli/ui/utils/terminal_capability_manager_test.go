// 终端能力探测测试：用假终端替换 stdin/stdout，喂入真实终端的回复串。
// 来源：extensions/cli/src/ui/utils/terminalCapabilityManager.test.ts
package utils

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeCapabilityTerminal 替换探测使用的终端流：stdin 由测试写入回答，stdout 只记录探测写了什么。
type fakeCapabilityTerminal struct {
	mu          sync.Mutex
	writes      []string
	raw         bool
	onData      func(string)
	listenerCnt int
	writeSignal chan struct{}
}

func newFakeCapabilityTerminal() *fakeCapabilityTerminal {
	return &fakeCapabilityTerminal{writeSignal: make(chan struct{}, 16)}
}

func (f *fakeCapabilityTerminal) StdinIsTTY() bool  { return true }
func (f *fakeCapabilityTerminal) StdoutIsTTY() bool { return true }

func (f *fakeCapabilityTerminal) WriteRaw(data string) error {
	f.mu.Lock()
	f.writes = append(f.writes, data)
	f.mu.Unlock()
	select {
	case f.writeSignal <- struct{}{}:
	default:
	}
	return nil
}

func (f *fakeCapabilityTerminal) Listen(onData func(chunk string)) func() {
	f.mu.Lock()
	f.onData = onData
	f.listenerCnt++
	f.mu.Unlock()
	return func() {
		f.mu.Lock()
		f.onData = nil
		f.listenerCnt--
		f.mu.Unlock()
	}
}

func (f *fakeCapabilityTerminal) SetRawMode(raw bool) {
	f.mu.Lock()
	f.raw = raw
	f.mu.Unlock()
}

func (f *fakeCapabilityTerminal) IsRaw() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.raw
}

func (f *fakeCapabilityTerminal) emit(chunk string) {
	f.mu.Lock()
	callback := f.onData
	f.mu.Unlock()
	if callback != nil {
		callback(chunk)
	}
}

func (f *fakeCapabilityTerminal) writeCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.writes)
}

func (f *fakeCapabilityTerminal) listenerCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listenerCnt
}

const vteAnswerSet = "\x1bP>|VTE(8400)\x1b\\" +
	// 歧义宽度探测的光标位置报告：第 3 列 -> 两格宽。
	"\x1b[1;3R" +
	// 主设备属性，五个字段，正是 VTE 的回复。
	"\x1b[?61;1;21;22;28c"

func withFakeTerminal(t *testing.T) *fakeCapabilityTerminal {
	t.Helper()
	fake := newFakeCapabilityTerminal()
	original := activeCapabilityTerminal
	activeCapabilityTerminal = fake
	ResetTerminalCapabilityManagerForTesting()
	t.Cleanup(func() {
		activeCapabilityTerminal = original
		ResetTerminalCapabilityManagerForTesting()
	})
	return fake
}

func TestTerminalCapabilityManagerDetectCapabilities(t *testing.T) {
	t.Run("reads a multi-field device attributes reply as the sentinel", func(t *testing.T) {
		fake := withFakeTerminal(t)

		done := make(chan struct{})
		go func() {
			_ = TerminalCapabilityManager.DetectCapabilities()
			close(done)
		}()

		// 等探测把查询写出去（写之前 Listen 已登记）。
		select {
		case <-fake.writeSignal:
		case <-time.After(time.Second):
			t.Fatal("probe never wrote its queries")
		}
		fake.mu.Lock()
		allWrites := strings.Join(fake.writes, "")
		fake.mu.Unlock()
		if !strings.Contains(allWrites, "\x1b[c") {
			t.Fatalf("probe writes = %q, want device attributes query", allWrites)
		}

		startedAt := time.Now()
		fake.emit(vteAnswerSet)
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("detection did not finish")
		}
		elapsed := time.Since(startedAt)

		// 旧正则只匹配一两个字段，真实回复永远触发不了哨兵，探测要白等整个超时。
		if elapsed >= 300*time.Millisecond {
			t.Fatalf("detection took %v, want < 300ms", elapsed)
		}
		if got := TerminalCapabilityManager.GetTerminalName(); got != "VTE(8400)" {
			t.Fatalf("terminal name = %q, want VTE(8400)", got)
		}
		if !TerminalCapabilityManager.AreAmbiguousCharactersWide() {
			t.Fatal("ambiguous characters should be wide")
		}
		if got := fake.listenerCount(); got != 0 {
			t.Fatalf("listenerCount = %d, want 0", got)
		}
		if fake.IsRaw() {
			t.Fatal("raw mode should be restored")
		}
	})

	t.Run("resolves on the timeout when the terminal answers nothing", func(t *testing.T) {
		_ = withFakeTerminal(t)

		done := make(chan struct{})
		startedAt := time.Now()
		go func() {
			_ = TerminalCapabilityManager.DetectCapabilities()
			close(done)
		}()

		// TS 用 fake timers 在 299ms/300ms 处断言；Go 侧用真实计时器验证窗口下界与完成。
		time.Sleep(250 * time.Millisecond)
		select {
		case <-done:
			t.Fatalf("detection settled early at %v, want ~300ms", time.Since(startedAt))
		default:
		}

		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("detection did not settle on timeout")
		}
		elapsed := time.Since(startedAt)
		if elapsed < 280*time.Millisecond {
			t.Fatalf("detection settled at %v, want >= 300ms window", elapsed)
		}
	})
}
