// 回合时间提醒：回合开始时注入一次当前时间与运行时长，此后每满一个间隔再提醒。
// 显示时间来自墙钟，运行时长来自单调时钟，系统时钟回拨不会让时长倒退。
//
// 来源：core/util/timeContext.ts
package util

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// TimeReminderIntervalMs 是两次提醒之间的默认运行时长。
const TimeReminderIntervalMs int64 = 60 * 60 * 1000

// TurnTimeInjectorOptions 是 TurnTimeInjector 的时钟与间隔配置。
type TurnTimeInjectorOptions struct {
	Now        func() int64
	Monotonic  func() int64
	IntervalMs int64
	TimeZone   string
}

// TurnTimeReminder 是一次到期的提醒。
type TurnTimeReminder struct {
	Text      string
	ElapsedMs int64
}

// ResolveLocalTimeZone 返回系统 IANA 时区，识别不出时回退 UTC。
func ResolveLocalTimeZone() string {
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" {
		return tz
	}
	// Linux 上 /etc/localtime 通常是指向 tzdata 的符号链接。
	if target, err := os.Readlink("/etc/localtime"); err == nil {
		const marker = "/zoneinfo/"
		if idx := strings.LastIndex(target, marker); idx >= 0 {
			return target[idx+len(marker):]
		}
	}
	return "UTC"
}

func effectiveTimeZone(requested string) string {
	zone := requested
	if zone == "" {
		zone = ResolveLocalTimeZone()
	}
	if _, err := time.LoadLocation(zone); err != nil {
		return "UTC"
	}
	return zone
}

// FormatLocalTimestamp 把时间格式化为指定时区的 YYYY-MM-DD HH:mm。
func FormatLocalTimestamp(date time.Time, timeZone string) string {
	zone := effectiveTimeZone(timeZone)
	loc, err := time.LoadLocation(zone)
	if err != nil {
		loc = time.UTC
	}
	return date.In(loc).Format("2006-01-02 15:04")
}

// FormatTurnRuntime 把运行毫秒格式化为简短的分/小时描述。
func FormatTurnRuntime(elapsedMs int64) string {
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	totalMinutes := int64(elapsedMs / 60_000)
	if totalMinutes < 1 {
		return "under 1 minute"
	}
	if totalMinutes < 60 {
		if totalMinutes == 1 {
			return "1 minute"
		}
		return fmt.Sprintf("%d minutes", totalMinutes)
	}
	hours := totalMinutes / 60
	minutes := totalMinutes % 60
	hourPart := fmt.Sprintf("%d hours", hours)
	if hours == 1 {
		hourPart = "1 hour"
	}
	if minutes == 0 {
		return hourPart
	}
	if minutes == 1 {
		return hourPart + " 1 minute"
	}
	return fmt.Sprintf("%s %d minutes", hourPart, minutes)
}

// BuildTurnTimeReminderText 构造注入请求尾部的提醒文案。
func BuildTurnTimeReminderText(date time.Time, elapsedMs int64, timeZone string) string {
	zone := effectiveTimeZone(timeZone)
	return fmt.Sprintf("Current time: %s %s. This turn has been running for %s.",
		FormatLocalTimestamp(date, zone), zone, FormatTurnRuntime(elapsedMs))
}

// TurnTimeInjector 在回合开始与每个完整间隔点产出提醒。
type TurnTimeInjector struct {
	mu             sync.Mutex
	now            func() int64
	monotonic      func() int64
	intervalMs     int64
	timeZone       string
	turnStartedAt  *int64
	nextDueElapsed int64
}

var processStart = time.Now()

func defaultMonotonic() int64 {
	return time.Since(processStart).Milliseconds()
}

// NewTurnTimeInjector 创建注入器；opts 为 nil 时使用默认时钟与 1 小时间隔。
func NewTurnTimeInjector(opts *TurnTimeInjectorOptions) *TurnTimeInjector {
	injector := &TurnTimeInjector{
		now:        func() int64 { return time.Now().UnixMilli() },
		monotonic:  defaultMonotonic,
		intervalMs: TimeReminderIntervalMs,
	}
	if opts != nil {
		if opts.Now != nil {
			injector.now = opts.Now
		}
		if opts.Monotonic != nil {
			injector.monotonic = opts.Monotonic
		}
		if opts.IntervalMs > 0 {
			injector.intervalMs = opts.IntervalMs
		}
		injector.timeZone = opts.TimeZone
	}
	return injector
}

// StartTurn 开始新回合：下一次 Due 调用会发出回合开始提醒。
func (t *TurnTimeInjector) StartTurn() {
	t.mu.Lock()
	defer t.mu.Unlock()
	started := t.monotonic()
	t.turnStartedAt = &started
	t.nextDueElapsed = 0
}

// ElapsedMs 返回当前回合已运行的毫秒数；回合未开始返回 nil。
func (t *TurnTimeInjector) ElapsedMs() *int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.turnStartedAt == nil {
		return nil
	}
	elapsed := t.monotonic() - *t.turnStartedAt
	if elapsed < 0 {
		elapsed = 0
	}
	return &elapsed
}

// Due 返回到期的下一条提醒；未到期返回 nil。
func (t *TurnTimeInjector) Due() *TurnTimeReminder {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.turnStartedAt == nil {
		return nil
	}
	elapsedMs := t.monotonic() - *t.turnStartedAt
	if elapsedMs < 0 {
		elapsedMs = 0
	}
	if elapsedMs < t.nextDueElapsed {
		return nil
	}
	t.nextDueElapsed = (elapsedMs/t.intervalMs + 1) * t.intervalMs
	return &TurnTimeReminder{
		Text:      BuildTurnTimeReminderText(time.UnixMilli(t.now()), elapsedMs, t.timeZone),
		ElapsedMs: elapsedMs,
	}
}

// EndTurn 结束回合；在重新 StartTurn 之前 Due 返回 nil。
func (t *TurnTimeInjector) EndTurn() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.turnStartedAt = nil
	t.nextDueElapsed = 0
}
