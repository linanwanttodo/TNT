// 定时任务存储：tasks.json + history.jsonl，以及单实例领导者锁 SchedulerLock。
// 锁防止多个 VS Code 窗口或 CLI daemon 重复触发同一任务；死进程或超过 2 分钟
// 没有刷新心跳的旧锁可以被接管。
//
// 来源：core/scheduled/store.ts
package scheduled

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/linanwanttodo/TNT/internal/core/permissions"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// MissedPolicy 是错过运行时的处理策略。
type MissedPolicy string

const (
	MissedPolicySkip    MissedPolicy = "skip"
	MissedPolicyRunOnce MissedPolicy = "run-once"
)

// ScheduledTask 是持久化的定时任务定义。
type ScheduledTask struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	Prompt         string  `json:"prompt"`
	Workspace      string  `json:"workspace"`
	Model          *string `json:"model,omitempty"`
	KernelID       *string `json:"kernelId,omitempty"`
	PermissionMode string  `json:"permissionMode"`
	Enabled        bool    `json:"enabled"`
	// Cron、IntervalMinutes 与 Event 三者恰好有一个。
	Cron            *string  `json:"cron,omitempty"`
	IntervalMinutes *float64 `json:"intervalMinutes,omitempty"`
	Event           *string  `json:"event,omitempty"`
	// CodeMode 是任务级 Code Mode 开关；nil 表示沿用宿主默认。
	CodeMode     *bool        `json:"codeMode,omitempty"`
	TimeZone     string       `json:"timeZone"`
	MissedPolicy MissedPolicy `json:"missedPolicy"`
	CreatedAt    string       `json:"createdAt"`
	UpdatedAt    string       `json:"updatedAt"`
	LastRunAt    *string      `json:"lastRunAt,omitempty"`
	NextRunAt    *string      `json:"nextRunAt,omitempty"`
}

// RunRecord 是一次任务运行记录。
type RunRecord struct {
	TaskID     string  `json:"taskId"`
	TaskName   string  `json:"taskName"`
	StartedAt  string  `json:"startedAt"`
	FinishedAt *string `json:"finishedAt,omitempty"`
	Status     string  `json:"status"`  // running | succeeded | failed | skipped-missed
	Trigger    string  `json:"trigger"` // schedule | manual | missed-catchup
	ExitCode   *int    `json:"exitCode,omitempty"`
	SessionID  *string `json:"sessionId,omitempty"`
	Error      *string `json:"error,omitempty"`
	OutputTail *string `json:"outputTail,omitempty"`
}

// ScheduledDir 返回定时任务存储目录：TNT_SCHEDULED_DIR 优先，否则 ~/.tnt/scheduled。
func ScheduledDir() string {
	if override := os.Getenv("TNT_SCHEDULED_DIR"); override != "" {
		return override
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".tnt", "scheduled")
}

func tasksFile(dir string) string   { return filepath.Join(dir, "tasks.json") }
func historyFile(dir string) string { return filepath.Join(dir, "history.jsonl") }

func ensureDir(dir string) {
	_ = os.MkdirAll(dir, 0o700)
}

var legacyPermissionModes = map[string]string{
	"manual": "default",
	"bypass": "bypassPermissions",
}

// NormalizePermissionMode 接受旧宿主写入的两种旧拼写，其余按合法值处理，非法值回退 auto。
func NormalizePermissionMode(value any) string {
	if text, ok := value.(string); ok {
		if mapped, exists := legacyPermissionModes[text]; exists {
			return mapped
		}
		if permissions.IsPermissionMode(text) {
			return text
		}
	}
	return "auto"
}

func validateTrigger(input *ScheduledTaskInput) error {
	hasCron := input.Cron != nil && strings.TrimSpace(*input.Cron) != ""
	hasInterval := input.IntervalMinutes != nil
	hasEvent := input.Event != nil && strings.TrimSpace(*input.Event) != ""
	triggerCount := 0
	if hasCron {
		triggerCount++
	}
	if hasInterval {
		triggerCount++
	}
	if hasEvent {
		triggerCount++
	}
	if triggerCount != 1 {
		return errors.New("task needs exactly one of cron expression, intervalMinutes or event")
	}
	if hasCron {
		if _, err := ParseCron(*input.Cron); err != nil {
			return err
		}
	}
	if hasInterval {
		value := *input.IntervalMinutes
		if value != value || value < 1 { // NaN 检测与 >= 1 校验
			return errors.New("intervalMinutes must be >= 1")
		}
	}
	if hasEvent {
		if err := ValidateEventName(*input.Event); err != nil {
			return err
		}
	}
	if input.TimeZone != nil && *input.TimeZone != "" && !IsValidTimeZone(*input.TimeZone) {
		return fmt.Errorf("invalid time zone: %s", *input.TimeZone)
	}
	return nil
}

// ScheduledTaskInput 是 ScheduledTask 的部分字段输入（对应 TS 的 Partial<ScheduledTask>）。
type ScheduledTaskInput struct {
	ID              *string
	Name            *string
	Prompt          *string
	Workspace       *string
	Model           *string
	KernelID        *string
	PermissionMode  *string
	Enabled         *bool
	Cron            *string
	IntervalMinutes *float64
	Event           *string
	CodeMode        *bool
	TimeZone        *string
	MissedPolicy    *string
}

// ValidateTaskInput 校验任务输入。
func ValidateTaskInput(input *ScheduledTaskInput) error {
	if input.Name == nil || strings.TrimSpace(*input.Name) == "" {
		return errors.New("task name is required")
	}
	if input.Prompt == nil || strings.TrimSpace(*input.Prompt) == "" {
		return errors.New("task prompt is required")
	}
	if input.Workspace == nil || strings.TrimSpace(*input.Workspace) == "" {
		return errors.New("task workspace is required")
	}
	if err := validateTrigger(input); err != nil {
		return err
	}
	if input.PermissionMode != nil {
		value := *input.PermissionMode
		_, legacy := legacyPermissionModes[value]
		if !permissions.IsPermissionMode(value) && !legacy {
			return fmt.Errorf("invalid permission mode: %s", value)
		}
	}
	return nil
}

// ComputeNextRun 计算任务下一次运行时间。
func ComputeNextRun(task *ScheduledTask, from time.Time) time.Time {
	if IsEventTask(task) {
		// 事件任务没有时间槽位，由事件触发推进。
		return from
	}
	if task.Cron != nil && *task.Cron != "" {
		spec, err := ParseCron(*task.Cron)
		if err != nil {
			return from
		}
		next, err := NextCronRun(spec, from, task.TimeZone)
		if err != nil {
			return from
		}
		return next
	}
	minutes := 0.0
	if task.IntervalMinutes != nil {
		minutes = *task.IntervalMinutes
	}
	return time.UnixMilli(from.UnixMilli() + int64(minutes*60_000))
}

// SchedulePreviewInput 是时间表预览的输入。
type SchedulePreviewInput struct {
	Cron            string
	IntervalMinutes *float64
	TimeZone        string
	From            *time.Time
	FromString      string
	Count           *int
}

// PreviewSchedule 校验触发器并推演未来若干次运行时间，使用与调度器相同的解析器。
func PreviewSchedule(input SchedulePreviewInput) ([]string, error) {
	cronPtr := &input.Cron
	triggerInput := &ScheduledTaskInput{
		Cron:            cronPtr,
		IntervalMinutes: input.IntervalMinutes,
	}
	if input.TimeZone != "" {
		tz := input.TimeZone
		triggerInput.TimeZone = &tz
	}
	if err := validateTrigger(triggerInput); err != nil {
		return nil, err
	}
	timeZone := input.TimeZone
	if timeZone == "" {
		timeZone = util.ResolveLocalTimeZone()
	}
	if !IsValidTimeZone(timeZone) {
		return nil, fmt.Errorf("invalid time zone: %s", timeZone)
	}
	count := 3
	if input.Count != nil {
		count = *input.Count
	}
	if count < 1 {
		count = 1
	}
	if count > 10 {
		count = 10
	}
	from := time.Now()
	if input.From != nil {
		from = *input.From
	} else if input.FromString != "" {
		parsed, err := time.Parse(time.RFC3339Nano, input.FromString)
		if err != nil {
			return nil, err
		}
		from = parsed
	}
	runs := make([]string, 0, count)
	if strings.TrimSpace(input.Cron) != "" {
		spec, err := ParseCron(input.Cron)
		if err != nil {
			return nil, err
		}
		cursor := from
		for i := 0; i < count; i++ {
			next, err := NextCronRun(spec, cursor, timeZone)
			if err != nil {
				return nil, err
			}
			cursor = next
			runs = append(runs, formatTimeISO(cursor))
		}
	} else {
		cursor := from
		minutes := 0.0
		if input.IntervalMinutes != nil {
			minutes = *input.IntervalMinutes
		}
		for i := 0; i < count; i++ {
			cursor = time.UnixMilli(cursor.UnixMilli() + int64(minutes*60_000))
			runs = append(runs, formatTimeISO(cursor))
		}
	}
	return runs, nil
}

func formatTimeISO(t time.Time) string {
	return t.UTC().Format("2006-01-02T15:04:05.000Z")
}

// ScheduledStore 是文件后端的定时任务存储。
type ScheduledStore struct {
	dir string
}

// NewScheduledStore 构造存储；dir 为空时使用 ScheduledDir()。
func NewScheduledStore(dir ...string) *ScheduledStore {
	if len(dir) > 0 {
		return &ScheduledStore{dir: dir[0]}
	}
	return &ScheduledStore{dir: ScheduledDir()}
}

// List 读取全部任务；文件缺失返回空列表，损坏时拒绝覆盖。
func (s *ScheduledStore) List() ([]ScheduledTask, error) {
	raw, err := os.ReadFile(tasksFile(s.dir))
	if err != nil {
		if os.IsNotExist(err) {
			return []ScheduledTask{}, nil
		}
		return nil, fmt.Errorf("scheduled tasks file is corrupt, refusing to overwrite: %s", err.Error())
	}
	var parsed any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("scheduled tasks file is corrupt, refusing to overwrite: %s", err.Error())
	}
	items, ok := parsed.([]any)
	if !ok {
		return []ScheduledTask{}, nil
	}
	tasks := make([]ScheduledTask, 0, len(items))
	for _, item := range items {
		encoded, err := json.Marshal(item)
		if err != nil {
			continue
		}
		var task ScheduledTask
		if err := json.Unmarshal(encoded, &task); err != nil {
			continue
		}
		// 保留规范化前的原始 permissionMode 交给 NormalizePermissionMode。
		var rawMap map[string]any
		if json.Unmarshal(encoded, &rawMap) == nil {
			task.PermissionMode = NormalizePermissionMode(rawMap["permissionMode"])
		}
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func (s *ScheduledStore) writeAll(tasks []ScheduledTask) error {
	ensureDir(s.dir)
	file := tasksFile(s.dir)
	tmp := fmt.Sprintf("%s.tmp-%d", file, os.Getpid())
	encoded, err := json.MarshalIndent(tasks, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(tmp, encoded, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, file); err != nil {
		return err
	}
	_ = os.Chmod(file, 0o600)
	return nil
}

var base36Chars = "0123456789abcdefghijklmnopqrstuvwxyz"

func base36(value int64) string {
	if value == 0 {
		return "0"
	}
	negative := value < 0
	if negative {
		value = -value
	}
	digits := []byte{}
	for value > 0 {
		digits = append(digits, base36Chars[value%36])
		value /= 36
	}
	out := make([]byte, 0, len(digits)+1)
	if negative {
		out = append(out, '-')
	}
	for i := len(digits) - 1; i >= 0; i-- {
		out = append(out, digits[i])
	}
	return string(out)
}

func randomBase36(length int) string {
	out := make([]byte, length)
	for i := range out {
		out[i] = base36Chars[rand.Intn(36)]
	}
	return string(out)
}

func trimmedOrNil(value *string) *string {
	if value == nil {
		return nil
	}
	trimmed := strings.TrimSpace(*value)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func nonEmptyOrNil(value *string) *string {
	if value == nil || *value == "" {
		return nil
	}
	copyVal := *value
	return &copyVal
}

func floatPtrEqual(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Upsert 新增或更新任务；相同内容的新任务不会重复创建。
func (s *ScheduledStore) Upsert(input ScheduledTaskInput) (*ScheduledTask, error) {
	if err := ValidateTaskInput(&input); err != nil {
		return nil, err
	}
	tasks, err := s.List()
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var existing *ScheduledTask
	if input.ID != nil && *input.ID != "" {
		for i := range tasks {
			if tasks[i].ID == *input.ID {
				existing = &tasks[i]
				break
			}
		}
	} else {
		// 同一新任务保存两次（双击、重新导入）时更新已有任务，而不是再排一个重复定时器。
		cronTrimmed := ""
		if input.Cron != nil {
			cronTrimmed = strings.TrimSpace(*input.Cron)
		}
		for i := range tasks {
			task := &tasks[i]
			taskCron := ""
			if task.Cron != nil {
				taskCron = strings.TrimSpace(*task.Cron)
			}
			taskEvent := ""
			if task.Event != nil {
				taskEvent = strings.TrimSpace(*task.Event)
			}
			inputEvent := ""
			if input.Event != nil {
				inputEvent = strings.TrimSpace(*input.Event)
			}
			inputPrompt := ""
			if input.Prompt != nil {
				inputPrompt = *input.Prompt
			}
			inputWorkspace := ""
			if input.Workspace != nil {
				inputWorkspace = *input.Workspace
			}
			inputName := ""
			if input.Name != nil {
				inputName = strings.TrimSpace(*input.Name)
			}
			if task.Name == inputName && task.Prompt == inputPrompt && task.Workspace == inputWorkspace &&
				taskCron == cronTrimmed && floatPtrEqual(task.IntervalMinutes, input.IntervalMinutes) &&
				taskEvent == inputEvent {
				existing = task
				break
			}
		}
	}
	id := ""
	if existing != nil {
		id = existing.ID
	} else if input.ID != nil && *input.ID != "" {
		id = *input.ID
	} else {
		id = fmt.Sprintf("task-%s-%s", base36(now.UnixMilli()), randomBase36(6))
	}
	name := ""
	if input.Name != nil {
		name = strings.TrimSpace(*input.Name)
	}
	prompt := ""
	if input.Prompt != nil {
		prompt = *input.Prompt
	}
	workspace := ""
	if input.Workspace != nil {
		workspace = *input.Workspace
	}
	permissionMode := "auto"
	if input.PermissionMode != nil {
		permissionMode = NormalizePermissionMode(*input.PermissionMode)
	}
	enabled := true
	if input.Enabled != nil {
		enabled = *input.Enabled
	}
	timeZone := util.ResolveLocalTimeZone()
	if input.TimeZone != nil {
		timeZone = *input.TimeZone
	}
	missedPolicy := MissedPolicySkip
	if input.MissedPolicy != nil {
		missedPolicy = MissedPolicy(*input.MissedPolicy)
	}
	createdAt := formatTimeISO(now)
	if existing != nil {
		createdAt = existing.CreatedAt
	}
	task := ScheduledTask{
		ID:              id,
		Name:            name,
		Prompt:          prompt,
		Workspace:       workspace,
		Model:           nonEmptyOrNil(input.Model),
		KernelID:        nonEmptyOrNil(input.KernelID),
		PermissionMode:  permissionMode,
		Enabled:         enabled,
		Cron:            trimmedOrNil(input.Cron),
		IntervalMinutes: input.IntervalMinutes,
		Event:           trimmedOrNil(input.Event),
		CodeMode:        input.CodeMode,
		TimeZone:        timeZone,
		MissedPolicy:    missedPolicy,
		CreatedAt:       createdAt,
		UpdatedAt:       formatTimeISO(now),
	}
	if existing != nil {
		if existing.LastRunAt != nil {
			last := *existing.LastRunAt
			task.LastRunAt = &last
		}
	}
	if task.Enabled && !IsEventTask(&task) {
		next := formatTimeISO(ComputeNextRun(&task, now))
		task.NextRunAt = &next
	}
	if existing != nil {
		for i := range tasks {
			if tasks[i].ID == task.ID {
				tasks[i] = task
				break
			}
		}
	} else {
		tasks = append(tasks, task)
	}
	if err := s.writeAll(tasks); err != nil {
		return nil, err
	}
	return &task, nil
}

// Remove 删除任务，返回是否删除了记录。
func (s *ScheduledStore) Remove(id string) (bool, error) {
	tasks, err := s.List()
	if err != nil {
		return false, err
	}
	next := make([]ScheduledTask, 0, len(tasks))
	for _, task := range tasks {
		if task.ID != id {
			next = append(next, task)
		}
	}
	if len(next) == len(tasks) {
		return false, nil
	}
	if err := s.writeAll(next); err != nil {
		return false, err
	}
	return true, nil
}

// ScheduledTaskPatch 是 Patch 的部分字段补丁。
type ScheduledTaskPatch struct {
	Name            *string
	Prompt          *string
	Workspace       *string
	Model           *string
	KernelID        *string
	PermissionMode  *string
	Enabled         *bool
	Cron            *string
	IntervalMinutes *float64
	Event           *string
	CodeMode        *bool
	TimeZone        *string
	MissedPolicy    *string
	LastRunAt       *string
	NextRunAt       *string
}

// Patch 修改任务字段并返回更新后的任务；任务不存在返回 nil。
func (s *ScheduledStore) Patch(id string, patch ScheduledTaskPatch) (*ScheduledTask, error) {
	tasks, err := s.List()
	if err != nil {
		return nil, err
	}
	var target *ScheduledTask
	for i := range tasks {
		if tasks[i].ID == id {
			target = &tasks[i]
			break
		}
	}
	if target == nil {
		return nil, nil
	}
	if patch.Name != nil {
		target.Name = *patch.Name
	}
	if patch.Prompt != nil {
		target.Prompt = *patch.Prompt
	}
	if patch.Workspace != nil {
		target.Workspace = *patch.Workspace
	}
	if patch.Model != nil {
		value := *patch.Model
		target.Model = &value
	}
	if patch.KernelID != nil {
		value := *patch.KernelID
		target.KernelID = &value
	}
	if patch.PermissionMode != nil {
		target.PermissionMode = NormalizePermissionMode(*patch.PermissionMode)
	}
	if patch.Enabled != nil {
		target.Enabled = *patch.Enabled
	}
	if patch.Cron != nil {
		value := *patch.Cron
		target.Cron = &value
	}
	if patch.IntervalMinutes != nil {
		value := *patch.IntervalMinutes
		target.IntervalMinutes = &value
	}
	if patch.Event != nil {
		value := *patch.Event
		target.Event = &value
	}
	if patch.CodeMode != nil {
		value := *patch.CodeMode
		target.CodeMode = &value
	}
	if patch.TimeZone != nil {
		target.TimeZone = *patch.TimeZone
	}
	if patch.MissedPolicy != nil {
		target.MissedPolicy = MissedPolicy(*patch.MissedPolicy)
	}
	if patch.LastRunAt != nil {
		value := *patch.LastRunAt
		target.LastRunAt = &value
	}
	if patch.NextRunAt != nil {
		value := *patch.NextRunAt
		target.NextRunAt = &value
	}
	target.UpdatedAt = formatTimeISO(time.Now())
	if err := s.writeAll(tasks); err != nil {
		return nil, err
	}
	return target, nil
}

// scheduledHistoryMaxBytes / MaxFiles 给运行历史兜底：按大小轮转，避免常驻 daemon 无限增长。
const (
	scheduledHistoryMaxBytes = 4 * 1024 * 1024
	scheduledHistoryMaxFiles = 3
)

// AppendHistory 追加一条运行记录。
func (s *ScheduledStore) AppendHistory(record RunRecord) {
	ensureDir(s.dir)
	encoded, err := json.Marshal(record)
	if err != nil {
		return
	}
	_ = util.AppendRotatingFile(historyFile(s.dir), append(encoded, '\n'), scheduledHistoryMaxBytes, scheduledHistoryMaxFiles, 0o600)
}

// History 返回最近 limit 条历史（最新在前），可按 taskId 过滤。
func (s *ScheduledStore) History(limit int, taskID ...string) []RunRecord {
	raw, err := os.ReadFile(historyFile(s.dir))
	if err != nil {
		return []RunRecord{}
	}
	records := make([]RunRecord, 0)
	wantTask := ""
	if len(taskID) > 0 {
		wantTask = taskID[0]
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var record RunRecord
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			continue // 跳过崩溃留下的半行
		}
		if wantTask != "" && record.TaskID != wantTask {
			continue
		}
		records = append(records, record)
	}
	if limit > 0 && len(records) > limit {
		records = records[len(records)-limit:]
	}
	for i, j := 0, len(records)-1; i < j; i, j = i+1, j-1 {
		records[i], records[j] = records[j], records[i]
	}
	return records
}

// SchedulerLock 是单实例领导者锁。
type SchedulerLock struct {
	lockFile string
	mu       sync.Mutex
	held     bool
}

type lockPayload struct {
	PID   int    `json:"pid"`
	Owner string `json:"owner"`
	At    int64  `json:"at"`
}

// NewSchedulerLock 在 dir 下创建 scheduler.lock 锁文件。
func NewSchedulerLock(dir ...string) *SchedulerLock {
	target := ScheduledDir()
	if len(dir) > 0 {
		target = dir[0]
	}
	ensureDir(target)
	return &SchedulerLock{lockFile: filepath.Join(target, "scheduler.lock")}
}

func lockPayloadString(owner string) string {
	encoded, _ := json.Marshal(lockPayload{PID: os.Getpid(), Owner: owner, At: time.Now().UnixMilli()})
	return string(encoded)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	return processAlivePlatform(pid)
}

// TryAcquire 尝试获取锁；已有锁且未过期时返回 false。
func (l *SchedulerLock) TryAcquire(owner string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	payload := lockPayloadString(owner)
	for attempt := 0; attempt < 4; attempt++ {
		file, err := os.OpenFile(l.lockFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = file.WriteString(payload)
			_ = file.Close()
			l.held = true
			return true
		}
		if !os.IsExist(err) {
			return false
		}
		// 检查已有锁是否过期。
		existingRaw, readErr := os.ReadFile(l.lockFile)
		var existing *lockPayload
		if readErr == nil {
			var parsed lockPayload
			if json.Unmarshal(existingRaw, &parsed) == nil {
				existing = &parsed
			}
		}
		alive := false
		if existing != nil && existing.PID != 0 {
			alive = processAlive(existing.PID)
		}
		stale := existing == nil || !alive || existing.At == 0 || time.Now().UnixMilli()-existing.At > 120_000
		if !stale {
			return false
		}
		// 原子地把旧锁移动到一边，再确认被检查的就是那把旧锁：
		// 如果另一进程在中间替换了它，把新的锁放回去而不是删掉。
		aside := fmt.Sprintf("%s.stale-%d-%s", l.lockFile, os.Getpid(), randomBase36(6))
		if err := os.Rename(l.lockFile, aside); err != nil {
			continue
		}
		movedRaw, movedErr := os.ReadFile(aside)
		_ = os.Remove(aside)
		if movedErr != nil || string(movedRaw) != string(existingRaw) {
			encodedMoved := movedRaw
			restore, err := os.OpenFile(l.lockFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err == nil {
				_, _ = restore.Write(encodedMoved)
				_ = restore.Close()
			}
			return false
		}
	}
	return false
}

// Heartbeat 刷新锁的时间戳（尽力而为）。
func (l *SchedulerLock) Heartbeat(owner string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.held {
		return
	}
	_ = os.WriteFile(l.lockFile, []byte(lockPayloadString(owner)), 0o600)
}

// Release 释放本进程持有的锁。
func (l *SchedulerLock) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.held {
		return
	}
	l.held = false
	raw, err := os.ReadFile(l.lockFile)
	if err != nil {
		return
	}
	var existing lockPayload
	if json.Unmarshal(raw, &existing) != nil {
		return
	}
	if existing.PID == os.Getpid() {
		_ = os.Remove(l.lockFile)
	}
}

// IsHeld 报告本实例是否持有锁。
func (l *SchedulerLock) IsHeld() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.held
}
