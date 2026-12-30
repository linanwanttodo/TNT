// 向 TUI 送按键并等待它产出那一帧（重试几次，防止提交中的输入被吞）。
//
// Deliver keystrokes to an ink tree and wait for the frame they must produce.
//
// `ink-testing-library`'s mock stdin can swallow a write that lands while React
// is still committing the previous update; on a loaded Windows runner that is a
// dropped byte roughly one run in three, and the assertion then reads like a
// broken feature when only the delivery was broken. A terminal re-sends what got
// missed, so this does too - at most three times, and it still fails with the
// last frame when the behaviour itself is wrong.
//
// `keys` is written in one burst when it is an array: two Escapes inside the
// 500ms window a double press is defined by cannot be separated by a wait.
//
// 来源：extensions/cli/test-utils/renderPress.ts
package test_utils

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PressTarget 是能接收按键并给上一帧的界面（对应 ink-testing-library 的 render 结果）。
type PressTarget interface {
	WriteKey(key string)
	LastFrame() (string, bool)
}

// PressOptions 是重试次数与每次投递后的等待。
type PressOptions struct {
	Attempts  int
	DeliverMs int
}

// Tick 暂停 ms 毫秒，默认 80ms。
func Tick(ms int) {
	if ms == 0 {
		ms = 80
	}
	time.Sleep(time.Duration(ms) * time.Millisecond)
}

func normalizeKeys(keys any) []string {
	switch value := keys.(type) {
	case string:
		return []string{value}
	case []string:
		return value
	default:
		return []string{}
	}
}

func firstLine(frame string) string {
	lines := strings.Split(frame, "\n")
	if len(lines) == 0 || lines[0] == "" {
		return "(empty)"
	}
	return lines[0]
}

// PressUntil 投递 keys 直到 want(frame) 为真；最多 attempts 次，仍失败报最后帧。
func PressUntil(tree PressTarget, keys any, want func(string) bool, options PressOptions) (string, error) {
	attempts := options.Attempts
	if attempts == 0 {
		attempts = 3
	}
	deliverMs := options.DeliverMs
	if deliverMs == 0 {
		deliverMs = 1500
	}
	lastFrame := ""
	keyList := normalizeKeys(keys)
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			Tick(150)
		}
		for _, key := range keyList {
			tree.WriteKey(key)
		}
		deadline := time.Now().Add(time.Duration(deliverMs) * time.Millisecond)
		for time.Now().Before(deadline) {
			if frame, ok := tree.LastFrame(); ok {
				lastFrame = frame
			} else {
				lastFrame = ""
			}
			if want(lastFrame) {
				return lastFrame, nil
			}
			Tick(25)
		}
	}
	encoded, _ := json.Marshal(keys)
	return "", fmt.Errorf(
		"keystroke %s never produced its frame within %d deliveries\n  last frame: %s",
		string(encoded), attempts, firstLine(lastFrame),
	)
}

// PressUntilMet 是同一套投递循环，等待的是帧里看不见的条件（回调、填好的列表）。
func PressUntilMet(tree PressTarget, keys any, met func() bool, options PressOptions) error {
	attempts := options.Attempts
	if attempts == 0 {
		attempts = 3
	}
	deliverMs := options.DeliverMs
	if deliverMs == 0 {
		deliverMs = 1500
	}
	keyList := normalizeKeys(keys)
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			Tick(150)
		}
		for _, key := range keyList {
			tree.WriteKey(key)
		}
		deadline := time.Now().Add(time.Duration(deliverMs) * time.Millisecond)
		for time.Now().Before(deadline) {
			if met() {
				return nil
			}
			Tick(25)
		}
	}
	frame, _ := tree.LastFrame()
	encoded, _ := json.Marshal(keys)
	return fmt.Errorf(
		"keystroke %s never produced its effect within %d deliveries\n  last frame: %s",
		string(encoded), attempts, firstLine(frame),
	)
}

// Until 轮询一个自行结算的条件（不发键）。
func Until(want func() bool, timeoutMs int) {
	if timeoutMs == 0 {
		timeoutMs = 4000
	}
	deadline := time.Now().Add(time.Duration(timeoutMs) * time.Millisecond)
	for !want() && time.Now().Before(deadline) {
		Tick(25)
	}
}

// TypeIntoField 输入文本并确认它到达了。
//
// 已输入的文本不能像按键那样重发（缓冲区会追加），所以重试前先清空字段
// （Ctrl+U），再写一次。这里失败说明按键丢了，而不是让后面的断言报占位符。
func TypeIntoField(tree PressTarget, text string, want func(string) bool, options PressOptions) (string, error) {
	if want == nil {
		want = func(frame string) bool { return strings.Contains(frame, text) }
	}
	attempts := options.Attempts
	if attempts == 0 {
		attempts = 3
	}
	deliverMs := options.DeliverMs
	if deliverMs == 0 {
		deliverMs = 1500
	}
	lastFrame := ""
	for attempt := 0; attempt < attempts; attempt++ {
		if attempt > 0 {
			tree.WriteKey("\u0015")
			Tick(150)
		}
		tree.WriteKey(text)
		deadline := time.Now().Add(time.Duration(deliverMs) * time.Millisecond)
		for time.Now().Before(deadline) {
			if frame, ok := tree.LastFrame(); ok {
				lastFrame = frame
			} else {
				lastFrame = ""
			}
			if want(lastFrame) {
				return lastFrame, nil
			}
			Tick(25)
		}
	}
	encoded, _ := json.Marshal(text)
	return "", fmt.Errorf(
		"typing %s never reached the field within %d deliveries\n  last frame: %s",
		string(encoded), attempts, firstLine(lastFrame),
	)
}
