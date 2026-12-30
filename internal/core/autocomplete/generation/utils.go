// 生成流计时辅助：超过最大处理时间后停止上游生成。
// 来源：core/autocomplete/generation/utils.ts
package generation

import (
	"iter"
	"time"
)

// nowFunc 可被测试替换，对应 TS 里伪造 Date.now 的用法。
var nowFunc = time.Now

// StopAfterMaxProcessingTime 在流上透传分片，每 10 个分片检查一次总耗时；
// 超过 maxTimeMs（负数表示不设超时）时调用 fullStop 并提前结束。
func StopAfterMaxProcessingTime(stream iter.Seq[string], maxTimeMs int, fullStop func()) iter.Seq[string] {
	return func(yield func(string) bool) {
		startTime := nowFunc()
		const checkInterval = 10
		chunkCount := 0

		for chunk := range stream {
			if !yield(chunk) {
				return
			}
			chunkCount++
			if chunkCount%checkInterval == 0 && maxTimeMs >= 0 {
				if nowFunc().Sub(startTime) > time.Duration(maxTimeMs)*time.Millisecond {
					if fullStop != nil {
						fullStop()
					}
					return
				}
			}
		}
	}
}
