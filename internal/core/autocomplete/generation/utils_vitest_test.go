// 生成流超时辅助测试（翻译自 core/autocomplete/generation/utils.vitest.ts）。
//
// 来源：core/autocomplete/generation/utils.vitest.ts
package generation

import (
	"fmt"
	"iter"
	"sync/atomic"
	"testing"
	"time"
)

func createMockStream(chunks []string) iter.Seq[string] {
	return func(yield func(string) bool) {
		for _, chunk := range chunks {
			if !yield(chunk) {
				return
			}
		}
	}
}

func streamToString(t *testing.T, stream iter.Seq[string]) string {
	t.Helper()
	result := ""
	for chunk := range stream {
		result += chunk
	}
	return result
}

func TestStopAfterMaxProcessingTimeYieldsAllChunksWhenMaxTimeNotReached(t *testing.T) {
	mockStream := createMockStream([]string{"Hello", " world", "!"})
	var stopped atomic.Bool
	result := StopAfterMaxProcessingTime(mockStream, 1000, func() { stopped.Store(true) })

	output := streamToString(t, result)
	if output != "Hello world!" {
		t.Fatalf("output = %q, want %q", output, "Hello world!")
	}
	if stopped.Load() {
		t.Fatal("fullStop was called")
	}
}

func TestStopAfterMaxProcessingTimeStopsAfterMaxTimeReached(t *testing.T) {
	var currentTimeMs atomic.Int64
	originalNow := nowFunc
	nowFunc = func() time.Time { return time.UnixMilli(currentTimeMs.Load()) }
	t.Cleanup(func() { nowFunc = originalNow })

	controlled := func(yield func(string) bool) {
		for i := 0; i < 100; i++ {
			if i == 10 {
				// 产出 10 个分片后模拟时间超过限制
				currentTimeMs.Store(1000)
			}
			if !yield(fmt.Sprintf("chunk-%d", i)) {
				return
			}
		}
	}

	stopped := false
	transformed := StopAfterMaxProcessingTime(controlled, 500, func() { stopped = true })

	var outputs []string
	for chunk := range transformed {
		outputs = append(outputs, chunk)
	}
	if len(outputs) >= 100 {
		t.Fatalf("outputs length = %d, want < 100", len(outputs))
	}
	if len(outputs) < 10 {
		t.Fatalf("outputs length = %d, want >= 10", len(outputs))
	}
	if !stopped {
		t.Fatal("fullStop was not called")
	}
}

func TestStopAfterMaxProcessingTimeChecksTimePeriodically(t *testing.T) {
	chunks := make([]string, 100)
	for i := range chunks {
		chunks[i] = "x"
	}
	mockStream := createMockStream(chunks)
	stopped := false

	originalNow := nowFunc
	nowCalls := 0
	nowFunc = func() time.Time {
		nowCalls++
		return originalNow()
	}
	t.Cleanup(func() { nowFunc = originalNow })

	_ = streamToString(t, StopAfterMaxProcessingTime(mockStream, 10000, func() { stopped = true }))

	if nowCalls < 1 || nowCalls > 15 {
		t.Fatalf("now() called %d times, want between 1 and 15", nowCalls)
	}
	if stopped {
		t.Fatal("fullStop was called")
	}
}

func TestStopAfterMaxProcessingTimeHandlesEmptyStream(t *testing.T) {
	mockStream := createMockStream(nil)
	stopped := false
	result := StopAfterMaxProcessingTime(mockStream, 1000, func() { stopped = true })

	output := streamToString(t, result)
	if output != "" {
		t.Fatalf("output = %q, want empty", output)
	}
	if stopped {
		t.Fatal("fullStop was called")
	}
}

func TestStopAfterMaxProcessingTimePassesThroughAllChunksWithoutTimeout(t *testing.T) {
	chunks := make([]string, 100)
	for i := range chunks {
		chunks[i] = "test chunk"
	}
	mockStream := createMockStream(chunks)
	stopped := false
	// -1 对应 TS 测试里的 undefined（不设超时）
	result := StopAfterMaxProcessingTime(mockStream, -1, func() { stopped = true })

	processed := collectSeq(result)
	if len(processed) != len(chunks) {
		t.Fatalf("processed length = %d, want %d", len(processed), len(chunks))
	}
	if stopped {
		t.Fatal("fullStop was called")
	}
}
