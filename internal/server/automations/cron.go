// 文件说明：解析并计算 cron 表达式（支持 @every 间隔与标准五字段表达式）的下一次触发时间。
package automations

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Schedule 表示解析后的 cron 表达式：可以是 "@every <时长>" 间隔，
// 也可以是标准的五字段（分、时、日、月、星期）表达式。
type Schedule struct {
	every time.Duration

	minute map[int]bool
	hour   map[int]bool
	dom    map[int]bool
	month  map[int]bool
	dow    map[int]bool

	domStar bool
	dowStar bool
}

// ParseCron 解析简单的 "@every 5m" 时长或五字段 cron 表达式。
func ParseCron(expr string) (*Schedule, error) {
	expr = strings.TrimSpace(expr)
	// 空表达式直接报错。
	if expr == "" {
		return nil, fmt.Errorf("empty cron expression")
	}
	// 处理 @every 形式：解析时长并要求大于零。
	if strings.HasPrefix(expr, "@every") {
		rest := strings.TrimSpace(strings.TrimPrefix(expr, "@every"))
		d, err := time.ParseDuration(rest)
		if err != nil || d <= 0 {
			return nil, fmt.Errorf("invalid @every duration %q", rest)
		}
		return &Schedule{every: d}, nil
	}
	// 其余表达式必须恰好包含五个字段，并逐一解析为分钟、小时、日、月、星期集合。
	fields := strings.Fields(expr)
	if len(fields) != 5 {
		return nil, fmt.Errorf("cron expression must have 5 fields, got %d", len(fields))
	}
	s := &Schedule{}
	var err error
	if s.minute, err = parseCronField(fields[0], 0, 59); err != nil {
		return nil, fmt.Errorf("minute: %w", err)
	}
	if s.hour, err = parseCronField(fields[1], 0, 23); err != nil {
		return nil, fmt.Errorf("hour: %w", err)
	}
	if s.dom, err = parseCronField(fields[2], 1, 31); err != nil {
		return nil, fmt.Errorf("day of month: %w", err)
	}
	if s.month, err = parseCronField(fields[3], 1, 12); err != nil {
		return nil, fmt.Errorf("month: %w", err)
	}
	if s.dow, err = parseCronField(fields[4], 0, 7); err != nil {
		return nil, fmt.Errorf("day of week: %w", err)
	}
	// 记录“日”和“星期”字段是否为通配符，用于后续匹配规则。
	s.domStar = fields[2] == "*"
	s.dowStar = fields[4] == "*"
	return s, nil
}

// Next 返回严格晚于给定时间的首次触发时刻；若未来五年内都无匹配则返回零值时间。
func (s *Schedule) Next(after time.Time) time.Time {
	if s == nil {
		return time.Time{}
	}
	// @every 形式直接在基准时间上增加间隔。
	if s.every > 0 {
		return after.Add(s.every)
	}
	// 五字段形式从下一分钟开始逐分钟检查，最多向后搜索五年。
	t := after.Truncate(time.Minute).Add(time.Minute)
	limit := t.AddDate(5, 0, 0)
	for !t.After(limit) {
		if s.matches(t) {
			return t
		}
		t = t.Add(time.Minute)
	}
	return time.Time{}
}

// matches 判断给定时间是否满足调度表达式，遵循 cron 中日与星期的组合语义。
func (s *Schedule) matches(t time.Time) bool {
	if !s.minute[t.Minute()] || !s.hour[t.Hour()] || !s.month[int(t.Month())] {
		return false
	}
	// 星期值 0 与 7 均代表星期日，因此同时检查 weekday 与 weekday+7。
	domOK := s.dom[t.Day()]
	weekday := int(t.Weekday())
	dowOK := s.dow[weekday] || s.dow[weekday+7]
	// 日与星期都为通配符时直接匹配；否则按通配情况取对应字段，均为具体值时取或。
	if s.domStar && s.dowStar {
		return true
	}
	if s.domStar {
		return dowOK
	}
	if s.dowStar {
		return domOK
	}
	return domOK || dowOK
}

// parseCronField 解析单个 cron 字段，支持逗号分隔、星号、区间、步长以及它们的组合。
func parseCronField(expr string, min, max int) (map[int]bool, error) {
	if expr == "" {
		return nil, fmt.Errorf("empty field")
	}
	set := map[int]bool{}
	// 按逗号拆分为多个子表达式，每个子表达式可带 /步长 后缀。
	for _, part := range strings.Split(expr, ",") {
		if part == "" {
			return nil, fmt.Errorf("empty range in %q", expr)
		}
		base := part
		step := 1
		if i := strings.Index(part, "/"); i >= 0 {
			base = part[:i]
			n, err := strconv.Atoi(part[i+1:])
			if err != nil || n <= 0 {
				return nil, fmt.Errorf("invalid step in %q", part)
			}
			step = n
		}
		// 解析范围：* 表示整个取值范围，a-b 表示区间，单个数字表示该值本身。
		var lo, hi int
		switch {
		case base == "*":
			lo, hi = min, max
		case strings.Contains(base, "-"):
			i := strings.Index(base, "-")
			a, err := strconv.Atoi(base[:i])
			if err != nil {
				return nil, fmt.Errorf("invalid value %q", base)
			}
			b, err := strconv.Atoi(base[i+1:])
			if err != nil {
				return nil, fmt.Errorf("invalid value %q", base)
			}
			if a < min || b > max || a > b {
				return nil, fmt.Errorf("range %q out of bounds %d-%d", base, min, max)
			}
			lo, hi = a, b
		default:
			n, err := strconv.Atoi(base)
			if err != nil {
				return nil, fmt.Errorf("invalid value %q", base)
			}
			if n < min || n > max {
				return nil, fmt.Errorf("value %q out of bounds %d-%d", base, min, max)
			}
			lo, hi = n, n
			if step > 1 || strings.Contains(part, "/") {
				hi = max
			}
		}
		// 按步长将范围内所有值加入集合。
		for v := lo; v <= hi; v += step {
			set[v] = true
		}
	}
	// 结果为空说明表达式没有任何有效值。
	if len(set) == 0 {
		return nil, fmt.Errorf("no values in %q", expr)
	}
	return set, nil
}
