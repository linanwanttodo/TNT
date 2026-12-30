// 最小 5 字段 cron 解析器与带 IANA 时区的下次运行时间计算。
// 支持 * , - / 以及月份/星期英文缩写；无外部依赖。
//
// 来源：core/scheduled/cron.ts
package scheduled

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"
)

var monthNames = map[string]int{
	"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6,
	"jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12,
}

var dayNames = map[string]int{
	"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6,
}

// CronSpec 是解析后的 cron 表达式。
type CronSpec struct {
	Minute        map[int]bool
	Hour          map[int]bool
	DayOfMonth    map[int]bool
	Month         map[int]bool
	DayOfWeek     map[int]bool
	DomRestricted bool
	DowRestricted bool
	Source        string
}

func parseField(field string, minVal, maxVal int, names map[string]int) (map[int]bool, error) {
	out := map[int]bool{}
	for _, part := range strings.Split(field, ",") {
		if part == "" {
			return nil, fmt.Errorf("invalid cron field: %s", field)
		}
		pieces := strings.Split(part, "/")
		rangePart := pieces[0]
		stepPart := ""
		hasStep := len(pieces) > 1
		if hasStep {
			stepPart = pieces[1]
		}
		step := 1
		if hasStep {
			parsed, err := parseCronNumber(stepPart)
			if err != nil || math.Trunc(parsed) != parsed || parsed < 1 {
				return nil, fmt.Errorf("invalid cron step: %s", part)
			}
			step = int(parsed)
		}
		value := func(raw string) (int, error) {
			var n float64
			var err error
			if names != nil {
				if named, ok := names[strings.ToLower(raw)]; ok {
					n = float64(named)
				} else {
					n, err = parseCronNumber(raw)
				}
			} else {
				n, err = parseCronNumber(raw)
			}
			if err != nil || math.Trunc(n) != n || n < float64(minVal) || n > float64(maxVal) {
				return 0, fmt.Errorf("cron value out of range [%d-%d]: %s", minVal, maxVal, raw)
			}
			return int(n), nil
		}
		var lo, hi int
		if rangePart == "*" {
			lo, hi = minVal, maxVal
		} else if strings.Contains(rangePart, "-") {
			bounds := strings.Split(rangePart, "-")
			var err error
			lo, err = value(bounds[0])
			if err != nil {
				return nil, err
			}
			hi, err = value(bounds[1])
			if err != nil {
				return nil, err
			}
			if hi < lo {
				return nil, fmt.Errorf("invalid cron range: %s", part)
			}
		} else {
			v, err := value(rangePart)
			if err != nil {
				return nil, err
			}
			lo, hi = v, v
			if hasStep {
				hi = maxVal // "2/5" 表示从 2 到 max、步长 5
			}
		}
		for v := lo; v <= hi; v += step {
			out[v] = true
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("empty cron field: %s", field)
	}
	return out, nil
}

func parseCronNumber(raw string) (float64, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		// JS Number("") === 0，后续整数/范围校验会决定是否合法。
		return 0, nil
	}
	return strconv.ParseFloat(trimmed, 64)
}

// ParseCron 解析 5 字段 cron 表达式。
func ParseCron(expr string) (*CronSpec, error) {
	fields := strings.Fields(strings.TrimSpace(expr))
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron expression must have 5 fields (minute hour day-of-month month day-of-week): %s", expr)
	}
	minuteField, hourField, domField, monthField, dowField := fields[0], fields[1], fields[2], fields[3], fields[4]
	dayOfWeek, err := parseField(dowField, 0, 7, dayNames)
	if err != nil {
		return nil, err
	}
	if dayOfWeek[7] {
		delete(dayOfWeek, 7)
		dayOfWeek[0] = true
	}
	minute, err := parseField(minuteField, 0, 59, nil)
	if err != nil {
		return nil, err
	}
	hour, err := parseField(hourField, 0, 23, nil)
	if err != nil {
		return nil, err
	}
	dayOfMonth, err := parseField(domField, 1, 31, nil)
	if err != nil {
		return nil, err
	}
	month, err := parseField(monthField, 1, 12, monthNames)
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(expr)
	return &CronSpec{
		Minute:        minute,
		Hour:          hour,
		DayOfMonth:    dayOfMonth,
		Month:         month,
		DayOfWeek:     dayOfWeek,
		DomRestricted: domField != "*",
		DowRestricted: dowField != "*",
		Source:        trimmed,
	}, nil
}

type wallClock struct {
	year, month, day, hour, minute, weekday int
}

func clockOf(at time.Time, timeZone string) wallClock {
	loc, err := time.LoadLocation(timeZone)
	if err != nil {
		loc = time.UTC
	}
	local := at.In(loc)
	return wallClock{
		year:    local.Year(),
		month:   int(local.Month()),
		day:     local.Day(),
		hour:    local.Hour(),
		minute:  local.Minute(),
		weekday: int(local.Weekday()),
	}
}

func cronMatches(spec *CronSpec, w wallClock) bool {
	if !spec.Minute[w.minute] || !spec.Hour[w.hour] || !spec.Month[w.month] {
		return false
	}
	domOk := spec.DayOfMonth[w.day]
	dowOk := spec.DayOfWeek[w.weekday]
	// 标准 cron：dom 与 dow 同时受限时，二者任一匹配即可。
	if spec.DomRestricted && spec.DowRestricted {
		return domOk || dowOk
	}
	return domOk && dowOk
}

func sortedInts(set map[int]bool) []int {
	out := make([]int, 0, len(set))
	for value := range set {
		out = append(out, value)
	}
	sort.Ints(out)
	return out
}

// NextCronRun 返回严格晚于 from 的下一次触发时间（在 timeZone 中计算）。
func NextCronRun(spec *CronSpec, from time.Time, timeZone string) (time.Time, error) {
	// 从下一个整分钟开始，按天向前走，跳过月份或日期永远不会被选中的整天。
	// 2 月 29 日的计划可能远到四年之后，逐分钟扫描代价是数百万次时区转换；
	// 日期过滤让每天只做一次廉价检查。
	startMs := from.Truncate(time.Minute).Add(time.Minute).UnixMilli()
	startClock := clockOf(time.UnixMilli(startMs), timeZone)
	const dayMs int64 = 24 * 60 * 60 * 1000
	dayStartMs := startMs - int64(startClock.hour*60+startClock.minute)*60_000
	hours := sortedInts(spec.Hour)
	minutes := sortedInts(spec.Minute)
	for day := 0; day < 4*366+1; day++ {
		// 用当天正午命名这一天：午夜可能落在夏令时切换的任意一侧。
		noonClock := clockOf(time.UnixMilli(dayStartMs+12*60*60*1000), timeZone)
		if spec.Month[noonClock.month] {
			domOk := spec.DayOfMonth[noonClock.day]
			dowOk := spec.DayOfWeek[noonClock.weekday]
			daySelected := domOk && dowOk
			if spec.DomRestricted && spec.DowRestricted {
				daySelected = domOk || dowOk
			}
			if daySelected {
				for _, hour := range hours {
					for _, minute := range minutes {
						candidateMs := dayStartMs + int64(hour*60+minute)*60_000
						if candidateMs < startMs {
							continue
						}
						candidate := time.UnixMilli(candidateMs)
						if cronMatches(spec, clockOf(candidate, timeZone)) {
							return candidate, nil
						}
					}
				}
			}
		}
		dayStartMs += dayMs
	}
	return time.Time{}, fmt.Errorf("cron expression has no run within a year: %s", spec.Source)
}

// IsValidTimeZone 报告时区名是否可加载。
func IsValidTimeZone(tz string) bool {
	if tz == "" {
		return false
	}
	_, err := time.LoadLocation(tz)
	return err == nil
}
