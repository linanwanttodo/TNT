// 本地定时任务的 argv 子命令：list/add/remove/enable/disable/run/history/daemon。
// 执行时以无头方式启动同一个 CLI（`tnt -p <prompt>`），在任务工作区里跑成
// 一个普通 agent 会话，带任务的模型与权限模式。
//
// 来源：extensions/cli/src/commands/schedule.ts
package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"

	"github.com/linanwanttodo/TNT/internal/cli/autonomous"
	"github.com/linanwanttodo/TNT/internal/core/i18n"
	"github.com/linanwanttodo/TNT/internal/core/scheduled"
)

// ScheduleOptions 是 schedule 子命令的 flag 集合（对应 commander 的 options）。
type ScheduleOptions struct {
	Name       string
	TaskPrompt string
	Workspace  string
	Model      string
	Mode       string
	Cron       string
	Every      string
	Event      string
	Tz         string
	Missed     string
	JSON       bool
	Quiet      bool
	Disabled   bool
	CodeMode   bool
}

type scheduleTailWriter struct {
	mu    sync.Mutex
	buf   bytes.Buffer
	limit int
}

func (w *scheduleTailWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	_, _ = w.buf.Write(p)
	if text := w.buf.String(); len(text) > w.limit {
		w.buf.Reset()
		_, _ = w.buf.WriteString(text[len(text)-w.limit:])
	}
	return len(p), nil
}

// ExecuteScheduledTask 在任务工作区里以无头方式启动同一个 CLI 跑一轮。
func ExecuteScheduledTask(task scheduled.ScheduledTask) (scheduled.TaskExecutionResult, error) {
	entry, err := os.Executable()
	if err != nil {
		return scheduled.TaskExecutionResult{}, err
	}
	args := []string{"-p", task.Prompt}
	if task.Model != nil && *task.Model != "" {
		args = append(args, "--model", *task.Model)
	}
	args = append(args, "--permission-mode", task.PermissionMode)

	cmd := exec.Command(entry, args...)
	cmd.Dir = task.Workspace
	cmd.Env = append(os.Environ(), "TNT_SCHEDULED_TASK_ID="+task.ID)
	if task.CodeMode != nil && *task.CodeMode {
		cmd.Env = append(cmd.Env, "TNT_CODE_MODE=1")
	}
	tail := &scheduleTailWriter{limit: 4000}
	cmd.Stdout = tail
	cmd.Stderr = tail
	if err := cmd.Start(); err != nil {
		return scheduled.TaskExecutionResult{}, err
	}
	exitCode := 1
	if err := cmd.Wait(); err == nil {
		exitCode = 0
	} else if exitErr, ok := err.(*exec.ExitError); ok {
		exitCode = exitErr.ExitCode()
	}
	output := tail.buf.String()
	return scheduled.TaskExecutionResult{ExitCode: exitCode, OutputTail: &output}, nil
}

func scheduleFormatTrigger(task scheduled.ScheduledTask) string {
	if task.Cron != nil && *task.Cron != "" {
		return i18n.T("schedule.triggerCron", map[string]any{"cron": *task.Cron, "timeZone": task.TimeZone})
	}
	if task.Event != nil && *task.Event != "" {
		return fmt.Sprintf("event %s", *task.Event)
	}
	minutes := 0.0
	if task.IntervalMinutes != nil {
		minutes = *task.IntervalMinutes
	}
	return i18n.T("schedule.triggerEvery", map[string]any{"minutes": minutes})
}

func scheduleFormatTask(task scheduled.ScheduledTask) string {
	marker := "○"
	if task.Enabled {
		marker = "●"
	}
	model := ""
	if task.Model != nil && *task.Model != "" {
		model = i18n.T("schedule.taskModel", map[string]any{"model": *task.Model})
	}
	next := "-"
	if task.NextRunAt != nil && *task.NextRunAt != "" {
		next = *task.NextRunAt
	}
	last := "-"
	if task.LastRunAt != nil && *task.LastRunAt != "" {
		last = *task.LastRunAt
	}
	return strings.Join([]string{
		i18n.T("schedule.taskLine", map[string]any{"marker": marker, "name": task.Name, "id": task.ID}),
		i18n.T("schedule.taskDetails", map[string]any{
			"trigger":        scheduleFormatTrigger(task),
			"missedPolicy":   task.MissedPolicy,
			"permissionMode": task.PermissionMode,
			"model":          model,
		}),
		i18n.T("schedule.taskWorkspace", map[string]any{"workspace": task.Workspace}),
		i18n.T("schedule.taskTimes", map[string]any{"next": next, "last": last}),
		i18n.T("schedule.taskPrompt", map[string]any{"prompt": scheduleSliceUTF16(task.Prompt, 120)}),
	}, "\n")
}

func scheduleSliceUTF16(text string, maxUnits int) string {
	encoded := utf16.Encode([]rune(text))
	if len(encoded) <= maxUnits {
		return text
	}
	return string(utf16.Decode(encoded[:maxUnits]))
}

func scheduleReportMissingTask(id string) int {
	display := id
	if display == "" {
		display = "(missing)"
	}
	fmt.Fprintln(os.Stderr, i18n.T("schedule.notFound", map[string]any{"id": display}))
	return 1
}

func scheduleFindTask(store *scheduled.ScheduledStore, id string) *scheduled.ScheduledTask {
	tasks, err := store.List()
	if err != nil {
		return nil
	}
	for _, entry := range tasks {
		if entry.ID == id {
			matched := entry
			return &matched
		}
	}
	return nil
}

func schedulePrintJSON(value any) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
	fmt.Print(buffer.String())
}

func scheduleRunList(store *scheduled.ScheduledStore, asJSON, quiet bool) int {
	tasks, err := store.List()
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	if quiet {
		for _, task := range tasks {
			fmt.Println(task.ID)
		}
		return 0
	}
	if asJSON {
		schedulePrintJSON(tasks)
	} else if len(tasks) == 0 {
		fmt.Println(i18n.T("schedule.empty", nil))
	} else {
		formatted := make([]string, 0, len(tasks))
		for _, task := range tasks {
			formatted = append(formatted, scheduleFormatTask(task))
		}
		fmt.Println(strings.Join(formatted, "\n\n"))
	}
	return 0
}

func scheduleUpsertInput(task scheduled.ScheduledTask, enabled bool) scheduled.ScheduledTaskInput {
	id := task.ID
	name := task.Name
	prompt := task.Prompt
	workspace := task.Workspace
	mode := task.PermissionMode
	missed := string(task.MissedPolicy)
	return scheduled.ScheduledTaskInput{
		ID:              &id,
		Name:            &name,
		Prompt:          &prompt,
		Workspace:       &workspace,
		Model:           task.Model,
		PermissionMode:  &mode,
		Enabled:         &enabled,
		Cron:            task.Cron,
		IntervalMinutes: task.IntervalMinutes,
		Event:           task.Event,
		CodeMode:        task.CodeMode,
		TimeZone:        &task.TimeZone,
		MissedPolicy:    &missed,
	}
}

func scheduleRunAdd(store *scheduled.ScheduledStore, options ScheduleOptions) int {
	name := options.Name
	prompt := options.TaskPrompt
	workspace := options.Workspace
	if workspace == "" {
		if cwd, err := os.Getwd(); err == nil {
			workspace = cwd
		}
	}
	mode := options.Mode
	if mode == "" {
		mode = "auto"
	}
	missed := "skip"
	if options.Missed == "run-once" {
		missed = "run-once"
	}
	enabled := !options.Disabled

	input := scheduled.ScheduledTaskInput{
		Name:           &name,
		Prompt:         &prompt,
		Workspace:      &workspace,
		PermissionMode: &mode,
		Enabled:        &enabled,
		MissedPolicy:   &missed,
	}
	if options.Model != "" {
		model := options.Model
		input.Model = &model
	}
	if options.Cron != "" {
		cron := options.Cron
		input.Cron = &cron
	}
	if options.Every != "" {
		if interval, err := strconv.ParseFloat(options.Every, 64); err == nil {
			input.IntervalMinutes = &interval
		}
	}
	if options.Event != "" {
		event := options.Event
		input.Event = &event
	}
	if options.CodeMode {
		codeMode := true
		input.CodeMode = &codeMode
	}
	if options.Tz != "" {
		tz := options.Tz
		input.TimeZone = &tz
	}

	task, err := store.Upsert(input)
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	fmt.Println(i18n.T("schedule.created", map[string]any{"mode": task.PermissionMode}))
	fmt.Println(scheduleFormatTask(*task))
	fmt.Println(i18n.T("schedule.hostNote", nil))
	return 0
}

func scheduleRunToggle(store *scheduled.ScheduledStore, id string, enabled bool) int {
	task := scheduleFindTask(store, id)
	if task == nil {
		return scheduleReportMissingTask(id)
	}
	updated, err := store.Upsert(scheduleUpsertInput(*task, enabled))
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	fmt.Println(scheduleFormatTask(*updated))
	return 0
}

func scheduleParseTime(value string) time.Time {
	parsed, err := time.Parse("2006-01-02T15:04:05.000Z", value)
	if err != nil {
		if fallback, err2 := time.Parse(time.RFC3339, value); err2 == nil {
			return fallback
		}
		return time.Time{}
	}
	return parsed
}

func scheduleFormatRunRecord(record scheduled.RunRecord) string {
	duration := "?"
	key := "schedule.runSummaryUnknown"
	if record.FinishedAt != nil && *record.FinishedAt != "" {
		seconds := (scheduleParseTime(*record.FinishedAt).Sub(scheduleParseTime(record.StartedAt))).Seconds()
		duration = strconv.Itoa(int(math.Round(seconds)))
		key = "schedule.runSummary"
	}
	exitCode := "-"
	if record.ExitCode != nil {
		exitCode = strconv.Itoa(*record.ExitCode)
	}
	return i18n.T(key, map[string]any{
		"status":   record.Status,
		"exitCode": exitCode,
		"duration": duration,
	})
}

func scheduleRunTaskNow(store *scheduled.ScheduledStore, id string) int {
	task := scheduleFindTask(store, id)
	if task == nil {
		return scheduleReportMissingTask(id)
	}
	scheduler := scheduled.NewScheduler(scheduled.SchedulerOptions{
		Store: store,
		Owner: "cli-manual",
		Execute: func(task scheduled.ScheduledTask, _ string) (scheduled.TaskExecutionResult, error) {
			return ExecuteScheduledTask(task)
		},
	})
	record, err := scheduler.RunTask(*task, "manual")
	if err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		return 1
	}
	fmt.Println(scheduleFormatRunRecord(record))
	if record.OutputTail != nil && *record.OutputTail != "" {
		fmt.Println(*record.OutputTail)
	}
	if record.Status != "succeeded" {
		return 1
	}
	return 0
}

func scheduleRunHistory(store *scheduled.ScheduledStore, taskID string, asJSON, quiet bool) int {
	var records []scheduled.RunRecord
	if taskID != "" {
		records = store.History(50, taskID)
	} else {
		records = store.History(50)
	}
	if quiet {
		for _, record := range records {
			if record.SessionID != nil && *record.SessionID != "" {
				fmt.Println(*record.SessionID)
			} else {
				fmt.Println(record.TaskID)
			}
		}
		return 0
	}
	if asJSON {
		schedulePrintJSON(records)
		return 0
	}
	if len(records) == 0 {
		fmt.Println(i18n.T("schedule.noRuns", nil))
	}
	for _, record := range records {
		errorText := ""
		if record.Error != nil && *record.Error != "" {
			errorText = i18n.T("schedule.runError", map[string]any{"error": *record.Error})
		}
		fmt.Println(i18n.T("schedule.runLine", map[string]any{
			"startedAt": record.StartedAt,
			"taskName":  record.TaskName,
			"status":    record.Status,
			"trigger":   record.Trigger,
			"error":     errorText,
		}))
	}
	return 0
}

func scheduleRunDaemon(store *scheduled.ScheduledStore) int {
	scheduler := scheduled.NewScheduler(scheduled.SchedulerOptions{
		Store: store,
		Owner: "cli-daemon",
		Execute: func(task scheduled.ScheduledTask, _ string) (scheduled.TaskExecutionResult, error) {
			return ExecuteScheduledTask(task)
		},
		OnRunFinished: func(record scheduled.RunRecord) {
			finishedAt := "-"
			if record.FinishedAt != nil && *record.FinishedAt != "" {
				finishedAt = *record.FinishedAt
			}
			fmt.Println(i18n.T("schedule.daemonRun", map[string]any{
				"finishedAt": finishedAt,
				"taskName":   record.TaskName,
				"status":     record.Status,
			}))
		},
	})
	if !scheduler.Start() {
		fmt.Fprintln(os.Stderr, i18n.T("schedule.lockHeld", nil))
		return 1
	}
	fmt.Println(i18n.T("schedule.daemonStarted", nil))
	goalHost := autonomous.StartAutonomousGoalHost("cli-schedule-daemon")
	if goalHost != nil {
		fmt.Println(i18n.T("goals.hostStarted", nil))
	}

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	<-signals
	scheduler.Stop()
	if goalHost != nil {
		goalHost.Stop()
	}
	return 0
}

// RunScheduleCommand 执行 schedule 子命令；返回进程退出码。
func RunScheduleCommand(action string, args []string, options ScheduleOptions) int {
	store := scheduled.NewScheduledStore()
	switch action {
	case "list":
		return scheduleRunList(store, options.JSON, options.Quiet)
	case "add":
		return scheduleRunAdd(store, options)
	case "remove":
		if len(args) > 0 {
			removed, err := store.Remove(args[0])
			if err == nil && removed {
				fmt.Println(i18n.T("schedule.removed", map[string]any{"id": args[0]}))
				return 0
			}
		}
		return scheduleReportMissingTask(firstScheduleArg(args))
	case "enable", "disable":
		return scheduleRunToggle(store, firstScheduleArg(args), action == "enable")
	case "run":
		return scheduleRunTaskNow(store, firstScheduleArg(args))
	case "history":
		return scheduleRunHistory(store, firstScheduleArg(args), options.JSON, options.Quiet)
	case "daemon":
		return scheduleRunDaemon(store)
	default:
		fmt.Fprintln(os.Stderr, i18n.T("schedule.usage", nil))
		return 1
	}
}

func firstScheduleArg(args []string) string {
	if len(args) > 0 {
		return args[0]
	}
	return ""
}
