// 按键→帧延迟环形采样，由 TNT_KEY_PERF=1 开启：状态行打印 last/avg/max，
// 让慢环境自己暴露出来，而不是再盲修一轮。
// 来源：extensions/cli/src/ui/utils/keyPerf.ts
package utils

import (
	"fmt"
	"math"
	"os"
	"sync"
	"time"
)

const keyPerfRingSize = 32

var (
	keyPerfMu      sync.Mutex
	keyPerfRing    []float64
	keyPerfLast    float64
	keyPerfLastMs  float64
	keyPerfMaxMs   float64
	keyPerfEnabled *bool
)

// KeyPerfEnabled 报告是否开启按键延迟采样（读取并缓存 TNT_KEY_PERF=1）。
func KeyPerfEnabled() bool {
	keyPerfMu.Lock()
	defer keyPerfMu.Unlock()
	if keyPerfEnabled == nil {
		value := os.Getenv("TNT_KEY_PERF") == "1"
		keyPerfEnabled = &value
	}
	return *keyPerfEnabled
}

// KeyPerfMark 记录原始按键到达的时刻；下一次 Settle 关闭一个样本。
func KeyPerfMark() {
	if !KeyPerfEnabled() {
		return
	}
	keyPerfMu.Lock()
	keyPerfLast = keyPerfNowMs()
	keyPerfMu.Unlock()
}

// KeyPerfSettle 结束上一次 Mark 打开的样本；没有 Mark 时安全返回。
func KeyPerfSettle() {
	if !KeyPerfEnabled() {
		return
	}
	keyPerfMu.Lock()
	defer keyPerfMu.Unlock()
	if keyPerfLast == 0 {
		return
	}
	delta := keyPerfNowMs() - keyPerfLast
	keyPerfLast = 0
	// last 同时充当标记时间戳，这里必须清零；摘要要显示的是延迟，不是时间戳。
	keyPerfLastMs = delta
	keyPerfRing = append(keyPerfRing, delta)
	if len(keyPerfRing) > keyPerfRingSize {
		keyPerfRing = keyPerfRing[1:]
	}
	if delta > keyPerfMaxMs {
		keyPerfMaxMs = delta
	}
}

// KeyPerfSummary 返回状态行的一行摘要（last / avg / max，单位毫秒）；未开启或无样本时为 nil。
func KeyPerfSummary() *string {
	if !KeyPerfEnabled() {
		return nil
	}
	keyPerfMu.Lock()
	defer keyPerfMu.Unlock()
	if len(keyPerfRing) == 0 {
		return nil
	}
	sum := 0.0
	for _, value := range keyPerfRing {
		sum += value
	}
	avg := sum / float64(len(keyPerfRing))
	// shortcut: 文案沿用 TS 的中文原文，缺少 i18n key（建议 ui.keyPerf.summary）；
	// 待 internal/core/i18n 字典补齐 zh-CN + en 后改为 i18n.T。
	text := fmt.Sprintf("⚡%sms 均%sms 峰%sms",
		formatPerfMs(keyPerfLastMs), formatPerfMs(avg), formatPerfMs(keyPerfMaxMs))
	return &text
}

// formatPerfMs 模拟 JS 的 toFixed(0)：四舍五入到整数毫秒。
func formatPerfMs(value float64) string {
	return fmt.Sprintf("%.0f", math.Round(value))
}

// keyPerfNowMs 是单调毫秒时钟（对应 performance.now()），测试可替换。
var keyPerfNowMs = func() float64 {
	return float64(time.Now().UnixNano()) / 1e6
}
