// 括号粘贴状态机：从 TextBuffer 拆出来的粘贴缓冲、静默刷新与兜底插入逻辑。
// 来源：extensions/cli/src/ui/utils/pasteMode.ts
package utils

import (
	"sync"
	"time"
	"unicode/utf8"
)

// PasteSilenceMs 是粘贴模式等待后续载荷的时长；载荷的结束标记通常几毫秒内到达，
// 窗口过期只发生在标记丢失（被终端合并进后续读取，或被回复过滤器吃掉）时，
// 此时必须把缓冲吐出来，而不是永远悄悄扣住键盘。
const PasteSilenceMs = 250

// hasNonAscii 报告文本是否含任意非 ASCII 字节（IME 提交、CJK 等）。
func hasNonAscii(text string) bool {
	for i := 0; i < len(text); i++ {
		if text[i] > 0x7f {
			return true
		}
	}
	return false
}

// isKeystrokePayload 判断载荷是否形似单次按键：一个字符且不是换行。
// 真正的粘贴分块是多字符读取；卡住的粘贴模式会把每次按键都缓冲并重设静默计时器，
// 导致连续打字在停顿前完全看不见。
func isKeystrokePayload(text string) bool {
	return utf8.RuneCountInString(text) == 1 && text != "\n" && text != "\r"
}

// PasteModeHandler 是括号粘贴状态机。
//
// 标记按位置匹配而不是整串相等：终端会合并读取、Ink 只在 ESC 处切分，
// 结束标记常粘着周围文本到达；按整串匹配会把粘着的结束标记吞进粘贴载荷，
// 让粘贴模式扣住键盘永远不放。
//
// 多字符 ASCII 载荷在粘贴模式打开时静默缓冲，静默计时器在结束标记丢失时兜底刷新；
// 单次按键与非 ASCII（IME）立即插入，避免卡住的粘贴模式吞掉键盘。
// 标记之外的文本立即插入，由调用方决定插入如何落地。
type PasteModeHandler struct {
	insert          func(text string)
	collapse        func(buffered string) string
	clearRapidTimer func()
	onChange        func()

	mu           sync.Mutex
	inPasteMode  bool
	pasteBuffer  string
	silenceTimer *time.Timer
}

// NewPasteModeHandler 创建处理器。
//
// insert 插入文本；collapse 把超过阈值的粘贴折叠成占位符并返回；
// clearRapidTimer 清理调用方的连击计时器；onChange 在异步静默刷新改变可见缓冲时触发。
func NewPasteModeHandler(
	insert func(text string),
	collapse func(buffered string) string,
	clearRapidTimer func(),
	onChange ...func(),
) *PasteModeHandler {
	handler := &PasteModeHandler{
		insert:          insert,
		collapse:        collapse,
		clearRapidTimer: clearRapidTimer,
		onChange:        func() {},
	}
	if len(onChange) > 0 && onChange[0] != nil {
		handler.onChange = onChange[0]
	}
	if handler.clearRapidTimer == nil {
		handler.clearRapidTimer = func() {}
	}
	return handler
}

// InPasteMode 报告是否处于粘贴模式。
func (h *PasteModeHandler) InPasteMode() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.inPasteMode
}

// Buffer 返回当前粘贴缓冲的内容。
func (h *PasteModeHandler) Buffer() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pasteBuffer
}

// Consume 消费一个输入事件。返回 true 表示事件由粘贴模式接管（调用方跳过按键处理），
// false 表示是普通输入，由调用方自己处理。
func (h *PasteModeHandler) Consume(input string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()

	rest := input
	consumed := false

	for rest != "" {
		marker := FirstPasteMarker(rest)
		if marker == nil {
			if h.inPasteMode {
				h.takePayloadLocked(rest)
				consumed = true
			} else if consumed {
				// 紧跟在已刷新结束标记之后的文本按普通输入插入。
				h.insert(rest)
				consumed = true
			}
			// 其余是普通输入：与粘贴无关，由调用方的按键处理接管。
			break
		}

		before := rest[:marker.At]
		rest = rest[marker.At+marker.Length:]

		if before != "" {
			if h.inPasteMode {
				h.takePayloadLocked(before)
			} else {
				h.insert(before)
			}
		}

		if marker.Kind == "start" {
			h.enterLocked()
		} else {
			h.exitLocked()
		}
		consumed = true
	}

	return consumed
}

// Flush 强制把待处理的粘贴写入文本（例如 Enter 提交之前）；返回是否有待刷新内容。
func (h *PasteModeHandler) Flush() bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.inPasteMode {
		return false
	}
	h.exitLocked()
	return true
}

func (h *PasteModeHandler) takePayloadLocked(text string) {
	// 非 ASCII（IME）与单次按键立即插入，避免卡住的粘贴模式吞键盘或每次按键都重设静默计时器。
	if hasNonAscii(text) || isKeystrokePayload(text) {
		h.insert(text)
		return
	}
	h.pasteBuffer += text
	h.armSilenceTimerLocked()
}

func (h *PasteModeHandler) enterLocked() {
	if h.inPasteMode {
		// 粘贴模式已打开时又来一个开始标记：说明上一段载荷的结束标记没到，
		// 先把旧内容吐出来，而不是连同新缓冲一起丢掉。
		h.exitLocked()
	}
	h.clearRapidTimer()
	h.inPasteMode = true
	h.pasteBuffer = ""
	h.armSilenceTimerLocked()
}

func (h *PasteModeHandler) exitLocked() {
	h.clearSilenceTimerLocked()
	h.inPasteMode = false

	buffered := h.pasteBuffer
	h.pasteBuffer = ""
	if buffered == "" {
		return
	}

	if ShouldCollapsePaste(buffered) {
		h.insert(h.collapse(buffered))
	} else {
		h.insert(buffered)
	}
}

func (h *PasteModeHandler) armSilenceTimerLocked() {
	h.clearSilenceTimerLocked()
	h.silenceTimer = time.AfterFunc(PasteSilenceMs*time.Millisecond, func() {
		h.mu.Lock()
		h.silenceTimer = nil
		if !h.inPasteMode {
			h.mu.Unlock()
			return
		}
		h.exitLocked()
		onChange := h.onChange
		h.mu.Unlock()
		// 静默刷新发生在输入路径之外，不通知的话界面要等下一次按键才更新，
		// 看起来像输入框卡住了。
		onChange()
	})
}

func (h *PasteModeHandler) clearSilenceTimerLocked() {
	if h.silenceTimer == nil {
		return
	}
	h.silenceTimer.Stop()
	h.silenceTimer = nil
}

// Clear 丢弃半截粘贴（例如输入框被清空时）。
func (h *PasteModeHandler) Clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.clearSilenceTimerLocked()
	h.inPasteMode = false
	h.pasteBuffer = ""
}
