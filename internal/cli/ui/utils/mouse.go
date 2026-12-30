// 终端鼠标上报解析：仅在应用请求后才收到序列，使用 SGR 形式
// （\x1b[<b;x;yM）以便区分按下/松开并支持超过 223 列的坐标。
//
// 同时请求 button-event tracking（1002）与 click tracking（1000）：
// 少了前者按住按钮时的移动不会上报，拖拽就无法与点击区分。
// 来源：extensions/cli/src/ui/utils/mouse.ts
package utils

import (
	"regexp"
	"strconv"
	"strings"
)

// MouseEnable / MouseDisable 是开启与关闭鼠标上报的终端序列。
const (
	MouseEnable  = "\x1b[?1000h\x1b[?1002h\x1b[?1006h\x1b[?1004h"
	MouseDisable = "\x1b[?1000l\x1b[?1002l\x1b[?1006l\x1b[?1004l"
)

const (
	sgrPrefix = "\x1b[<"
	maxBuffer = 4096
)

// MouseEventName 是解析后的鼠标事件名称。
type MouseEventName string

const (
	MouseLeftPress   MouseEventName = "left-press"
	MouseLeftRelease MouseEventName = "left-release"
	MouseRightPress  MouseEventName = "right-press"
	MouseMiddlePress MouseEventName = "middle-press"
	MouseScrollUp    MouseEventName = "scroll-up"
	MouseScrollDown  MouseEventName = "scroll-down"
	MouseLeftDrag    MouseEventName = "left-drag"
	MouseMiddleDrag  MouseEventName = "middle-drag"
	MouseRightDrag   MouseEventName = "right-drag"
	MouseMove        MouseEventName = "move"
	MouseFocusIn     MouseEventName = "focus-in"
	MouseFocusOut    MouseEventName = "focus-out"
)

// MouseEvent 是一次解析后的鼠标/焦点事件；col/row 为 1 起始的终端坐标。
type MouseEvent struct {
	Name  MouseEventName `json:"name"`
	Col   int            `json:"col"`
	Row   int            `json:"row"`
	Ctrl  bool           `json:"ctrl"`
	Meta  bool           `json:"meta"`
	Shift bool           `json:"shift"`
}

const (
	focusIn  = "\x1b[I"
	focusOut = "\x1b[O"
)

func focusEvent(name MouseEventName) MouseEvent {
	return MouseEvent{Name: name}
}

// eventName 把 SGR 按钮码映射为事件名；无法映射时返回空串（TS 中为 null）。
func eventName(code int, isRelease bool) MouseEventName {
	if code&64 == 64 {
		if code&32 != 0 {
			return "" // 横向滚轮：忽略
		}
		if code&1 == 0 {
			return MouseScrollUp
		}
		return MouseScrollDown
	}
	if code&32 != 0 {
		held := code & 3
		switch held {
		case 0:
			return MouseLeftDrag
		case 1:
			return MouseMiddleDrag
		case 2:
			return MouseRightDrag
		default:
			return MouseMove
		}
	}
	button := code & 3
	if isRelease {
		switch button {
		case 0:
			return MouseLeftRelease
		case 1:
			return "middle-release"
		case 2:
			return "right-release"
		}
		return ""
	}
	switch button {
	case 0:
		return MouseLeftPress
	case 1:
		return MouseMiddlePress
	case 2:
		return MouseRightPress
	}
	return ""
}

var sgrMousePattern = regexp.MustCompile(`^\x1b\[<(\d+);(\d+);(\d+)([Mm])`)

// ParseSgrMouseEventResult 是 ParseSgrMouseEvent 的结果。
type ParseSgrMouseEventResult struct {
	// Event 为 nil 表示是完整但不关心的事件（如横向滚轮）。
	Event  *MouseEvent
	Length int
}

// ParseSgrMouseEvent 解析 buffer 开头的一个 SGR 鼠标序列；不是序列时返回 nil。
func ParseSgrMouseEvent(buffer string) *ParseSgrMouseEventResult {
	match := sgrMousePattern.FindStringSubmatch(buffer)
	if match == nil {
		return nil
	}

	code, _ := strconv.Atoi(match[1])
	name := eventName(code, match[4] == "m")
	if name == "" {
		return &ParseSgrMouseEventResult{Event: nil, Length: len(match[0])}
	}

	col, _ := strconv.Atoi(match[2])
	row, _ := strconv.Atoi(match[3])
	return &ParseSgrMouseEventResult{
		Event: &MouseEvent{
			Name:  name,
			Col:   col,
			Row:   row,
			Shift: code&4 != 0,
			Meta:  code&8 != 0,
			Ctrl:  code&16 != 0,
		},
		Length: len(match[0]),
	}
}

var sgrTerminatorPattern = regexp.MustCompile(`[Mm]`)

// IsIncompleteMouseSequence 报告 buffer 是否是尚未收全的鼠标序列开头。
func IsIncompleteMouseSequence(buffer string) bool {
	if !strings.HasPrefix(buffer, "\x1b") {
		return false
	}
	if strings.HasPrefix(buffer, sgrPrefix) {
		return !sgrTerminatorPattern.MatchString(buffer) && len(buffer) < 50
	}
	// 单独的 ESC 或 "\x1b[" 仍可能长成 SGR 前缀。
	return strings.HasPrefix(sgrPrefix, buffer) || buffer == "\x1b["
}

// DrainMouseEvents 消费 buffer 头部所有完整事件并返回剩余尾部；
// 无法识别的内容丢弃到下一个 ESC，避免一个杂散字节卡死解析器。
func DrainMouseEvents(buffer string) (events []MouseEvent, rest string) {
	events = []MouseEvent{}
	rest = buffer
	if len(rest) > maxBuffer {
		rest = rest[:maxBuffer]
	}

	for len(rest) > 0 {
		if strings.HasPrefix(rest, focusIn) {
			events = append(events, focusEvent(MouseFocusIn))
			rest = rest[len(focusIn):]
			continue
		}
		if strings.HasPrefix(rest, focusOut) {
			events = append(events, focusEvent(MouseFocusOut))
			rest = rest[len(focusOut):]
			continue
		}
		if parsed := ParseSgrMouseEvent(rest); parsed != nil {
			if parsed.Event != nil {
				events = append(events, *parsed.Event)
			}
			rest = rest[parsed.Length:]
			continue
		}
		if IsIncompleteMouseSequence(rest) {
			break
		}

		nextEscape := strings.Index(rest[1:], "\x1b")
		if nextEscape == -1 {
			rest = ""
		} else {
			rest = rest[nextEscape+1:]
		}
	}

	return events, rest
}

var terminalMousePattern = regexp.MustCompile(`\[<\d+;\d+;\d+[Mm]`)

// IsTerminalMouseSequence 报告 input 是否包含终端鼠标上报——Ink 会把它当可打印输入，
// 输入框据此丢弃，而不是把 "[<64;10;10M" 打进提示词。
func IsTerminalMouseSequence(input string) bool {
	return terminalMousePattern.MatchString(input)
}

// IsJumpHintClick 报告点击是否落在“跳到底部”提示上：提示只存在于 dock 的第一行，
// 坐标是从顶部数的 1 起始行号。
func IsJumpHintClick(event MouseEvent, rows, dockHeight int) bool {
	if dockHeight <= 0 {
		return false
	}
	return event.Row == rows-dockHeight+1
}
