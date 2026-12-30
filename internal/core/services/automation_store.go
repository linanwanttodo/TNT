// 自动化调度存储：把定时 agent 任务以单个 JSON 文件保存在全局目录，
// 附带五字段 cron 解析、失败指数退避与到期触发。
//
// 来源：core/services/automationStore.ts
package services

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// AutomationIntervalUnit 是间隔模式单位。
type AutomationIntervalUnit = string

// AutomationSchedule 是 cron / interval / once 三选一的调度规则。
type AutomationSchedule struct {
	Mode      string `json:"mode"`
	CronExpr  string `json:"cronExpr,omitempty"`
	Unit      string `json:"unit,omitempty"`
	Value     int    `json:"value,omitempty"`
	RunOnceAt int64  `json:"runOnceAt,omitempty"`
}

// Automation 是一条自动化规则。
type Automation struct {
	ID        string             `json:"id"`
	Title     string             `json:"title"`
	Prompt    string             `json:"prompt"`
	Schedule  AutomationSchedule `json:"schedule"`
	CronExpr  *string            `json:"cronExpr,omitempty"`
	Recurring bool               `json:"recurring"`
	MaxRuns   *int               `json:"maxRuns,omitempty"`
	EndAt     *int64             `json:"endAt,omitempty"`
	RunCount  int                `json:"runCount"`
	Enabled   bool               `json:"enabled"`
	CreatedAt int64              `json:"createdAt"`
	NextRunAt *int64             `json:"nextRunAt"`
	LastRunAt *int64             `json:"lastRunAt,omitempty"`
	FailCount *int               `json:"failCount,omitempty"`
}

// 失败重试退避常量：30 秒起翻倍，上限 15 分钟。
const (
	RetryBaseMs = 30_000
	RetryCapMs  = 15 * 60_000
)

// ComputeRetryAt 返回第 attempts 次失败后的重试时间。
func ComputeRetryAt(now int64, attempts int) int64 {
	exponent := attempts - 1
	if exponent < 0 {
		exponent = 0
	}
	backoff := RetryBaseMs * math.Pow(2, float64(exponent))
	if backoff > RetryCapMs {
		backoff = RetryCapMs
	}
	return now + int64(backoff)
}

// MarkAutomationFailed 记录一次失败并安排指数退避重试。
func MarkAutomationFailed(id string, now int64) *Automation {
	file := readAutomationsFile()
	for i := range file.Automations {
		automation := &file.Automations[i]
		if automation.ID != id {
			continue
		}
		failCount := 0
		if automation.FailCount != nil {
			failCount = *automation.FailCount
		}
		failCount++
		automation.FailCount = &failCount
		next := ComputeRetryAt(now, failCount)
		automation.NextRunAt = &next
		writeAutomationsFile(file)
		return automation
	}
	return nil
}

// AutomationOutcomeForTurnEvent 把回合事件映射为调度结果；中断不计入失败。
func AutomationOutcomeForTurnEvent(eventType string) string {
	switch eventType {
	case "turn.completed":
		return "succeeded"
	case "turn.failed":
		return "failed"
	case "turn.interrupted":
		return "interrupted"
	default:
		return ""
	}
}

// MarkAutomationSucceeded 清除失败计数。
func MarkAutomationSucceeded(id string) {
	file := readAutomationsFile()
	for i := range file.Automations {
		automation := &file.Automations[i]
		if automation.ID != id {
			continue
		}
		if automation.FailCount == nil || *automation.FailCount == 0 {
			return
		}
		zero := 0
		automation.FailCount = &zero
		writeAutomationsFile(file)
		return
	}
}

var intervalMsMap = map[string]int64{
	"minute": 60_000,
	"hour":   3_600_000,
	"day":    86_400_000,
	"week":   604_800_000,
}

type automationsFile struct {
	Automations []Automation `json:"automations"`
}

// AutomationsFilePath 返回自动化存储文件路径。
func AutomationsFilePath() string {
	return filepath.Join(util.GlobalDir(""), "automations.json")
}

func readAutomationsFile() *automationsFile {
	data, err := os.ReadFile(AutomationsFilePath())
	if err != nil {
		return &automationsFile{Automations: []Automation{}}
	}
	var raw struct {
		Automations []map[string]any `json:"automations"`
	}
	if err := json.Unmarshal(data, &raw); err != nil || raw.Automations == nil {
		return &automationsFile{Automations: []Automation{}}
	}
	result := &automationsFile{Automations: []Automation{}}
	for _, entry := range raw.Automations {
		encoded, _ := json.Marshal(entry)
		var automation Automation
		if err := json.Unmarshal(encoded, &automation); err != nil {
			continue
		}
		if automation.Schedule.Mode == "" {
			cron := "* * * * *"
			if automation.CronExpr != nil && *automation.CronExpr != "" {
				cron = *automation.CronExpr
			}
			automation.Schedule = AutomationSchedule{Mode: "cron", CronExpr: cron}
		}
		result.Automations = append(result.Automations, automation)
	}
	return result
}

func writeAutomationsFile(file *automationsFile) {
	path := AutomationsFilePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	encoded, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return
	}
	_ = util.WriteFileAtomically(path, string(append(encoded, '\n')))
}

type cronFieldSpec struct {
	values   map[int]struct{}
	wildcard bool
}

var cronStepPattern = regexp.MustCompile(`^(\*|\d+)(?:-(\d+))?/(\d+)$`)
var cronRangePattern = regexp.MustCompile(`^(\d+)-(\d+)$`)

func parseCronField(field string, min, max int) *cronFieldSpec {
	if field == "*" {
		return &cronFieldSpec{values: map[int]struct{}{}, wildcard: true}
	}
	values := map[int]struct{}{}
	for _, part := range strings.Split(field, ",") {
		if match := cronStepPattern.FindStringSubmatch(part); match != nil {
			start := min
			if match[1] != "*" {
				start, _ = strconv.Atoi(match[1])
			}
			end := max
			if match[2] != "" {
				end, _ = strconv.Atoi(match[2])
			}
			step, _ := strconv.Atoi(match[3])
			if start < min || end > max || start > end || step < 1 || step > max-min+1 {
				return nil
			}
			for value := start; value <= end; value += step {
				values[value] = struct{}{}
			}
			continue
		}
		if match := cronRangePattern.FindStringSubmatch(part); match != nil {
			start, _ := strconv.Atoi(match[1])
			end, _ := strconv.Atoi(match[2])
			if start < min || end > max || start > end {
				return nil
			}
			for value := start; value <= end; value++ {
				values[value] = struct{}{}
			}
			continue
		}
		value, err := strconv.Atoi(part)
		if err != nil || fmt.Sprint(value) != part || value < min || value > max {
			return nil
		}
		values[value] = struct{}{}
	}
	return &cronFieldSpec{values: values, wildcard: false}
}

var cronFieldRanges = [][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 6}}

// IsValidCronExpression 校验五字段 cron 表达式。
func IsValidCronExpression(expr string) bool {
	fields := splitCronFields(expr)
	if len(fields) != 5 {
		return false
	}
	for index, field := range fields {
		if parseCronField(field, cronFieldRanges[index][0], cronFieldRanges[index][1]) == nil {
			return false
		}
	}
	return true
}

func splitCronFields(expr string) []string {
	trimmed := strings.TrimSpace(expr)
	if trimmed == "" {
		return []string{}
	}
	return strings.Fields(trimmed)
}

// NextRunFromCron 返回 after 之后下一次触发的本地时间戳（毫秒），五年内没有则返回 nil。
func NextRunFromCron(expr string, after int64) *int64 {
	fields := splitCronFields(expr)
	if len(fields) != 5 {
		return nil
	}
	parsed := make([]*cronFieldSpec, 5)
	for index, field := range fields {
		spec := parseCronField(field, cronFieldRanges[index][0], cronFieldRanges[index][1])
		if spec == nil {
			return nil
		}
		parsed[index] = spec
	}
	minute, hour, dayOfMonth, month, dayOfWeek := parsed[0], parsed[1], parsed[2], parsed[3], parsed[4]

	start := time.UnixMilli(after + 60_000).In(time.Local)
	start = time.Date(start.Year(), start.Month(), start.Day(), start.Hour(), start.Minute(), 0, 0, time.Local)
	cursor := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.Local)
	limit := cursor.AddDate(5, 0, 0)
	minuteValues := orderedCronValues(minute, 0, 59)
	hourValues := orderedCronValues(hour, 0, 23)

	for cursor.Before(limit) {
		monthMatch := month.wildcard || containsInt(month.values, int(cursor.Month()))
		if monthMatch {
			domMatch := dayOfMonth.wildcard || containsInt(dayOfMonth.values, cursor.Day())
			dowMatch := dayOfWeek.wildcard || containsInt(dayOfWeek.values, int(cursor.Weekday()))
			dayMatches := false
			switch {
			case dayOfMonth.wildcard && dayOfWeek.wildcard:
				dayMatches = true
			case dayOfMonth.wildcard:
				dayMatches = dowMatch
			case dayOfWeek.wildcard:
				dayMatches = domMatch
			default:
				dayMatches = domMatch || dowMatch
			}
			if dayMatches {
				if stamp := firstStampOnDay(cursor, hourValues, minuteValues, after); stamp != nil {
					return stamp
				}
			}
		}
		cursor = cursor.AddDate(0, 0, 1)
	}
	return nil
}

func firstStampOnDay(day time.Time, hourValues, minuteValues []int, after int64) *int64 {
	for _, hourValue := range hourValues {
		for _, minuteValue := range minuteValues {
			candidate := time.Date(day.Year(), day.Month(), day.Day(), hourValue, minuteValue, 0, 0, time.Local)
			stamp := candidate.UnixMilli()
			if stamp > after {
				return &stamp
			}
		}
	}
	return nil
}

func orderedCronValues(spec *cronFieldSpec, min, max int) []int {
	if spec.wildcard {
		values := make([]int, 0, max-min+1)
		for value := min; value <= max; value++ {
			values = append(values, value)
		}
		return values
	}
	values := make([]int, 0, len(spec.values))
	for value := range spec.values {
		values = append(values, value)
	}
	sort.Ints(values)
	return values
}

func containsInt(set map[int]struct{}, value int) bool {
	_, ok := set[value]
	return ok
}

// ListAutomations 列出全部自动化。
func ListAutomations() []Automation {
	return readAutomationsFile().Automations
}

// AutomationError 是自动化参数/查找错误。
type AutomationError struct{ Message string }

func (e *AutomationError) Error() string { return e.Message }

// AutomationIntervalInput 是间隔模式入参。
type AutomationIntervalInput struct {
	Unit  string
	Value *int
}

// CreateAutomationInput 是创建自动化的入参。
type CreateAutomationInput struct {
	Title        string
	Prompt       string
	CronExpr     *string
	Interval     *AutomationIntervalInput
	DelayMinutes *float64
	RunOnceAt    *int64
	Recurring    *bool
	MaxRuns      *int
	EndAt        *int64
}

func resolveSchedule(input CreateAutomationInput, now int64) (AutomationSchedule, error) {
	if input.CronExpr != nil {
		if !IsValidCronExpression(*input.CronExpr) {
			return AutomationSchedule{}, &AutomationError{Message: i18n.T("automations.invalidCron", map[string]any{"expr": *input.CronExpr})}
		}
		return AutomationSchedule{Mode: "cron", CronExpr: strings.TrimSpace(*input.CronExpr)}, nil
	}
	if input.Interval != nil {
		unit := input.Interval.Unit
		value := input.Interval.Value
		if _, ok := intervalMsMap[unit]; !ok || value == nil || *value < 1 || *value > 1000 {
			return AutomationSchedule{}, &AutomationError{Message: i18n.T("automations.invalidInterval", nil)}
		}
		return AutomationSchedule{Mode: "interval", Unit: unit, Value: *value}, nil
	}
	if input.DelayMinutes != nil {
		if *input.DelayMinutes <= 0 || math.IsNaN(*input.DelayMinutes) || math.IsInf(*input.DelayMinutes, 0) {
			return AutomationSchedule{}, &AutomationError{Message: i18n.T("automations.invalidDelay", nil)}
		}
		return AutomationSchedule{Mode: "once", RunOnceAt: now + int64(*input.DelayMinutes*60_000)}, nil
	}
	if input.RunOnceAt == nil {
		return AutomationSchedule{}, &AutomationError{Message: i18n.T("automations.noSchedule", nil)}
	}
	if *input.RunOnceAt <= now {
		return AutomationSchedule{}, &AutomationError{Message: i18n.T("automations.invalidOnce", nil)}
	}
	return AutomationSchedule{Mode: "once", RunOnceAt: *input.RunOnceAt}, nil
}

func nextRunFor(schedule AutomationSchedule, after int64) *int64 {
	switch schedule.Mode {
	case "cron":
		return NextRunFromCron(schedule.CronExpr, after)
	case "interval":
		next := after + intervalMsMap[schedule.Unit]*int64(schedule.Value)
		return &next
	case "once":
		if schedule.RunOnceAt > after {
			value := schedule.RunOnceAt
			return &value
		}
		return nil
	}
	return nil
}

func randomBase36Suffix() string {
	const alphabet = "0123456789abcdefghijklmnopqrstuvwxyz"
	result := make([]byte, 6)
	for i := range result {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			result[i] = alphabet[i%len(alphabet)]
			continue
		}
		result[i] = alphabet[n.Int64()]
	}
	return string(result)
}

// CreateAutomation 校验并创建一条自动化。
func CreateAutomation(input CreateAutomationInput) (*Automation, error) {
	if strings.TrimSpace(input.Title) == "" {
		return nil, &AutomationError{Message: i18n.T("automations.titleRequired", nil)}
	}
	if strings.TrimSpace(input.Prompt) == "" {
		return nil, &AutomationError{Message: i18n.T("automations.promptRequired", nil)}
	}
	now := time.Now().UnixMilli()
	schedule, err := resolveSchedule(input, now)
	if err != nil {
		return nil, err
	}
	recurring := schedule.Mode != "once"
	if input.Recurring != nil {
		recurring = *input.Recurring
	}
	automation := Automation{
		ID:        fmt.Sprintf("auto-%d-%s", now, randomBase36Suffix()),
		Title:     strings.TrimSpace(input.Title),
		Prompt:    strings.TrimSpace(input.Prompt),
		Schedule:  schedule,
		Recurring: recurring,
		RunCount:  0,
		Enabled:   true,
		CreatedAt: now,
		NextRunAt: nextRunFor(schedule, now),
	}
	if schedule.Mode == "cron" {
		cron := schedule.CronExpr
		automation.CronExpr = &cron
	}
	if input.MaxRuns != nil && *input.MaxRuns > 0 {
		value := *input.MaxRuns
		automation.MaxRuns = &value
	}
	if input.EndAt != nil && *input.EndAt > now {
		value := *input.EndAt
		automation.EndAt = &value
	}
	file := readAutomationsFile()
	file.Automations = append(file.Automations, automation)
	writeAutomationsFile(file)
	return &automation, nil
}

// DeleteAutomation 删除一条自动化；不存在返回 false。
func DeleteAutomation(id string) bool {
	file := readAutomationsFile()
	before := len(file.Automations)
	filtered := make([]Automation, 0, len(file.Automations))
	for _, automation := range file.Automations {
		if automation.ID != id {
			filtered = append(filtered, automation)
		}
	}
	if len(filtered) == before {
		return false
	}
	file.Automations = filtered
	writeAutomationsFile(file)
	return true
}

// SetAutomationEnabled 启用/禁用；重新启用且无下次时间时重新计算。
func SetAutomationEnabled(id string, enabled bool) (*Automation, error) {
	file := readAutomationsFile()
	for i := range file.Automations {
		automation := &file.Automations[i]
		if automation.ID != id {
			continue
		}
		automation.Enabled = enabled
		if enabled && automation.NextRunAt == nil {
			automation.NextRunAt = nextRunFor(automation.Schedule, time.Now().UnixMilli())
		}
		writeAutomationsFile(file)
		return automation, nil
	}
	return nil, &AutomationError{Message: i18n.T("automations.notFound", map[string]any{"id": id})}
}

// FiredAutomation 是到期触发的最小信息。
type FiredAutomation struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Prompt string `json:"prompt"`
}

// RunDueAutomations 触发所有到期自动化并前移下次时间；返回待入队提示。
func RunDueAutomations(now int64) []FiredAutomation {
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	file := readAutomationsFile()
	fired := []FiredAutomation{}
	for i := range file.Automations {
		automation := &file.Automations[i]
		if !automation.Enabled {
			continue
		}
		if automation.EndAt != nil && now > *automation.EndAt {
			automation.Enabled = false
			automation.NextRunAt = nil
			continue
		}
		if automation.NextRunAt == nil || *automation.NextRunAt > now {
			continue
		}
		automation.RunCount++
		automation.LastRunAt = &now
		capReached := automation.MaxRuns != nil && automation.RunCount >= *automation.MaxRuns
		var next *int64
		if automation.Recurring && !capReached {
			next = nextRunFor(automation.Schedule, now)
		}
		automation.NextRunAt = next
		if !automation.Recurring || capReached || next == nil {
			automation.Enabled = false
		}
		fired = append(fired, FiredAutomation{ID: automation.ID, Title: automation.Title, Prompt: automation.Prompt})
	}
	if len(fired) > 0 {
		writeAutomationsFile(file)
	}
	return fired
}

var _ = errors.New
