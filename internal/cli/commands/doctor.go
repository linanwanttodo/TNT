// `tnt doctor`：状态目录（~/.tnt）的只读健康报告，加 `--clean` 按需应用保留策略。
// 报告先构造数据（CollectDoctorReport）再渲染，因此 `--json` 与文本视图不会不一致；
// 清理是唯一的写入路径，并复用自动清理的 RunRetention：过期会话移进回收站、
// 回收站按策略裁剪、活跃会话永不触碰。
//
// 来源：extensions/cli/src/commands/doctor.ts
package commands

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/linanwanttodo/TNT/internal/cli/startup"
	"github.com/linanwanttodo/TNT/internal/core/session"
	"github.com/linanwanttodo/TNT/internal/core/util"
)

// FormatDoctorReport 把报告渲染为文本。
func FormatDoctorReport(report DoctorReport) string {
	lines := []string{}
	lines = append(lines, "TNT state directory: "+report.Root)
	lines = append(lines, "Total: "+FormatBytes(report.TotalBytes))
	lines = append(lines, "")
	tableOrder := []string{"chunks", "chunk_tags", "lance_db_cache", "code_snippets"}
	for _, dir := range report.Directories {
		if !dir.Present {
			continue
		}
		lines = append(lines, fmt.Sprintf("  %s %s  (%d files)",
			padEndDoctor(dir.Name, 16), padStartDoctor(FormatBytes(dir.SizeBytes), 10), dir.FileCount))
	}
	if report.RootFilesBytes > 0 {
		lines = append(lines, fmt.Sprintf("  %s %s",
			padEndDoctor("(root files)", 16), padStartDoctor(FormatBytes(report.RootFilesBytes), 10)))
	}
	lines = append(lines, "")
	lines = append(lines, fmt.Sprintf("Sessions: %d, %s", report.Sessions.Count, FormatBytes(report.Sessions.TotalBytes)))
	for _, item := range report.Sessions.Largest {
		updated := item.UpdatedAt
		if len(updated) > 10 {
			updated = updated[:10]
		}
		line := fmt.Sprintf("  %s  %s", padStartDoctor(FormatBytes(item.SizeBytes), 10), item.ID)
		if item.Title != "" {
			line += "  " + item.Title
		}
		line += "  (updated " + updated + ")"
		lines = append(lines, line)
	}
	if report.Index.Present {
		indexLine := "Index: index.sqlite " + FormatBytes(report.Index.SQLiteBytes)
		if report.Index.WALBytes > 0 {
			indexLine += " + WAL " + FormatBytes(report.Index.WALBytes)
		}
		lines = append(lines, indexLine)
		if report.Index.Tables != nil {
			parts := []string{}
			for _, table := range tableOrder {
				if count, ok := report.Index.Tables[table]; ok {
					parts = append(parts, fmt.Sprintf("%s=%d", table, count))
				}
			}
			if len(parts) > 0 {
				lines = append(lines, "  rows: "+strings.Join(parts, ", "))
			}
		}
		if orphans := report.Index.OrphanEstimate; orphans != nil {
			lines = append(lines, fmt.Sprintf("  orphan estimate: %d dangling chunk tags, %d duplicate chunks",
				orphans.DanglingChunkTags, orphans.DuplicateChunks))
		}
		if report.Index.Note != "" {
			lines = append(lines, "  note: "+report.Index.Note)
		}
	}
	lines = append(lines, fmt.Sprintf("Trash: %d entr(ies), %s", report.Trash.Entries, FormatBytes(report.Trash.TotalBytes)))
	for _, hook := range report.Hooks {
		if hook.Name != "attachments" || hook.FileCount == nil {
			continue
		}
		expiredCount := 0
		if hook.ExpiredCount != nil {
			expiredCount = *hook.ExpiredCount
		}
		expiredBytes := int64(0)
		if hook.ExpiredBytes != nil {
			expiredBytes = *hook.ExpiredBytes
		}
		line := fmt.Sprintf("Attachments: %d files, %s", *hook.FileCount, FormatBytes(expiredBytes))
		if expiredCount > 0 {
			actionableCount := 0
			if hook.ActionableCount != nil {
				actionableCount = *hook.ActionableCount
			}
			line += fmt.Sprintf(" (%d past the age limit", expiredCount)
			if actionableCount == 0 {
				line += ", kept: no reference information registered)"
			} else {
				line += ")"
			}
		}
		lines = append(lines, line)
		break
	}
	retentionState := "off"
	if report.Retention.Enabled {
		retentionState = "on"
	}
	lines = append(lines, fmt.Sprintf("Retention: %s (%s); sessions %dd / %s, trash %dd / %s",
		retentionState,
		report.Retention.Source,
		roundDays(report.Retention.Policy.SessionMaxAgeMs),
		FormatBytes(report.Retention.Policy.SessionMaxTotalBytes),
		roundDays(report.Retention.Policy.TrashMaxAgeMs),
		FormatBytes(report.Retention.Policy.TrashMaxTotalBytes)))
	lines = append(lines, "")
	lines = append(lines, "Recommendations:")
	for _, recommendation := range report.Recommendations {
		lines = append(lines, "  - "+recommendation)
	}
	return strings.Join(lines, "\n")
}

func roundDays(ms int64) int64 {
	return int64(float64(ms)/86400000 + 0.5)
}

func padEndDoctor(value string, width int) string {
	if len(value) >= width {
		return value
	}
	return value + strings.Repeat(" ", width-len(value))
}

func padStartDoctor(value string, width int) string {
	if len(value) >= width {
		return value
	}
	return strings.Repeat(" ", width-len(value)) + value
}

// DoctorOptions 是 DoctorCommand 的参数。
type DoctorOptions struct {
	Clean bool
	Yes   bool
	JSON  bool
	Root  string
	Now   int64
	// Confirm 可由测试注入；默认走 stdin 的 y/N 提示。
	Confirm func(question string) (bool, error)
	Write   func(text string)
	IsTTY   *bool
}

// DoctorOutcome 是 DoctorCommand 的结果。
type DoctorOutcome struct {
	Report            DoctorReport
	Cleaned           bool
	NeedsConfirmation bool
	CleanResult       *util.RetentionReport
}

func promptDoctorConfirm(question string) (bool, error) {
	fmt.Fprint(os.Stderr, question)
	reader := bufio.NewReader(os.Stdin)
	answer, err := reader.ReadString('\n')
	if err != nil && answer == "" {
		return false, err
	}
	normalized := strings.ToLower(strings.TrimSpace(answer))
	return normalized == "y" || normalized == "yes", nil
}

// formatCleanPlan 渲染确认提示前的逐条清理计划。
func formatCleanPlan(plan util.RetentionReport) string {
	lines := []string{"\nCleanup plan:"}
	for _, removed := range plan.Sessions.Removed {
		lines = append(lines, fmt.Sprintf("  move session %s (%s, %s) to trash",
			removed.ID, FormatBytes(removed.SizeBytes), removed.Reason))
	}
	for _, removed := range plan.Trash.Removed {
		lines = append(lines, fmt.Sprintf("  delete trash %s (%s, %s)",
			removed.Path, FormatBytes(removed.SizeBytes), removed.Reason))
	}
	for _, hook := range plan.Hooks {
		// 只有真正会被移除的内容才列进计划；过期但被挡住的文件（没有引用信息
		// 的附件）只在汇总里报告，不在这里承诺。
		actionable := hookActionableCount(hook)
		if actionable > 0 {
			line := fmt.Sprintf("  %s: %d expired file(s)", hook.Name, actionable)
			if hook.Note != "" {
				line += " - " + hook.Note
			}
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func hookActionableCount(hook util.PruneHookReport) int {
	if hook.ActionableCount != nil {
		return *hook.ActionableCount
	}
	if hook.ExpiredCount != nil {
		return *hook.ExpiredCount
	}
	return 0
}

func doctorStdinIsTTY() bool {
	if startup.IsAgent() {
		return false
	}
	info, err := os.Stdin.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

// DoctorCommand 执行 `tnt doctor`。
func DoctorCommand(options DoctorOptions) (DoctorOutcome, error) {
	root := options.Root
	if root == "" {
		root = util.GlobalDir("")
	}
	now := options.Now
	if now == 0 {
		now = time.Now().UnixMilli()
	}
	write := options.Write
	if write == nil {
		write = func(text string) { fmt.Println(text) }
	}
	report := CollectDoctorReport(root, now)
	outcome := DoctorOutcome{Report: report}

	if !options.Clean {
		if options.JSON {
			encoded, _ := json.MarshalIndent(report, "", "  ")
			write(string(encoded))
		} else {
			write(FormatDoctorReport(report))
		}
		return outcome, nil
	}

	// 手动 --clean 是显式请求，即使自动清理关掉也会跑；报告里写明当前状态。
	policy := report.Retention.Policy
	plan, err := util.RunRetention(root, util.RetentionRunOptions{
		Policy: &policy,
		Now:    now,
		DryRun: true,
	})
	if err != nil {
		return outcome, err
	}
	nothingToDo := len(plan.Sessions.Removed) == 0 && len(plan.Trash.Removed) == 0
	if nothingToDo {
		for _, hook := range plan.Hooks {
			if hookActionableCount(hook) > 0 {
				nothingToDo = false
				break
			}
		}
	}
	if nothingToDo {
		if options.JSON {
			encoded, _ := json.MarshalIndent(withCleanReport(report, plan, false, false), "", "  ")
			write(string(encoded))
		} else {
			write(FormatDoctorReport(report))
			write("\nNothing to clean: everything is within the retention limits.")
		}
		outcome.CleanResult = &plan
		return outcome, nil
	}

	if !options.Yes {
		interactive := false
		if !options.JSON {
			if options.IsTTY != nil {
				interactive = *options.IsTTY
			} else {
				interactive = doctorStdinIsTTY()
			}
		}
		if !interactive {
			outcome.NeedsConfirmation = true
			outcome.CleanResult = &plan
			if options.JSON {
				encoded, _ := json.MarshalIndent(withCleanReport(report, plan, true, false), "", "  ")
				write(string(encoded))
			} else {
				write(FormatDoctorReport(report))
				write("\nRe-run with --yes to apply this cleanup (stdin is not a TTY, " +
					"so no confirmation prompt is possible).")
			}
			return outcome, nil
		}
		write(FormatDoctorReport(report))
		write(formatCleanPlan(plan))
		confirm := options.Confirm
		if confirm == nil {
			confirm = promptDoctorConfirm
		}
		confirmed, err := confirm("Apply this cleanup? [y/N] ")
		if err != nil {
			return outcome, err
		}
		if !confirmed {
			write("Aborted; nothing was changed.")
			outcome.NeedsConfirmation = true
			outcome.CleanResult = &plan
			return outcome, nil
		}
	}

	result, err := util.RunRetention(root, util.RetentionRunOptions{
		Policy: &policy,
		Now:    now,
	})
	if err != nil {
		return outcome, err
	}
	outcome.Cleaned = true
	outcome.CleanResult = &result
	if options.JSON {
		encoded, _ := json.MarshalIndent(withCleanReport(report, result, false, false), "", "  ")
		write(string(encoded))
	} else {
		if options.Yes {
			write(FormatDoctorReport(report))
		}
		write(fmt.Sprintf("\nCleaned: %d session(s) moved to trash, %d trash entr(ies) deleted, %s freed.",
			len(result.Sessions.Removed), len(result.Trash.Removed), FormatBytes(result.FreedBytes)))
		for _, entry := range result.Errors {
			write(fmt.Sprintf("  error: %s: %s", entry.Path, entry.Message))
		}
	}
	return outcome, nil
}

// doctorJSONWithClean 是 `--json` 清理模式下的报告形状：原报告加 clean 字段。
type doctorJSONWithClean struct {
	DoctorReport
	Clean             util.RetentionReport `json:"clean"`
	NeedsConfirmation bool                 `json:"needsConfirmation,omitempty"`
}

func withCleanReport(report DoctorReport, clean util.RetentionReport, needsConfirmation, _ bool) doctorJSONWithClean {
	return doctorJSONWithClean{DoctorReport: report, Clean: clean, NeedsConfirmation: needsConfirmation}
}

// ScheduleAutoRetention 在启动路径之外安排自动保留清理：节流检查只是一次小文件读，
// 清理本身在第一个 tick 后跑，不拖住提示符。
func ScheduleAutoRetention() {
	ScheduleAutoStorageCaps()
	go func() {
		sessionID := func() string {
			if session.HasSession() {
				return session.GetCurrentSessionID()
			}
			return ""
		}
		if WaitForCurrentSessionID(sessionID) == "" {
			util.SessionLog.Debug("Automatic retention skipped: no current session appeared; "+
				"the next start will retry.", nil)
			return
		}
		result, err := util.MaybeRunAutoRetention(util.GlobalDir(""), util.AutoRetentionOptions{
			RetentionRunOptions: util.RetentionRunOptions{
				ProtectedIDs: func() (map[string]struct{}, error) {
					set := map[string]struct{}{}
					if id := sessionID(); id != "" {
						set[id] = struct{}{}
					}
					return set, nil
				},
			},
		})
		if err != nil {
			util.SessionLog.Debug(fmt.Sprintf("Automatic retention failed: %v", err), nil)
			return
		}
		if result.Ran && result.Report != nil {
			removedSessions := len(result.Report.Sessions.Removed)
			removedTrash := len(result.Report.Trash.Removed)
			if removedSessions > 0 || removedTrash > 0 {
				util.SessionLog.Info(fmt.Sprintf(
					"Retention: moved %d expired session(s) to trash, deleted %d trash entr(ies), freed %s. Disable with TNT_RETENTION=off.",
					removedSessions, removedTrash, FormatBytes(result.Report.FreedBytes)), nil)
			}
		}
	}()
}
